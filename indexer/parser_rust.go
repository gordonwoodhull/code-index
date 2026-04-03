// Copyright (C) 2026 by Posit Software, PBC
package indexer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/rust"
)

// RustParser extracts structured information from Rust source files using tree-sitter.
type RustParser struct {
	srcRoot  string
	excludes []string
	lang     *sitter.Language
}

// NewRustParser creates a new Rust parser.
func NewRustParser(srcRoot string, excludes []string) *RustParser {
	return &RustParser{
		srcRoot:  srcRoot,
		excludes: excludes,
		lang:     rust.GetLanguage(),
	}
}

// Parse walks the source tree and extracts all file, function, and type information.
func (p *RustParser) Parse(result *ParseResult) error {
	return filepath.Walk(p.srcRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if info.IsDir() {
			base := filepath.Base(path)
			if base == "target" || strings.HasPrefix(base, ".") {
				return filepath.SkipDir
			}
			return nil
		}

		if filepath.Ext(path) != ".rs" {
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

func (p *RustParser) parseFile(path, relPath string, result *ParseResult) error {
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

	fileInfo.Doc = extractRustModuleDoc(root, content)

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

func (p *RustParser) extractDeclarations(node *sitter.Node, content []byte, fileInfo *FileInfo) {
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		nodeType := child.Type()

		switch nodeType {
		case "function_item":
			if fn := p.extractFunction(child, content, fileInfo.Path, ""); fn != nil {
				fileInfo.Functions = append(fileInfo.Functions, *fn)
			}

		case "impl_item":
			typeName := extractRustImplTypeName(child, content)
			if typeName == "" {
				continue
			}
			if body := child.ChildByFieldName("body"); body != nil {
				p.extractImplMethods(body, content, fileInfo, typeName)
			}

		case "struct_item":
			if t := p.extractStruct(child, content, fileInfo.Path); t != nil {
				fileInfo.Types = append(fileInfo.Types, *t)
			}

		case "enum_item":
			if t := p.extractEnum(child, content, fileInfo.Path); t != nil {
				fileInfo.Types = append(fileInfo.Types, *t)
			}

		case "trait_item":
			if t := p.extractTrait(child, content, fileInfo); t != nil {
				fileInfo.Types = append(fileInfo.Types, *t)
			}

		case "type_item":
			if t := p.extractTypeAlias(child, content, fileInfo.Path); t != nil {
				fileInfo.Types = append(fileInfo.Types, *t)
			}

		case "mod_item":
			if isTestModule(child, content) {
				continue
			}
			if body := child.ChildByFieldName("body"); body != nil {
				p.extractDeclarations(body, content, fileInfo)
			}
		}
	}
}

func (p *RustParser) extractFunction(node *sitter.Node, content []byte, filePath, receiver string) *FunctionInfo {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}

	name := nameNode.Content(content)
	sig := extractRustSignature(node, content)
	doc := extractRustDocComment(node, content)
	line := int(node.StartPoint().Row) + 1
	exported := isRustExported(node)

	return &FunctionInfo{
		Name:      name,
		Receiver:  receiver,
		Signature: sig,
		Doc:       doc,
		File:      filePath,
		Line:      line,
		Exported:  exported,
		ASTHash:   hashString(node.Content(content)),
		SigHash:   hashString(sig),
	}
}

func (p *RustParser) extractImplMethods(body *sitter.Node, content []byte, fileInfo *FileInfo, typeName string) {
	for i := 0; i < int(body.ChildCount()); i++ {
		child := body.Child(i)
		if child.Type() == "function_item" {
			if fn := p.extractFunction(child, content, fileInfo.Path, typeName); fn != nil {
				fileInfo.Functions = append(fileInfo.Functions, *fn)
			}
		}
	}
}

func (p *RustParser) extractStruct(node *sitter.Node, content []byte, filePath string) *TypeInfo {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}

	name := nameNode.Content(content)
	doc := extractRustDocComment(node, content)

	t := &TypeInfo{
		Name:     name,
		Kind:     "struct",
		Doc:      doc,
		File:     filePath,
		Line:     int(node.StartPoint().Row) + 1,
		Exported: isRustExported(node),
		ASTHash:  hashString(node.Content(content)),
	}

	if body := node.ChildByFieldName("body"); body != nil && body.Type() == "field_declaration_list" {
		for i := 0; i < int(body.ChildCount()); i++ {
			field := body.Child(i)
			if field.Type() != "field_declaration" {
				continue
			}
			fieldName := ""
			if fn := field.ChildByFieldName("name"); fn != nil {
				fieldName = fn.Content(content)
			}
			fieldType := ""
			if ft := field.ChildByFieldName("type"); ft != nil {
				fieldType = ft.Content(content)
			}
			if fieldName != "" {
				t.Fields = append(t.Fields, FieldInfo{Name: fieldName, Type: fieldType})
			}
		}
	}

	return t
}

func (p *RustParser) extractEnum(node *sitter.Node, content []byte, filePath string) *TypeInfo {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}

	name := nameNode.Content(content)
	doc := extractRustDocComment(node, content)

	return &TypeInfo{
		Name:     name,
		Kind:     "enum",
		Doc:      doc,
		File:     filePath,
		Line:     int(node.StartPoint().Row) + 1,
		Exported: isRustExported(node),
		ASTHash:  hashString(node.Content(content)),
	}
}

func (p *RustParser) extractTrait(node *sitter.Node, content []byte, fileInfo *FileInfo) *TypeInfo {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}

	name := nameNode.Content(content)
	doc := extractRustDocComment(node, content)

	// Extract trait method declarations and default implementations.
	if body := node.ChildByFieldName("body"); body != nil {
		for i := 0; i < int(body.ChildCount()); i++ {
			child := body.Child(i)
			switch child.Type() {
			case "function_signature_item":
				if fn := p.extractTraitMethodSignature(child, content, fileInfo.Path, name); fn != nil {
					fileInfo.Functions = append(fileInfo.Functions, *fn)
				}
			case "function_item":
				if fn := p.extractFunction(child, content, fileInfo.Path, name); fn != nil {
					fileInfo.Functions = append(fileInfo.Functions, *fn)
				}
			}
		}
	}

	return &TypeInfo{
		Name:     name,
		Kind:     "interface",
		Doc:      doc,
		File:     fileInfo.Path,
		Line:     int(node.StartPoint().Row) + 1,
		Exported: isRustExported(node),
		ASTHash:  hashString(node.Content(content)),
	}
}

func (p *RustParser) extractTraitMethodSignature(node *sitter.Node, content []byte, filePath, traitName string) *FunctionInfo {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}

	name := nameNode.Content(content)
	sig := strings.TrimSuffix(strings.TrimSpace(node.Content(content)), ";")
	if len(sig) > 200 {
		sig = sig[:200] + "..."
	}
	doc := extractRustDocComment(node, content)
	line := int(node.StartPoint().Row) + 1
	exported := isRustExported(node)

	return &FunctionInfo{
		Name:      name,
		Receiver:  traitName,
		Signature: sig,
		Doc:       doc,
		File:      filePath,
		Line:      line,
		Exported:  exported,
		ASTHash:   hashString(node.Content(content)),
		SigHash:   hashString(sig),
	}
}

func (p *RustParser) extractTypeAlias(node *sitter.Node, content []byte, filePath string) *TypeInfo {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}

	name := nameNode.Content(content)
	doc := extractRustDocComment(node, content)

	return &TypeInfo{
		Name:     name,
		Kind:     "type",
		Doc:      doc,
		File:     filePath,
		Line:     int(node.StartPoint().Row) + 1,
		Exported: isRustExported(node),
		ASTHash:  hashString(node.Content(content)),
	}
}

// extractRustSignature extracts the function signature (everything before the body).
func extractRustSignature(node *sitter.Node, content []byte) string {
	body := node.ChildByFieldName("body")
	if body != nil {
		sig := strings.TrimSpace(string(content[node.StartByte():body.StartByte()]))
		if len(sig) > 200 {
			sig = sig[:200] + "..."
		}
		return sig
	}
	// Fallback: use full text.
	text := node.Content(content)
	if len(text) > 200 {
		text = text[:200] + "..."
	}
	return text
}

// extractRustDocComment collects /// doc comments or /** block comments preceding a node.
func extractRustDocComment(node *sitter.Node, content []byte) string {
	prev := node.PrevSibling()
	if prev == nil {
		return ""
	}

	// Block comment (/** ... */) — single node.
	if prev.Type() == "block_comment" {
		text := prev.Content(content)
		if !strings.HasPrefix(text, "/**") {
			return "" // Regular /* */ comment, not a doc comment.
		}
		if int(node.StartPoint().Row)-int(prev.EndPoint().Row) > 1 {
			return ""
		}
		return cleanComment(text)
	}

	// Line comments (///) — collect consecutive siblings.
	var lines []string
	for prev != nil && prev.Type() == "line_comment" {
		text := prev.Content(content)
		if !strings.HasPrefix(text, "///") {
			break // Regular // comment, not a doc comment.
		}
		// Check adjacency with the next node.
		next := prev.NextSibling()
		if next != nil && int(next.StartPoint().Row)-int(prev.EndPoint().Row) > 1 {
			break
		}
		lines = append([]string{strings.TrimPrefix(text, "///")}, lines...)
		prev = prev.PrevSibling()
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.TrimSpace(strings.Join(lines, " "))
}

// extractRustModuleDoc collects //! inner doc comments at the top of a file.
func extractRustModuleDoc(root *sitter.Node, content []byte) string {
	var lines []string
	for i := 0; i < int(root.ChildCount()); i++ {
		child := root.Child(i)
		if child.Type() == "line_comment" {
			text := child.Content(content)
			if strings.HasPrefix(text, "//!") {
				lines = append(lines, strings.TrimPrefix(text, "//!"))
				continue
			}
		}
		// Skip inner attribute nodes (#![...]) at top of file.
		if child.Type() == "attribute_item" {
			continue
		}
		break
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.TrimSpace(strings.Join(lines, " "))
}

// extractRustImplTypeName extracts the concrete type name from an impl block.
func extractRustImplTypeName(node *sitter.Node, content []byte) string {
	typeNode := node.ChildByFieldName("type")
	if typeNode == nil {
		return ""
	}
	return extractRustBaseTypeName(typeNode, content)
}

// extractRustBaseTypeName extracts the simple type name from various type nodes.
func extractRustBaseTypeName(node *sitter.Node, content []byte) string {
	switch node.Type() {
	case "type_identifier":
		return node.Content(content)
	case "generic_type":
		for i := 0; i < int(node.ChildCount()); i++ {
			child := node.Child(i)
			if child.Type() == "type_identifier" || child.Type() == "scoped_type_identifier" {
				return extractRustBaseTypeName(child, content)
			}
		}
	case "scoped_type_identifier":
		for i := int(node.ChildCount()) - 1; i >= 0; i-- {
			if node.Child(i).Type() == "type_identifier" {
				return node.Child(i).Content(content)
			}
		}
	case "bounded_type", "dynamic_type":
		return ""
	}
	return node.Content(content)
}

// isRustExported checks for a visibility_modifier child (pub, pub(crate), etc.).
func isRustExported(node *sitter.Node) bool {
	for i := 0; i < int(node.ChildCount()); i++ {
		if node.Child(i).Type() == "visibility_modifier" {
			return true
		}
	}
	return false
}

// isTestModule checks if a mod_item has a preceding #[cfg(test)] attribute.
func isTestModule(node *sitter.Node, content []byte) bool {
	prev := node.PrevSibling()
	for prev != nil && prev.Type() == "attribute_item" {
		text := prev.Content(content)
		if text == "#[cfg(test)]" {
			return true
		}
		prev = prev.PrevSibling()
	}
	return false
}
