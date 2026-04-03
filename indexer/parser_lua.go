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
	p.walkNode(root, content, fileInfo, 0)
}

// walkNode recursively visits every node in the tree, extracting named function
// declarations at any nesting depth. funcDepth tracks how many function scopes
// deep we are, which determines the exported field.
func (p *LuaParser) walkNode(node *sitter.Node, content []byte, fileInfo *FileInfo, funcDepth int) {
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		childDepth := funcDepth

		switch child.Type() {
		case "function_statement":
			if fn := p.extractFunctionStatement(child, content, fileInfo.Path, funcDepth); fn != nil {
				fileInfo.Functions = append(fileInfo.Functions, *fn)
			}
			childDepth = funcDepth + 1

		case "variable_declaration":
			if fn := p.extractVarDeclFunction(child, content, fileInfo.Path, funcDepth); fn != nil {
				fileInfo.Functions = append(fileInfo.Functions, *fn)
			}
			// The `function` child node will increment depth when visited.

		case "field":
			if fn := p.extractFieldFunction(child, content, fileInfo.Path, funcDepth); fn != nil {
				fileInfo.Functions = append(fileInfo.Functions, *fn)
			}
			// The `function` child node will increment depth when visited.

		case "function":
			// Anonymous function expression — increment depth so that any
			// named declarations inside its body are marked as nested.
			childDepth = funcDepth + 1
		}

		p.walkNode(child, content, fileInfo, childDepth)
	}
}

func (p *LuaParser) extractFunctionStatement(node *sitter.Node, content []byte, filePath string, funcDepth int) *FunctionInfo {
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
		Exported:  !isLocal && funcDepth == 0,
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

func (p *LuaParser) extractVarDeclFunction(node *sitter.Node, content []byte, filePath string, funcDepth int) *FunctionInfo {
	// Look for variable_declarator with a function value.
	// Pattern: M.foo = function(...) end  or  local x = function(...) end
	isLocal := false
	var nameNode, valueNode *sitter.Node
	for i := 0; i < int(node.ChildCount()); i++ {
		c := node.Child(i)
		switch c.Type() {
		case "local":
			isLocal = true
		case "variable_declarator":
			nameNode = c
		case "function":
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

	var name, receiver, separator string
	if len(identifiers) >= 2 {
		receiver = identifiers[0]
		name = identifiers[len(identifiers)-1]
		separator = "."
	} else {
		name = identifiers[0]
	}

	params := extractLuaParams(valueNode, content)
	sig := buildLuaSignature(receiver, separator, name, params)
	doc := extractLuaFuncDoc(node, content)
	if doc == "" {
		doc = extractLuaPrecedingComment(node, content)
	}
	line := int(node.StartPoint().Row) + 1

	return &FunctionInfo{
		Name:      name,
		Receiver:  receiver,
		Signature: sig,
		Doc:       doc,
		File:      filePath,
		Line:      line,
		Exported:  !isLocal && funcDepth == 0,
		ASTHash:   hashString(node.Content(content)),
		SigHash:   hashString(sig),
	}
}

// extractFieldFunction extracts a function from a table field node.
// Handles: Name = function(), ['key'] = function(), ["key"] = function()
func (p *LuaParser) extractFieldFunction(node *sitter.Node, content []byte, filePath string, funcDepth int) *FunctionInfo {
	valueNode := node.ChildByFieldName("value")
	if valueNode == nil || valueNode.Type() != "function" {
		return nil
	}

	var name string
	if nameNode := node.ChildByFieldName("name"); nameNode != nil {
		name = nameNode.Content(content)
	} else {
		// Bracket-style key: ['key'] = function() or ["key"] = function()
		for i := 0; i < int(node.ChildCount()); i++ {
			c := node.Child(i)
			if c.Type() == "string" {
				name = stripLuaQuotes(c.Content(content))
				break
			}
		}
	}

	if name == "" {
		return nil
	}

	params := extractLuaParams(valueNode, content)
	sig := buildLuaSignature("", "", name, params)
	doc := extractFieldDoc(node, content)
	line := int(node.StartPoint().Row) + 1

	return &FunctionInfo{
		Name:      name,
		Signature: sig,
		Doc:       doc,
		File:      filePath,
		Line:      line,
		Exported:  funcDepth == 0,
		ASTHash:   hashString(node.Content(content)),
		SigHash:   hashString(sig),
	}
}

// extractFieldDoc finds a doc comment for a table field by searching preceding
// siblings, then falling back to the tableconstructor for the first field.
func extractFieldDoc(node *sitter.Node, content []byte) string {
	// Walk backwards through siblings, skipping commas, to find adjacent comment.
	prev := node.PrevSibling()
	for prev != nil {
		if isLuaComment(prev.Type()) {
			if int(node.StartPoint().Row)-int(prev.EndPoint().Row) <= 1 {
				return cleanLuaComment(prev.Content(content))
			}
			return ""
		}
		if prev.Type() == "field" {
			return "" // hit another field, no comment for us
		}
		prev = prev.PrevSibling()
	}

	// First field in fieldlist — check if tableconstructor has a comment
	// before the fieldlist (common in Pandoc filter return tables).
	parent := node.Parent()
	if parent == nil || parent.Type() != "fieldlist" {
		return ""
	}
	tableNode := parent.Parent()
	if tableNode == nil || tableNode.Type() != "tableconstructor" {
		return ""
	}
	for i := int(tableNode.ChildCount()) - 1; i >= 0; i-- {
		c := tableNode.Child(i)
		if isLuaComment(c.Type()) {
			if int(node.StartPoint().Row)-int(c.EndPoint().Row) <= 1 {
				return cleanLuaComment(c.Content(content))
			}
			return ""
		}
		if c.Type() == "fieldlist" {
			continue // skip the fieldlist itself, look before it
		}
	}
	return ""
}

// stripLuaQuotes removes surrounding quotes from a Lua string literal.
func stripLuaQuotes(s string) string {
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') {
		return s[1 : len(s)-1]
	}
	return s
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
func isLuaComment(nodeType string) bool {
	return nodeType == "comment" || nodeType == "emmy_documentation"
}

func extractLuaPrecedingComment(node *sitter.Node, content []byte) string {
	var lines []string
	prev := node.PrevSibling()
	for prev != nil && isLuaComment(prev.Type()) {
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
