package obfuscate

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"slices"
	"strings"
)

// Only edit the expressions we checked. In particular, keep comments, directives
// and line positions in the rest of the selected toolchain's source intact.
type insertion struct {
	pos  token.Pos
	text string
}

type tableWriter struct {
	table    string
	size     string
	callback string
	offsets  string
	key      string
	offset   string
	updater  string
	store    string
	name     string
}

func (w tableWriter) calls(body *ast.BlockStmt, increment ast.Stmt) (*ast.CallExpr, *ast.CallExpr) {
	size := nameSize(increment, w.size, w.name)
	if size == nil {
		return nil, nil
	}

	var write *ast.CallExpr

	for _, stmt := range body.List {
		assign, ok := stmt.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			continue
		}

		switch syntax(assign.Lhs[0]) {
		case w.callback:
			if assign.Tok != token.DEFINE {
				return nil, nil
			}

			write = w.writeCall(assign.Rhs[0])
		case "state." + w.table:
			if assign.Tok != token.ASSIGN || assign.Pos() < size.End() || !w.registered(assign.Rhs[0]) {
				return nil, nil
			}

			return size, write
		}
	}

	return nil, nil
}

func (w tableWriter) registered(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || syntax(call.Fun) != "state.addGeneratedSym" {
		return false
	}

	// Earlier linkers omitted the alignment argument.
	args := call.Args
	if len(args) != 4 && (len(args) != 5 || syntax(args[3]) != "1") {
		return false
	}

	return syntax(args[0]) == "ctxt" && syntax(args[1]) == `"runtime.`+w.table+`"` && syntax(args[2]) == w.size && syntax(args[len(args)-1]) == w.callback
}

func (w tableWriter) writeCall(expr ast.Expr) *ast.CallExpr {
	fn, ok := expr.(*ast.FuncLit)
	if !ok || syntax(fn.Type) != "func(ctxt *Link, s loader.Sym)" || len(fn.Body.List) != 2 {
		return nil
	}

	if syntax(fn.Body.List[0]) != w.updater+" := ctxt.loader.MakeSymbolUpdater(s)" {
		return nil
	}

	loop, ok := fn.Body.List[1].(*ast.RangeStmt)
	if !ok || loop.Tok != token.DEFINE || syntax(loop.X) != w.offsets || len(loop.Body.List) != 1 {
		return nil
	}

	if syntax(loop.Key) != w.key || syntax(loop.Value) != w.offset {
		return nil
	}

	stmt, ok := loop.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return nil
	}

	call, ok := stmt.X.(*ast.CallExpr)
	if !ok || syntax(call.Fun) != w.updater+"."+w.store || len(call.Args) != 2 {
		return nil
	}

	if syntax(call.Args[0]) != "int64("+w.offset+")" || syntax(call.Args[1]) != w.name {
		return nil
	}

	name, _ := call.Args[1].(*ast.CallExpr)

	return name
}

func patchTables(data []byte) (string, error) {
	set := token.NewFileSet()

	file, err := parser.ParseFile(set, "pcln.go", data, parser.SkipObjectResolution)
	if err != nil {
		return "", err
	}

	if file.Name.Name != "ld" {
		return "", fmt.Errorf("pcln.go: expected package ld")
	}

	functions := method(file, "state *pclntab", "generateFuncnametab")
	files := method(file, "state *pclntab", "generateFilenameTabs")
	link := method(file, "ctxt *Link", "pclntab")

	var edits []insertion

	wrap := func(call *ast.CallExpr, name string) {
		edits = append(edits, insertion{call.Pos(), name + "("}, insertion{call.End(), ")"})
	}

	size, write := functionNames(functions)
	if size == nil || write == nil {
		return "", fmt.Errorf("pcln.go: unsupported function name layout in generateFuncnametab")
	}

	wrap(size, "compactFunction")
	wrap(write, "compactFunction")

	size, write = fileNames(files)
	if size == nil || write == nil {
		return "", fmt.Errorf("pcln.go: unsupported file name layout in generateFilenameTabs")
	}

	wrap(size, "compactFile")
	wrap(write, "compactFile")

	pos := mapPosition(link)
	if !pos.IsValid() {
		return "", fmt.Errorf("pcln.go: unexpected table generation order in pclntab")
	}

	edits = append(edits, insertion{pos, "saveNames(); "})

	slices.SortFunc(edits, func(a, b insertion) int {
		return int(a.pos - b.pos)
	})

	source := set.File(file.Pos())
	start := 0

	var code strings.Builder

	for _, edit := range edits {
		end := source.Offset(edit.pos)

		code.Write(data[start:end])
		code.WriteString(edit.text)

		start = end
	}

	code.Write(data[start:])

	return code.String(), nil
}

// Compare small operands and statements without depending on source formatting.
func syntax(node ast.Node) string {
	if node == nil {
		return ""
	}

	var out strings.Builder

	err := printer.Fprint(&out, token.NewFileSet(), node)
	if err != nil {
		return ""
	}

	return out.String()
}

func method(file *ast.File, receiver, name string) *ast.BlockStmt {
	var body *ast.BlockStmt

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != name || fn.Recv == nil || len(fn.Recv.List) != 1 {
			continue
		}

		field := fn.Recv.List[0]
		if len(field.Names) != 1 || field.Names[0].Name+" "+syntax(field.Type) != receiver {
			continue
		}

		if body != nil || fn.Body == nil {
			return nil
		}

		body = fn.Body
	}

	return body
}

// Count uses throughout the method, including nested callbacks. Reject a second
// path that reads names, changes the size or emits the table independently.
func uses(body *ast.BlockStmt, counts map[string]int) bool {
	if body == nil {
		return false
	}

	for node := range ast.Preorder(body) {
		id, ok := node.(*ast.Ident)
		if !ok {
			continue
		}

		if _, found := counts[id.Name]; found {
			counts[id.Name]--
		}
	}

	for _, count := range counts {
		if count != 0 {
			return false
		}
	}

	return true
}

func functionNames(body *ast.BlockStmt) (*ast.CallExpr, *ast.CallExpr) {
	if !uses(body, map[string]int{
		"walkFuncs": 1, "SymName": 2, "size": 4, "nameOffsets": 4,
		"writeFuncNameTab": 2, "AddCStringAt": 1, "funcnametab": 1,
	}) {
		return nil, nil
	}

	if len(body.List) == 0 || syntax(body.List[0]) != "nameOffsets := make(map[loader.Sym]uint32, state.nfunc)" {
		return nil, nil
	}

	walk := walker(body, "var size int64", "walkFuncs", "func(s loader.Sym)")
	if len(walk) != 2 || syntax(walk[0]) != "nameOffsets[s] = uint32(size)" {
		return nil, nil
	}

	writer := tableWriter{
		table:    "funcnametab",
		size:     "size",
		callback: "writeFuncNameTab",
		offsets:  "nameOffsets",
		key:      "s",
		offset:   "off",
		updater:  "symtab",
		store:    "AddCStringAt",
		name:     "ctxt.loader.SymName(s)",
	}

	return writer.calls(body, walk[1])
}

func fileNames(body *ast.BlockStmt) (*ast.CallExpr, *ast.CallExpr) {
	if !uses(body, map[string]int{
		"walkFilenames": 1, "expandFile": 2, "fileSize": 4, "fileOffsets": 6,
		"writeFiletab": 2, "AddStringAt": 1, "filetab": 1,
	}) {
		return nil, nil
	}

	hasOffsets := slices.ContainsFunc(body.List, func(stmt ast.Stmt) bool {
		return syntax(stmt) == "fileOffsets := make(map[string]uint32)"
	})

	if !hasOffsets {
		return nil, nil
	}

	walk := walker(body, "var fileSize int64", "walkFilenames", "func(cu *sym.CompilationUnit, i goobj.CUFileIndex)")
	if len(walk) < 2 || syntax(walk[0]) != "filename := cu.FileTable[i]" {
		return nil, nil
	}

	guard, ok := walk[1].(*ast.IfStmt)
	if !ok || syntax(guard.Init) != "_, ok := fileOffsets[filename]" || syntax(guard.Cond) != "!ok" || guard.Else != nil {
		return nil, nil
	}

	list := guard.Body.List
	if len(list) != 2 || syntax(list[0]) != "fileOffsets[filename] = uint32(fileSize)" {
		return nil, nil
	}

	writer := tableWriter{
		table:    "filetab",
		size:     "fileSize",
		callback: "writeFiletab",
		offsets:  "fileOffsets",
		key:      "filename",
		offset:   "loc",
		updater:  "sb",
		store:    "AddStringAt",
		name:     "expandFile(filename)",
	}

	return writer.calls(body, list[1])
}

func walker(body *ast.BlockStmt, declaration, name, signature string) []ast.Stmt {
	for i, stmt := range body.List {
		expr, ok := stmt.(*ast.ExprStmt)
		if !ok {
			continue
		}

		call, ok := expr.X.(*ast.CallExpr)
		if !ok || syntax(call.Fun) != name || len(call.Args) != 3 || syntax(call.Args[0]) != "ctxt" || syntax(call.Args[1]) != "funcs" {
			continue
		}

		fn, ok := call.Args[2].(*ast.FuncLit)
		if ok && syntax(fn.Type) == signature && i > 0 && syntax(body.List[i-1]) == declaration {
			return fn.Body.List
		}
	}

	return nil
}

// The length must include exactly one terminating zero.
func nameSize(stmt ast.Stmt, size, name string) *ast.CallExpr {
	add, ok := stmt.(*ast.AssignStmt)
	if !ok || add.Tok != token.ADD_ASSIGN || len(add.Lhs) != 1 || syntax(add.Lhs[0]) != size || len(add.Rhs) != 1 {
		return nil
	}

	cast, ok := add.Rhs[0].(*ast.CallExpr)
	if !ok || syntax(cast.Fun) != "int64" || len(cast.Args) != 1 {
		return nil
	}

	sum, ok := cast.Args[0].(*ast.BinaryExpr)
	if !ok || sum.Op != token.ADD || syntax(sum.Y) != "1" {
		return nil
	}

	length, ok := sum.X.(*ast.CallExpr)
	if !ok || syntax(length.Fun) != "len" || len(length.Args) != 1 || syntax(length.Args[0]) != name {
		return nil
	}

	call, _ := length.Args[0].(*ast.CallExpr)

	return call
}

func mapPosition(body *ast.BlockStmt) token.Pos {
	if !uses(body, map[string]int{"generateFuncnametab": 1, "generateFilenameTabs": 1, "generatePctab": 1, "saveNames": 0}) {
		return token.NoPos
	}

	for i, stmt := range body.List {
		if i >= 2 && syntax(stmt) == "state.generatePctab(ctxt, funcs)" && syntax(body.List[i-2]) == "nameOffsets := state.generateFuncnametab(ctxt, funcs)" && syntax(body.List[i-1]) == "cuOffsets := state.generateFilenameTabs(ctxt, compUnits, funcs)" {
			return stmt.Pos()
		}
	}

	return token.NoPos
}
