// Copyright (C) 2026 by Posit Software, PBC
package indexer

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// testdataDir returns the absolute path to the testdata directory.
func testdataDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata")
}

// findFunc returns the FunctionInfo with the given name, or nil.
func findFunc(funcs []FunctionInfo, name string) *FunctionInfo {
	for i := range funcs {
		if funcs[i].Name == name {
			return &funcs[i]
		}
	}
	return nil
}

// findType returns the TypeInfo with the given name, or nil.
func findType(types []TypeInfo, name string) *TypeInfo {
	for i := range types {
		if types[i].Name == name {
			return &types[i]
		}
	}
	return nil
}

// findFuncWithReceiver returns the FunctionInfo with the given name and receiver, or nil.
func findFuncWithReceiver(funcs []FunctionInfo, name, receiver string) *FunctionInfo {
	for i := range funcs {
		if funcs[i].Name == name && funcs[i].Receiver == receiver {
			return &funcs[i]
		}
	}
	return nil
}

// --- Go Parser ---

func TestGoParser(t *testing.T) {
	srcRoot := filepath.Join(testdataDir(), "go")
	parser := NewParser(srcRoot, "github.com/example/testdata")
	result, err := parser.Parse()
	if err != nil {
		t.Fatalf("Parse() error: %v", err)
	}

	// Should have at least one file.
	if len(result.Files) == 0 {
		t.Fatal("expected at least one file parsed")
	}

	// Find cache.go.
	var fileInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "cache.go" {
			fileInfo = f
			break
		}
	}
	if fileInfo == nil {
		t.Fatal("cache.go not found in parsed files")
	}

	// Check package name.
	if fileInfo.Package != "cache" {
		t.Errorf("Package = %q, want %q", fileInfo.Package, "cache")
	}

	// Check functions.
	expectedFuncs := []struct {
		name     string
		receiver string
		exported bool
	}{
		{"New", "", true},
		{"Get", "*Cache", true},
		{"Set", "*Cache", true},
		{"Delete", "*Cache", true},
		{"Size", "*Cache", true},
		{"Purge", "*Cache", true},
	}

	for _, exp := range expectedFuncs {
		fn := findFunc(fileInfo.Functions, exp.name)
		if fn == nil {
			t.Errorf("function %s not found", exp.name)
			continue
		}
		if fn.Exported != exp.exported {
			t.Errorf("function %s: Exported = %v, want %v", exp.name, fn.Exported, exp.exported)
		}
		if fn.Receiver != exp.receiver {
			t.Errorf("function %s: Receiver = %q, want %q", exp.name, fn.Receiver, exp.receiver)
		}
		if fn.Line == 0 {
			t.Errorf("function %s: Line = 0, want non-zero", exp.name)
		}
		if fn.Signature == "" {
			t.Errorf("function %s: Signature is empty", exp.name)
		}
	}

	// Check types.
	entry := findType(fileInfo.Types, "Entry")
	if entry == nil {
		t.Fatal("type Entry not found")
	}
	if entry.Kind != "struct" {
		t.Errorf("Entry.Kind = %q, want %q", entry.Kind, "struct")
	}
	if !entry.Exported {
		t.Error("Entry should be exported")
	}

	cache := findType(fileInfo.Types, "Cache")
	if cache == nil {
		t.Fatal("type Cache not found")
	}
	if cache.Kind != "struct" {
		t.Errorf("Cache.Kind = %q, want %q", cache.Kind, "struct")
	}
}

// --- TypeScript Parser ---

func TestTypeScriptParser(t *testing.T) {
	srcRoot := filepath.Join(testdataDir(), "typescript")
	parser := NewTSParser(srcRoot, nil)
	result := NewParseResult()
	if err := parser.Parse(result); err != nil {
		t.Fatalf("Parse() error: %v", err)
	}

	if len(result.Files) == 0 {
		t.Fatal("expected at least one file parsed")
	}

	var fileInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "api-client.ts" {
			fileInfo = f
			break
		}
	}
	if fileInfo == nil {
		t.Fatal("api-client.ts not found in parsed files")
	}

	// Should have exported functions.
	if len(fileInfo.Functions) == 0 {
		t.Fatal("expected functions in api-client.ts")
	}

	// Check for createClient.
	fn := findFunc(fileInfo.Functions, "createClient")
	if fn == nil {
		t.Error("function createClient not found")
	} else {
		if !fn.Exported {
			t.Error("createClient should be exported")
		}
		if fn.Line == 0 {
			t.Error("createClient: Line = 0, want non-zero")
		}
	}

	// Check for types.
	if len(fileInfo.Types) == 0 {
		t.Fatal("expected types in api-client.ts")
	}

	apiConfig := findType(fileInfo.Types, "ApiClientConfig")
	if apiConfig == nil {
		t.Error("type ApiClientConfig not found")
	} else if apiConfig.Kind != "interface" {
		t.Errorf("ApiClientConfig.Kind = %q, want %q", apiConfig.Kind, "interface")
	}
}

// --- Vue SFC Parser ---

func TestVueParser(t *testing.T) {
	srcRoot := filepath.Join(testdataDir(), "vue")
	parser := NewTSParser(srcRoot, nil)
	result := NewParseResult()
	if err := parser.Parse(result); err != nil {
		t.Fatalf("Parse() error: %v", err)
	}

	if len(result.Files) == 0 {
		t.Fatal("expected at least one file parsed")
	}

	var fileInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "SearchBar.vue" {
			fileInfo = f
			break
		}
	}
	if fileInfo == nil {
		t.Fatal("SearchBar.vue not found in parsed files")
	}

	// Vue files should produce functions from the <script> block.
	if len(fileInfo.Functions) == 0 {
		t.Error("expected functions in SearchBar.vue")
	}
}

// --- Python Parser ---

func TestPythonParser(t *testing.T) {
	srcRoot := filepath.Join(testdataDir(), "python")
	parser := NewPythonParser(srcRoot, nil)
	result := NewParseResult()
	if err := parser.Parse(result); err != nil {
		t.Fatalf("Parse() error: %v", err)
	}

	if len(result.Files) == 0 {
		t.Fatal("expected at least one file parsed")
	}

	var fileInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "data_pipeline.py" {
			fileInfo = f
			break
		}
	}
	if fileInfo == nil {
		t.Fatal("data_pipeline.py not found in parsed files")
	}

	// Check for Pipeline class.
	pipeline := findType(fileInfo.Types, "Pipeline")
	if pipeline == nil {
		t.Error("type Pipeline not found")
	} else if pipeline.Kind != "class" {
		t.Errorf("Pipeline.Kind = %q, want %q", pipeline.Kind, "class")
	}

	// Check for TransformError class.
	transformErr := findType(fileInfo.Types, "TransformError")
	if transformErr == nil {
		t.Error("type TransformError not found")
	}

	// Check for standalone functions.
	filterStep := findFunc(fileInfo.Functions, "filter_step")
	if filterStep == nil {
		t.Error("function filter_step not found")
	}

	mapField := findFunc(fileInfo.Functions, "map_field")
	if mapField == nil {
		t.Error("function map_field not found")
	}
}

// --- C/C++ Parser ---

func TestCParser(t *testing.T) {
	srcRoot := filepath.Join(testdataDir(), "c")
	parser := NewCParser(srcRoot, nil)
	result := NewParseResult()
	if err := parser.Parse(result); err != nil {
		t.Fatalf("Parse() error: %v", err)
	}

	if len(result.Files) == 0 {
		t.Fatal("expected at least one file parsed")
	}

	// Check header file for type definitions.
	var headerInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "hash_table.h" {
			headerInfo = f
			break
		}
	}
	if headerInfo == nil {
		t.Fatal("hash_table.h not found in parsed files")
	}

	// Should have struct types.
	if len(headerInfo.Types) == 0 {
		t.Error("expected types in hash_table.h")
	}

	hashTable := findType(headerInfo.Types, "HashTable")
	if hashTable == nil {
		t.Error("type HashTable not found in header")
	}

	// Should have function declarations.
	if len(headerInfo.Functions) == 0 {
		t.Error("expected function declarations in hash_table.h")
	}

	create := findFunc(headerInfo.Functions, "hash_table_create")
	if create == nil {
		t.Error("function hash_table_create not found in header")
	}

	// Check C++ file.
	var cppInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "string_pool.cpp" {
			cppInfo = f
			break
		}
	}
	if cppInfo == nil {
		t.Fatal("string_pool.cpp not found in parsed files")
	}

	// Should have StringPool class.
	stringPool := findType(cppInfo.Types, "StringPool")
	if stringPool == nil {
		t.Error("type StringPool not found in string_pool.cpp")
	} else if stringPool.Kind != "class" {
		t.Errorf("StringPool.Kind = %q, want %q", stringPool.Kind, "class")
	}
}

// --- R Parser ---

func TestRParser(t *testing.T) {
	srcRoot := filepath.Join(testdataDir(), "r")
	// Use regex fallback (no Rscript dependency in tests).
	parser := NewRParserWithConfig(srcRoot, nil, "", "")
	result := NewParseResult()
	if err := parser.Parse(result); err != nil {
		t.Fatalf("Parse() error: %v", err)
	}

	if len(result.Files) == 0 {
		t.Fatal("expected at least one file parsed")
	}

	var fileInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "statistics.R" {
			fileInfo = f
			break
		}
	}
	if fileInfo == nil {
		t.Fatal("statistics.R not found in parsed files")
	}

	// Check for expected functions.
	expectedFuncs := []string{"weighted_mean", "moving_average", "se_mean", "normalize"}
	for _, name := range expectedFuncs {
		fn := findFunc(fileInfo.Functions, name)
		if fn == nil {
			t.Errorf("function %s not found", name)
			continue
		}
		if fn.Line == 0 {
			t.Errorf("function %s: Line = 0, want non-zero", name)
		}
	}

	// weighted_mean should have roxygen doc.
	wm := findFunc(fileInfo.Functions, "weighted_mean")
	if wm != nil && wm.Doc == "" {
		t.Error("weighted_mean should have a doc comment from roxygen")
	}
}

// --- Lua Parser ---

func TestLuaParser(t *testing.T) {
	srcRoot := filepath.Join(testdataDir(), "lua")
	parser := NewLuaParser(srcRoot, nil)
	result := NewParseResult()
	if err := parser.Parse(result); err != nil {
		t.Fatalf("Parse() error: %v", err)
	}

	// empty.lua should not appear.
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "empty.lua" {
			t.Error("empty.lua should not appear in results (no functions)")
		}
	}

	// --- event_emitter.lua ---

	var emitterInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "event_emitter.lua" {
			emitterInfo = f
			break
		}
	}
	if emitterInfo == nil {
		t.Fatal("event_emitter.lua not found in parsed files")
	}

	// Module method: function M:new(name)
	newFn := findFunc(emitterInfo.Functions, "new")
	if newFn == nil {
		t.Error("function new not found")
	} else {
		if newFn.Receiver != "M" {
			t.Errorf("new.Receiver = %q, want %q", newFn.Receiver, "M")
		}
		if newFn.Line == 0 {
			t.Error("new: Line = 0, want non-zero")
		}
		if newFn.Signature == "" {
			t.Error("new: Signature is empty")
		}
		if !newFn.Exported {
			t.Error("new should be exported")
		}
		// Multi-line doc comment should be captured.
		if newFn.Doc == "" {
			t.Error("new should have a doc comment")
		}
		if !strings.Contains(newFn.Doc, "Create a new EventEmitter") {
			t.Errorf("new.Doc = %q, want to contain 'Create a new EventEmitter'", newFn.Doc)
		}
	}

	// Module method: function M:on(event, callback)
	onFn := findFunc(emitterInfo.Functions, "on")
	if onFn == nil {
		t.Error("function on not found")
	} else {
		if onFn.Receiver != "M" {
			t.Errorf("on.Receiver = %q, want %q", onFn.Receiver, "M")
		}
	}

	// Module function: function M.emit(self, event, ...)
	emitFn := findFunc(emitterInfo.Functions, "emit")
	if emitFn == nil {
		t.Error("function emit not found")
	} else {
		if emitFn.Receiver != "M" {
			t.Errorf("emit.Receiver = %q, want %q", emitFn.Receiver, "M")
		}
	}

	// Local function: local function clear_listeners(emitter, event)
	clearFn := findFunc(emitterInfo.Functions, "clear_listeners")
	if clearFn == nil {
		t.Error("function clear_listeners not found")
	} else {
		if clearFn.Exported {
			t.Error("clear_listeners should not be exported")
		}
		if clearFn.Doc == "" {
			t.Error("clear_listeners should have a doc comment")
		}
	}

	// Variable declaration: M.once = function(self, event, callback)
	onceFn := findFunc(emitterInfo.Functions, "once")
	if onceFn == nil {
		t.Error("function once not found")
	} else {
		if onceFn.Receiver != "M" {
			t.Errorf("once.Receiver = %q, want %q", onceFn.Receiver, "M")
		}
	}

	// Top-level function: function log_event(event, data)
	logFn := findFunc(emitterInfo.Functions, "log_event")
	if logFn == nil {
		t.Error("function log_event not found")
	} else {
		if !logFn.Exported {
			t.Error("log_event should be exported")
		}
	}

	// --- filter.lua ---

	var filterInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "filter.lua" {
			filterInfo = f
			break
		}
	}
	if filterInfo == nil {
		t.Fatal("filter.lua not found in parsed files")
	}

	// Local function: local function is_hidden(el)
	isHiddenFn := findFunc(filterInfo.Functions, "is_hidden")
	if isHiddenFn == nil {
		t.Error("function is_hidden not found")
	} else {
		if isHiddenFn.Exported {
			t.Error("is_hidden should not be exported")
		}
	}

	// Table field function: CodeBlock (first field, comment outside fieldlist)
	codeBlockFn := findFunc(filterInfo.Functions, "CodeBlock")
	if codeBlockFn == nil {
		t.Error("function CodeBlock not found")
	} else {
		if !codeBlockFn.Exported {
			t.Error("CodeBlock should be exported")
		}
		if codeBlockFn.Receiver != "" {
			t.Errorf("CodeBlock.Receiver = %q, want empty", codeBlockFn.Receiver)
		}
		if codeBlockFn.Doc == "" {
			t.Error("CodeBlock should have a doc comment")
		}
	}

	// Table field function: Div (non-first field, comment inside fieldlist)
	divFn := findFunc(filterInfo.Functions, "Div")
	if divFn == nil {
		t.Error("function Div not found")
	} else {
		if !divFn.Exported {
			t.Error("Div should be exported")
		}
		if divFn.Doc == "" {
			t.Error("Div should have a doc comment")
		}
	}

	// Non-function table field "traverse" should NOT be extracted.
	traverseFn := findFunc(filterInfo.Functions, "traverse")
	if traverseFn != nil {
		t.Error("traverse should not be extracted (not a function)")
	}

	// --- event_emitter.lua: nested function ---

	// wrapper is a local function nested inside M.once — should be found but not exported.
	wrapperFn := findFunc(emitterInfo.Functions, "wrapper")
	if wrapperFn == nil {
		t.Error("function wrapper not found (nested local function inside M.once)")
	} else {
		if wrapperFn.Exported {
			t.Error("wrapper should not be exported (nested)")
		}
	}

	// --- nested.lua ---

	var nestedInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "nested.lua" {
			nestedInfo = f
			break
		}
	}
	if nestedInfo == nil {
		t.Fatal("nested.lua not found in parsed files")
	}

	// Top-level function: function outer() — exported.
	outerFn := findFunc(nestedInfo.Functions, "outer")
	if outerFn == nil {
		t.Error("function outer not found")
	} else {
		if !outerFn.Exported {
			t.Error("outer should be exported")
		}
	}

	// Nested local function: local function inner_helper(x) — not exported.
	innerFn := findFunc(nestedInfo.Functions, "inner_helper")
	if innerFn == nil {
		t.Error("function inner_helper not found (nested local function)")
	} else {
		if innerFn.Exported {
			t.Error("inner_helper should not be exported (nested)")
		}
	}

	// Nested function M.name: function utils.process(data) — not exported.
	processFn := findFunc(nestedInfo.Functions, "process")
	if processFn == nil {
		t.Error("function process not found (nested dotted function)")
	} else {
		if processFn.Receiver != "utils" {
			t.Errorf("process.Receiver = %q, want %q", processFn.Receiver, "utils")
		}
		if processFn.Exported {
			t.Error("process should not be exported (nested)")
		}
	}

	// Nested local var = function: local transform = function(val) — not exported.
	transformFn := findFunc(nestedInfo.Functions, "transform")
	if transformFn == nil {
		t.Error("function transform not found (nested local var = function)")
	} else {
		if transformFn.Exported {
			t.Error("transform should not be exported (nested + local)")
		}
	}

	// Nested table field: Handler = function(el) — not exported (inside outer).
	handlerFn := findFunc(nestedInfo.Functions, "Handler")
	if handlerFn == nil {
		t.Error("function Handler not found (nested table field function)")
	} else {
		if handlerFn.Exported {
			t.Error("Handler should not be exported (nested)")
		}
	}

	// Bracket key: ['special'] = function(args) — not exported (inside outer).
	specialFn := findFunc(nestedInfo.Functions, "special")
	if specialFn == nil {
		t.Error("function special not found (bracket key table field)")
	} else {
		if specialFn.Exported {
			t.Error("special should not be exported (nested)")
		}
	}

	// Top-level local function: local function top_local() — not exported.
	topLocalFn := findFunc(nestedInfo.Functions, "top_local")
	if topLocalFn == nil {
		t.Error("function top_local not found")
	} else {
		if topLocalFn.Exported {
			t.Error("top_local should not be exported (local)")
		}
	}

	// Top-level var decl: M.setup = function(config) — exported.
	setupFn := findFunc(nestedInfo.Functions, "setup")
	if setupFn == nil {
		t.Error("function setup not found")
	} else {
		if setupFn.Receiver != "M" {
			t.Errorf("setup.Receiver = %q, want %q", setupFn.Receiver, "M")
		}
		if !setupFn.Exported {
			t.Error("setup should be exported")
		}
		if setupFn.Doc == "" {
			t.Error("setup should have a doc comment")
		}
	}
}

// --- Rust Parser ---

func TestRustParser(t *testing.T) {
	srcRoot := filepath.Join(testdataDir(), "rust")
	parser := NewRustParser(srcRoot, nil)
	result := NewParseResult()
	if err := parser.Parse(result); err != nil {
		t.Fatalf("Parse() error: %v", err)
	}

	if len(result.Files) == 0 {
		t.Fatal("expected at least one file parsed")
	}

	var fileInfo *FileInfo
	for _, f := range result.Files {
		if filepath.Base(f.Path) == "connection_pool.rs" {
			fileInfo = f
			break
		}
	}
	if fileInfo == nil {
		t.Fatal("connection_pool.rs not found in parsed files")
	}

	// FileInfo.Doc should contain the //! module doc comment.
	if fileInfo.Doc == "" {
		t.Error("FileInfo.Doc should be populated from //! inner doc comments")
	}
	if !strings.Contains(fileInfo.Doc, "connection pool") {
		t.Errorf("FileInfo.Doc = %q, expected to contain 'connection pool'", fileInfo.Doc)
	}

	// --- Functions ---

	// Free public function.
	process := findFunc(fileInfo.Functions, "process")
	if process == nil {
		t.Error("function process not found")
	} else {
		if !process.Exported {
			t.Error("process should be exported")
		}
		if process.Receiver != "" {
			t.Errorf("process.Receiver = %q, want empty", process.Receiver)
		}
		if process.Line == 0 {
			t.Error("process.Line = 0, want non-zero")
		}
		if process.Signature == "" {
			t.Error("process.Signature is empty")
		}
		// Signature should contain the generic parameter.
		if !strings.Contains(process.Signature, "<T:") && !strings.Contains(process.Signature, "<T :") {
			t.Errorf("process.Signature = %q, expected generic parameter", process.Signature)
		}
	}

	// Free private function.
	helper := findFunc(fileInfo.Functions, "helper_internal")
	if helper == nil {
		t.Error("function helper_internal not found")
	} else {
		if helper.Exported {
			t.Error("helper_internal should not be exported")
		}
	}

	// Multi-line /// doc comment on process should capture all lines.
	if process != nil {
		if !strings.Contains(process.Doc, "Process") && !strings.Contains(process.Doc, "collection") {
			t.Errorf("process.Doc = %q, expected multi-line doc content", process.Doc)
		}
		// Should have content from multiple lines.
		if !strings.Contains(process.Doc, "Transforms") && !strings.Contains(process.Doc, "string representation") {
			t.Errorf("process.Doc = %q, expected content from second/third doc lines", process.Doc)
		}
	}

	// --- Impl block methods ---

	// Pool<T>.new
	poolNew := findFuncWithReceiver(fileInfo.Functions, "new", "Pool")
	if poolNew == nil {
		t.Error("method Pool.new not found")
	} else {
		if !poolNew.Exported {
			t.Error("Pool.new should be exported")
		}
		if poolNew.Receiver != "Pool" {
			t.Errorf("Pool.new.Receiver = %q, want %q", poolNew.Receiver, "Pool")
		}
	}

	// Pool<T>.acquire (has where clause).
	poolAcquire := findFuncWithReceiver(fileInfo.Functions, "acquire", "Pool")
	if poolAcquire == nil {
		t.Error("method Pool.acquire not found")
	} else if poolAcquire.Signature == "" {
		t.Error("Pool.acquire.Signature is empty")
	}

	// Pool<T>.release (pub method).
	poolRelease := findFuncWithReceiver(fileInfo.Functions, "release", "Pool")
	if poolRelease == nil {
		t.Error("method Pool.release not found")
	} else if !poolRelease.Exported {
		t.Error("Pool.release should be exported")
	}

	// Pool<T>.evict_idle (private method).
	evict := findFuncWithReceiver(fileInfo.Functions, "evict_idle", "Pool")
	if evict == nil {
		t.Error("method Pool.evict_idle not found")
	} else if evict.Exported {
		t.Error("Pool.evict_idle should not be exported")
	}

	// Trait impl: TcpStream.connect.
	tcpConnect := findFuncWithReceiver(fileInfo.Functions, "connect", "TcpStream")
	if tcpConnect == nil {
		t.Error("method TcpStream.connect not found")
	} else if tcpConnect.Receiver != "TcpStream" {
		t.Errorf("TcpStream.connect.Receiver = %q, want %q", tcpConnect.Receiver, "TcpStream")
	}

	// PoolError.fmt (impl Display for PoolError).
	poolFmt := findFuncWithReceiver(fileInfo.Functions, "fmt", "PoolError")
	if poolFmt == nil {
		t.Error("method PoolError.fmt not found")
	}

	// Block doc comment (/** ... */) on helper_internal.
	if helper != nil && helper.Doc == "" {
		t.Error("helper_internal should have a doc comment from /** block */")
	}
	if helper != nil && !strings.Contains(helper.Doc, "internal helper") {
		t.Errorf("helper_internal.Doc = %q, expected to contain 'internal helper'", helper.Doc)
	}

	// Scoped impl type: crate::network::Endpoint.address.
	address := findFuncWithReceiver(fileInfo.Functions, "address", "Endpoint")
	if address == nil {
		t.Error("method Endpoint.address not found (from impl crate::network::Endpoint)")
	}

	// --- Trait methods ---

	// Trait method declarations (function_signature_item).
	traitConnect := findFuncWithReceiver(fileInfo.Functions, "connect", "Connection")
	if traitConnect == nil {
		t.Error("trait method Connection.connect not found")
	} else {
		if traitConnect.Signature == "" {
			t.Error("Connection.connect.Signature is empty")
		}
		// Trait method signatures should NOT end with semicolons.
		if strings.HasSuffix(traitConnect.Signature, ";") {
			t.Error("Connection.connect.Signature should not end with semicolon")
		}
		if traitConnect.Doc == "" {
			t.Error("Connection.connect should have a doc comment")
		}
	}

	// Default trait method implementation.
	traitPing := findFuncWithReceiver(fileInfo.Functions, "ping", "Connection")
	if traitPing == nil {
		t.Error("default trait method Connection.ping not found")
	}

	// --- Types ---

	// Struct with fields.
	poolConfig := findType(fileInfo.Types, "PoolConfig")
	if poolConfig == nil {
		t.Error("type PoolConfig not found")
	} else {
		if poolConfig.Kind != "struct" {
			t.Errorf("PoolConfig.Kind = %q, want %q", poolConfig.Kind, "struct")
		}
		if !poolConfig.Exported {
			t.Error("PoolConfig should be exported")
		}
		if len(poolConfig.Fields) == 0 {
			t.Error("PoolConfig should have fields")
		} else {
			// Check for max_size field.
			found := false
			for _, f := range poolConfig.Fields {
				if f.Name == "max_size" {
					found = true
					if f.Type != "usize" {
						t.Errorf("max_size.Type = %q, want %q", f.Type, "usize")
					}
				}
			}
			if !found {
				t.Error("field max_size not found in PoolConfig")
			}
		}
		if poolConfig.Doc == "" {
			t.Error("PoolConfig should have a doc comment")
		}
	}

	// Private struct (no pub).
	poolStats := findType(fileInfo.Types, "PoolStats")
	if poolStats == nil {
		t.Error("type PoolStats not found")
	} else if poolStats.Exported {
		t.Error("PoolStats should not be exported")
	}

	// Enum.
	poolError := findType(fileInfo.Types, "PoolError")
	if poolError == nil {
		t.Error("type PoolError not found")
	} else {
		if poolError.Kind != "enum" {
			t.Errorf("PoolError.Kind = %q, want %q", poolError.Kind, "enum")
		}
		if !poolError.Exported {
			t.Error("PoolError should be exported")
		}
	}

	// Trait.
	connTrait := findType(fileInfo.Types, "Connection")
	if connTrait == nil {
		t.Error("type Connection not found")
	} else {
		if connTrait.Kind != "interface" {
			t.Errorf("Connection.Kind = %q, want %q", connTrait.Kind, "interface")
		}
		if !connTrait.Exported {
			t.Error("Connection should be exported")
		}
	}

	// Type alias.
	poolResult := findType(fileInfo.Types, "PoolResult")
	if poolResult == nil {
		t.Error("type PoolResult not found")
	} else {
		if poolResult.Kind != "type" {
			t.Errorf("PoolResult.Kind = %q, want %q", poolResult.Kind, "type")
		}
	}

	// Tuple and unit structs should be extracted.
	pointType := findType(fileInfo.Types, "Point")
	if pointType == nil {
		t.Error("type Point not found (tuple struct)")
	} else {
		if pointType.Kind != "struct" {
			t.Errorf("Point.Kind = %q, want %q", pointType.Kind, "struct")
		}
		// Tuple structs should have no fields (no names to extract).
		if len(pointType.Fields) != 0 {
			t.Errorf("Point should have no fields (tuple struct), got %d", len(pointType.Fields))
		}
	}

	unitType := findType(fileInfo.Types, "Unit")
	if unitType == nil {
		t.Error("type Unit not found (unit struct)")
	}

	// Struct inside inline module.
	endpoint := findType(fileInfo.Types, "Endpoint")
	if endpoint == nil {
		t.Error("type Endpoint not found (from mod network)")
	}

	// --- Test module exclusion ---

	// Functions from #[cfg(test)] mod tests should NOT be present.
	testHelper := findFunc(fileInfo.Functions, "test_helper")
	if testHelper != nil {
		t.Error("test_helper should not be present (inside #[cfg(test)] mod tests)")
	}

	testPoolCreation := findFunc(fileInfo.Functions, "test_pool_creation")
	if testPoolCreation != nil {
		t.Error("test_pool_creation should not be present (inside #[cfg(test)] mod tests)")
	}

	// Functions from stacked-attribute test module should also be excluded.
	anotherTestHelper := findFunc(fileInfo.Functions, "another_test_helper")
	if anotherTestHelper != nil {
		t.Error("another_test_helper should not be present (inside #[cfg(test)] #[allow(dead_code)] mod)")
	}
}
