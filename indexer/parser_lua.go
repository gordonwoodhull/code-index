// Copyright (C) 2026 by Posit Software, PBC
package indexer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/lua"
)

// LuaParser extracts structured information from Lua source files using tree-sitter.
type LuaParser struct {
	srcRoot  string
	excludes []string
	lang     *sitter.Language
}

// NewLuaParser creates a new Lua parser.
func NewLuaParser(srcRoot string, excludes []string) *LuaParser {
	return &LuaParser{
		srcRoot:  srcRoot,
		excludes: excludes,
		lang:     lua.GetLanguage(),
	}
}

// Parse walks the source tree and extracts all file, function, and type information.
func (p *LuaParser) Parse(result *ParseResult) error {
	return filepath.Walk(p.srcRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if info.IsDir() {
			base := filepath.Base(path)
			if base == "node_modules" || base == ".luarocks" || strings.HasPrefix(base, ".") {
				return filepath.SkipDir
			}
			return nil
		}

		if !strings.HasSuffix(path, ".lua") {
			return nil
		}

		relPath, err := filepath.Rel(p.srcRoot, path)
		if err != nil {
			return nil
		}

		for _, pattern := range p.excludes {
			if matched, err := filepath.Match(pattern, relPath); err == nil && matched {
				return nil
			}
			if matched, err := filepath.Match(pattern, filepath.Base(path)); err == nil && matched {
				return nil
			}
		}

		return p.parseFile(path, relPath, result)
	})
}

func (p *LuaParser) parseFile(path, relPath string, result *ParseResult) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	parser := sitter.NewParser()
	parser.SetLanguage(p.lang)

	tree, err := parser.ParseCtx(context.Background(), nil, content)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: skipping %s: %v\n", relPath, err)
		return nil
	}
	defer tree.Close()

	root := tree.RootNode()

	dir := filepath.Dir(relPath)
	importPath := filepath.ToSlash(dir)

	fileInfo := &FileInfo{
		Path:       filepath.ToSlash(relPath),
		Package:    filepath.Base(dir),
		ImportPath: importPath,
	}

	p.extractDeclarations(root, content, fileInfo)

	fileInfo.ASTHash = hashString(string(content))

	if len(fileInfo.Functions) > 0 || len(fileInfo.Types) > 0 {
		result.Files[fileInfo.Path] = fileInfo

		if _, ok := result.Packages[importPath]; !ok {
			result.Packages[importPath] = &PackageInfo{
				ImportPath: importPath,
				Dir:        dir,
			}
		}
		result.Packages[importPath].Files = append(result.Packages[importPath].Files, fileInfo.Path)
	}

	return nil
}

func (p *LuaParser) extractDeclarations(root *sitter.Node, content []byte, fileInfo *FileInfo) {
	for i := 0; i < int(root.ChildCount()); i++ {
		child := root.Child(i)

		switch child.Type() {
		case "function_statement":
			if fn := p.extractFunctionStatement(child, content, fileInfo.Path); fn != nil {
				fileInfo.Functions = append(fileInfo.Functions, *fn)
			}

		case "variable_declaration":
			if fn := p.extractVarDeclFunction(child, content, fileInfo.Path); fn != nil {
				fileInfo.Functions = append(fileInfo.Functions, *fn)
			}

		case "module_return_statement":
			fns := p.extractReturnTableFunctions(child, content, fileInfo.Path)
			fileInfo.Functions = append(fileInfo.Functions, fns...)
		}
	}
}

func (p *LuaParser) extractFunctionStatement(node *sitter.Node, content []byte, filePath string) *FunctionInfo {
	// Check if this is a local function by looking for a "local" child.
	// It may not be at index 0 if doc comment nodes precede it.
	isLocal := false
	for i := 0; i < int(node.ChildCount()); i++ {
		c := node.Child(i)
		if c.Type() == "local" {
			isLocal = true
			break
		}
		// Stop searching once we hit the function keyword.
		if c.Type() == "function_start" {
			break
		}
	}

	var name, receiver, separator string

	if isLocal {
		// Local functions have a bare identifier as the name.
		for i := 0; i < int(node.ChildCount()); i++ {
			c := node.Child(i)
			if c.Type() == "identifier" {
				name = c.Content(content)
				break
			}
		}
	} else {
		// Non-local functions wrap the name in a function_name node.
		for i := 0; i < int(node.ChildCount()); i++ {
			c := node.Child(i)
			if c.Type() == "function_name" {
				name, receiver, separator = parseFunctionName(c, content)
				break
			}
		}
	}

	if name == "" {
		return nil
	}

	params := extractLuaParams(node, content)
	sig := buildLuaSignature(receiver, separator, name, params)
	doc := extractLuaFuncDoc(node, content)
	line := int(node.StartPoint().Row) + 1

	return &FunctionInfo{
		Name:      name,
		Receiver:  receiver,
		Signature: sig,
		Doc:       doc,
		File:      filePath,
		Line:      line,
		Exported:  !isLocal,
		ASTHash:   hashString(node.Content(content)),
		SigHash:   hashString(sig),
	}
}

// parseFunctionName extracts name, receiver, and separator from a function_name node.
// For "M.foo" returns ("foo", "M", "."). For "M:bar" returns ("bar", "M", ":").
// For "foo" returns ("foo", "", "").
func parseFunctionName(fnName *sitter.Node, content []byte) (name, receiver, separator string) {
	var identifiers []string
	for i := 0; i < int(fnName.ChildCount()); i++ {
		c := fnName.Child(i)
		switch c.Type() {
		case "identifier":
			identifiers = append(identifiers, c.Content(content))
		case "table_dot":
			separator = "."
		case "table_colon":
			separator = ":"
		}
	}

	if len(identifiers) >= 2 {
		return identifiers[len(identifiers)-1], identifiers[0], separator
	}
	if len(identifiers) == 1 {
		return identifiers[0], "", ""
	}
	return "", "", ""
}

func (p *LuaParser) extractVarDeclFunction(node *sitter.Node, content []byte, filePath string) *FunctionInfo {
	// Look for variable_declarator with a function value.
	// Pattern: M.foo = function(...) end
	var nameNode, valueNode *sitter.Node
	for i := 0; i < int(node.ChildCount()); i++ {
		c := node.Child(i)
		if c.Type() == "variable_declarator" {
			nameNode = c
		}
		if c.Type() == "function" {
			valueNode = c
		}
	}

	if nameNode == nil || valueNode == nil {
		return nil
	}

	// Parse the variable_declarator to get receiver and name.
	var identifiers []string
	for i := 0; i < int(nameNode.ChildCount()); i++ {
		c := nameNode.Child(i)
		if c.Type() == "identifier" {
			identifiers = append(identifiers, c.Content(content))
		}
	}

	if len(identifiers) == 0 {
		return nil
	}

	var name, receiver string
	if len(identifiers) >= 2 {
		receiver = identifiers[0]
		name = identifiers[len(identifiers)-1]
	} else {
		name = identifiers[0]
	}

	params := extractLuaParams(valueNode, content)
	sig := buildLuaSignature(receiver, ".", name, params)
	doc := extractLuaPrecedingComment(node, content)
	line := int(node.StartPoint().Row) + 1

	return &FunctionInfo{
		Name:      name,
		Receiver:  receiver,
		Signature: sig,
		Doc:       doc,
		File:      filePath,
		Line:      line,
		Exported:  true,
		ASTHash:   hashString(node.Content(content)),
		SigHash:   hashString(sig),
	}
}

func (p *LuaParser) extractReturnTableFunctions(node *sitter.Node, content []byte, filePath string) []FunctionInfo {
	// Find the tableconstructor inside the module_return_statement.
	var tableNode *sitter.Node
	for i := 0; i < int(node.ChildCount()); i++ {
		c := node.Child(i)
		if c.Type() == "tableconstructor" {
			tableNode = c
			break
		}
	}
	if tableNode == nil {
		return nil
	}

	// Collect comments that appear as direct children of tableconstructor
	// (before the fieldlist — this covers the first field's doc comment).
	var preFieldlistComment *sitter.Node
	var fieldlistNode *sitter.Node
	for i := 0; i < int(tableNode.ChildCount()); i++ {
		c := tableNode.Child(i)
		if c.Type() == "comment" {
			preFieldlistComment = c
		}
		if c.Type() == "fieldlist" {
			fieldlistNode = c
			break
		}
	}

	if fieldlistNode == nil {
		return nil
	}

	var funcs []FunctionInfo
	var lastComment *sitter.Node

	for i := 0; i < int(fieldlistNode.ChildCount()); i++ {
		c := fieldlistNode.Child(i)

		if c.Type() == "comment" {
			lastComment = c
			continue
		}

		if c.Type() != "field" {
			continue
		}

		nameNode := c.ChildByFieldName("name")
		valueNode := c.ChildByFieldName("value")
		if nameNode == nil || valueNode == nil || valueNode.Type() != "function" {
			continue
		}

		name := nameNode.Content(content)
		params := extractLuaParams(valueNode, content)
		sig := buildLuaSignature("", "", name, params)
		line := int(c.StartPoint().Row) + 1

		// Associate doc comment: use lastComment if adjacent, else check preFieldlistComment for first field.
		var doc string
		if lastComment != nil && int(c.StartPoint().Row)-int(lastComment.EndPoint().Row) <= 1 {
			doc = cleanLuaComment(lastComment.Content(content))
		} else if preFieldlistComment != nil && int(c.StartPoint().Row)-int(preFieldlistComment.EndPoint().Row) <= 1 {
			doc = cleanLuaComment(preFieldlistComment.Content(content))
			preFieldlistComment = nil // Only use once.
		}

		funcs = append(funcs, FunctionInfo{
			Name:      name,
			Signature: sig,
			Doc:       doc,
			File:      filePath,
			Line:      line,
			Exported:  true,
			ASTHash:   hashString(c.Content(content)),
			SigHash:   hashString(sig),
		})

		lastComment = nil
	}

	return funcs
}

// extractLuaParams returns the parameter text from a function or function_statement node.
func extractLuaParams(node *sitter.Node, content []byte) string {
	for i := 0; i < int(node.ChildCount()); i++ {
		c := node.Child(i)
		if c.Type() == "parameter_list" {
			return c.Content(content)
		}
	}
	return ""
}

func buildLuaSignature(receiver, separator, name, params string) string {
	var sig string
	if receiver != "" {
		sig = fmt.Sprintf("function %s%s%s(%s)", receiver, separator, name, params)
	} else {
		sig = fmt.Sprintf("function %s(%s)", name, params)
	}
	return sig
}

// extractLuaFuncDoc extracts doc comments from a function_statement's documentation children.
func extractLuaFuncDoc(node *sitter.Node, content []byte) string {
	var lines []string
	for i := 0; i < int(node.ChildCount()); i++ {
		c := node.Child(i)
		t := c.Type()
		if t == "emmy_documentation" || t == "comment" {
			// Check if this is a documentation-field child by checking position:
			// documentation children come before the function keyword.
			if c.StartPoint().Row < node.EndPoint().Row {
				cleaned := cleanLuaComment(c.Content(content))
				if cleaned != "" {
					lines = append(lines, cleaned)
				}
			}
		}
		// Stop once we hit the function body (past the documentation children).
		if t == "function_start" || t == "function_name" || t == "identifier" {
			break
		}
	}
	return strings.Join(lines, " ")
}

// extractLuaPrecedingComment walks PrevSibling() to collect adjacent comment lines.
func extractLuaPrecedingComment(node *sitter.Node, content []byte) string {
	var lines []string
	prev := node.PrevSibling()
	for prev != nil && prev.Type() == "comment" {
		if int(node.StartPoint().Row)-int(prev.EndPoint().Row) > 1 {
			break
		}
		lines = append(lines, cleanLuaComment(prev.Content(content)))
		node = prev
		prev = prev.PrevSibling()
	}
	// Reverse since we walked backwards.
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	return strings.Join(lines, " ")
}

// cleanLuaComment strips Lua comment markers from a comment string.
func cleanLuaComment(text string) string {
	text = strings.TrimSpace(text)
	// Strip --- before -- (greedy-first).
	if strings.HasPrefix(text, "---") {
		text = text[3:]
	} else if strings.HasPrefix(text, "--") {
		text = text[2:]
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	return text
}
