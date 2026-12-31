// Command gobalelint reports GoBale chains that never reach a terminal call such as .Go() or .Do().
// It uses type checking (go/types) via `go list -export` when run on packages, catching both unexecuted
// expression chains and chain variables that are never terminated.
//
//	go run github.com/PHX-Go/GoBale/v2/cmd/gobalelint ./...
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// starters open a GoBale chain (used by AST fallback mode)
var starters = map[string]bool{
	"Reply": true, "Send": true, "Edit": true, "Del": true, "Answer": true, "Pay": true, "Chat": true,
	"On": true, "Topics": true, "Album": true, "PreCheckout": true, "Business": true, "Commands": true,
	"Updates": true, "Run": true, "MiniApp": true, "Profile": true, "Fleet": true, "Safir": true,
}

// terminals execute the chain or return a plain value (used by AST fallback mode)
var terminals = map[string]bool{
	"Go": true, "Do": true, "DoE": true, "Link": true, "Info": true, "URL": true, "Reader": true, "Save": true,
	"Kick": true, "Demote": true, "Get": true, "Clear": true, "Build": true, "Use": true,
	"Group": true, "Middleware": true, "Upload": true, "UploadContext": true, "Start": false,
}

// pendingChainTypes lists unexecuted GoBale builder/chain types checked by go/types
var pendingChainTypes = map[string]bool{
	"SendChain": true, "EditChain": true, "DelChain": true, "AnswerChain": true, "AlbumChain": true,
	"ChatChain": true, "PromoteChain": true,
	"PayChain": true, "InvoiceChain": true, "CheckoutChain": true,
	"TopicsChain": true, "CommandsChain": true, "BusinessChain": true, "UpdatesChain": true,
	"RunChain": true, "PollChain": true, "WebChain": true,
	"FleetChain": true, "FleetPoll": true, "FleetWeb": true,
	"MiniAppChain": true, "ProfileChain": true, "SettingsChain": true,
	"Route": true, "FlagBuilder": true, "LifecycleChain": true,
	"SafirMsg": true, "TextChain": true, "Call": true,
}

// Finding is one reported chain
type Finding struct {
	Pos  token.Position
	Text string
}

func isGobalePkgPath(p string) bool {
	return p == "github.com/PHX-Go/GoBale" || strings.HasPrefix(p, "github.com/PHX-Go/GoBale/v")
}

func isPendingChainType(t types.Type) bool {
	if t == nil {
		return false
	}
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok {
		return false
	}
	obj := named.Obj()
	if obj == nil || obj.Pkg() == nil || !isGobalePkgPath(obj.Pkg().Path()) {
		return false
	}
	return pendingChainTypes[obj.Name()]
}

// isChainVarMutation reports whether e is a method chain rooted on a chain variable
// (for example `call.Param(...)` or `s.Buttons(...)`). Those variables are checked by checkChainVars.
func isChainVarMutation(e ast.Expr, info *types.Info) bool {
	for {
		switch t := e.(type) {
		case *ast.CallExpr:
			sel, ok := t.Fun.(*ast.SelectorExpr)
			if !ok {
				return false
			}
			e = sel.X
		case *ast.ParenExpr:
			e = t.X
		case *ast.Ident:
			if v, ok := info.Uses[t].(*types.Var); ok && isPendingChainType(v.Type()) {
				return true
			}
			return false
		default:
			return false
		}
	}
}

// lintTyped inspects type-checked AST files for unexecuted GoBale expression chains and chain variables
func lintTyped(fset *token.FileSet, files []*ast.File, info *types.Info) []Finding {
	var out []Finding
	for _, f := range files {
		parents := make(map[ast.Node]ast.Node)
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return false
			}
			if len(stack) > 0 {
				parents[n] = stack[len(stack)-1]
			}
			stack = append(stack, n)

			if es, ok := n.(*ast.ExprStmt); ok {
				if t := info.TypeOf(es.X); isPendingChainType(t) && !isChainVarMutation(es.X, info) {
					out = append(out, Finding{
						Pos:  fset.Position(es.Pos()),
						Text: fmt.Sprintf("unexecuted %s: add .Go() (or .Do()/.DoE()) or nothing will run", shortTypeName(t)),
					})
				}
			}
			return true
		})

		// Track chain variables declared inside functions/closures
		ast.Inspect(f, func(n ast.Node) bool {
			var body *ast.BlockStmt
			switch fn := n.(type) {
			case *ast.FuncDecl:
				body = fn.Body
			case *ast.FuncLit:
				body = fn.Body
			}
			if body == nil {
				return true
			}
			out = append(out, checkChainVars(fset, body, parents, info)...)
			return true
		})
	}
	return out
}

func shortTypeName(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}

func checkChainVars(fset *token.FileSet, body *ast.BlockStmt, parents map[ast.Node]ast.Node, info *types.Info) []Finding {
	type declInfo struct {
		v   *types.Var
		pos token.Pos
	}
	var vars []declInfo
	seenVar := map[*types.Var]bool{}
	uses := map[*types.Var][]*ast.Ident{}

	ast.Inspect(body, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if obj, ok := info.Defs[id].(*types.Var); ok && !seenVar[obj] && isPendingChainType(obj.Type()) {
			// Ignore function parameters (helper functions receive a chain to configure/return/execute)
			if _, isField := parents[id].(*ast.Field); !isField {
				seenVar[obj] = true
				vars = append(vars, declInfo{v: obj, pos: id.Pos()})
			}
		}
		if obj, ok := info.Uses[id].(*types.Var); ok && isPendingChainType(obj.Type()) {
			uses[obj] = append(uses[obj], id)
		}
		return true
	})

	var out []Finding
	for _, d := range vars {
		consumed := false
		for _, u := range uses[d.v] {
			if isUseConsumed(u, d.v, parents, info) {
				consumed = true
				break
			}
		}
		if !consumed {
			out = append(out, Finding{
				Pos:  fset.Position(d.pos),
				Text: fmt.Sprintf("variable %s (%s) is never executed with .Go() (or .Do()/.DoE())", d.v.Name(), shortTypeName(d.v.Type())),
			})
		}
	}
	return out
}

func isUseConsumed(id *ast.Ident, self *types.Var, parents map[ast.Node]ast.Node, info *types.Info) bool {
	var cur ast.Node = id
	for {
		p := parents[cur]
		if p == nil {
			return false
		}
		switch node := p.(type) {
		case *ast.SelectorExpr:
			if node.X != cur {
				return false
			}
			if call, ok := parents[node].(*ast.CallExpr); ok && call.Fun == node {
				if !isPendingChainType(info.TypeOf(call)) {
					return true
				}
				cur = call
				continue
			}
			return false
		case *ast.CallExpr:
			for _, arg := range node.Args {
				if arg == cur {
					return true // passed to another function
				}
			}
			return false
		case *ast.ReturnStmt, *ast.CompositeLit, *ast.KeyValueExpr, *ast.SendStmt:
			return true
		case *ast.AssignStmt:
			// Assigning back to the same variable (s = s.Text("x")) does not execute it
			if len(node.Lhs) == 1 {
				if lid, ok := node.Lhs[0].(*ast.Ident); ok && info.ObjectOf(lid) == self {
					return false
				}
			}
			return true
		case *ast.ValueSpec:
			return true
		case *ast.ParenExpr:
			cur = node
		default:
			return false
		}
	}
}

type listPkg struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	Imports    []string
	Export     string
	ForTest    string
	Standard   bool
	Match      []string
}

type multiImporter struct {
	gc  types.Importer
	def types.Importer
}

func (m multiImporter) Import(path string) (*types.Package, error) {
	if pkg, err := m.gc.Import(path); err == nil {
		return pkg, nil
	}
	return m.def.Import(path)
}

func lintPackagesTyped(paths []string) ([]Finding, error) {
	args := append([]string{"list", "-export", "-deps", "-json"}, paths...)
	cmd := exec.Command("go", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	outBytes, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}

	exports := map[string]string{}
	var targets []listPkg
	dec := json.NewDecoder(bytes.NewReader(outBytes))
	for dec.More() {
		var p listPkg
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		if p.ForTest == "" && p.Export != "" {
			exports[p.ImportPath] = p.Export
		}
		if len(p.Match) > 0 && p.ForTest == "" && !p.Standard && len(p.GoFiles) > 0 {
			usesGobale := isGobalePkgPath(p.ImportPath)
			if !usesGobale {
				for _, imp := range p.Imports {
					if isGobalePkgPath(imp) {
						usesGobale = true
						break
					}
				}
			}
			if usesGobale {
				targets = append(targets, p)
			}
		}
	}

	fset := token.NewFileSet()
	imp := multiImporter{
		gc: importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
			if exp := exports[path]; exp != "" {
				return os.Open(exp)
			}
			return nil, fmt.Errorf("no export for %s", path)
		}),
		def: importer.Default(),
	}

	var all []Finding
	for _, p := range targets {
		files := make([]*ast.File, 0, len(p.GoFiles))
		for _, gf := range p.GoFiles {
			f, perr := parser.ParseFile(fset, filepath.Join(p.Dir, gf), nil, 0)
			if perr != nil {
				return nil, perr
			}
			files = append(files, f)
		}
		info := &types.Info{
			Types: map[ast.Expr]types.TypeAndValue{},
			Defs:  map[*ast.Ident]types.Object{},
			Uses:  map[*ast.Ident]types.Object{},
		}
		conf := types.Config{Importer: imp}
		if _, cerr := conf.Check(p.ImportPath, fset, files, info); cerr != nil {
			return nil, cerr
		}
		all = append(all, lintTyped(fset, files, info)...)
	}
	return all, nil
}

// lintSource inspects one Go source with AST heuristics (fallback when full type-checking is unavailable)
func lintSource(fset *token.FileSet, f *ast.File) []Finding {
	var out []Finding
	ast.Inspect(f, func(n ast.Node) bool {
		es, ok := n.(*ast.ExprStmt)
		if !ok {
			return true
		}
		methods, ok := chainMethods(es.X)
		if !ok || len(methods) < 2 {
			return true
		}
		last := methods[len(methods)-1]
		if terminals[last] {
			return true
		}
		for _, m := range methods[:len(methods)-1] {
			if starters[m] {
				out = append(out, Finding{
					Pos:  fset.Position(es.Pos()),
					Text: fmt.Sprintf("chain ends with .%s(): add .Go() (or .Do()) or nothing will run", last),
				})
				break
			}
		}
		return true
	})
	return out
}

// chainMethods lists method names of a call chain from first to last
func chainMethods(e ast.Expr) ([]string, bool) {
	var names []string
	for {
		call, ok := e.(*ast.CallExpr)
		if !ok {
			break
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return nil, false
		}
		names = append([]string{sel.Sel.Name}, names...)
		e = sel.X
	}
	return names, len(names) > 0
}

func lintPathsAST(paths []string) ([]Finding, error) {
	var all []Finding
	fset := token.NewFileSet()
	for _, root := range paths {
		root = strings.TrimSuffix(strings.TrimSuffix(root, "..."), "/")
		if root == "" {
			root = "."
		}
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if n := d.Name(); n == "vendor" || n == ".git" || (strings.HasPrefix(n, ".") && n != "." && n != "..") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			f, perr := parser.ParseFile(fset, p, nil, 0)
			if perr != nil {
				return perr
			}
			all = append(all, lintSource(fset, f)...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return all, nil
}

func main() {
	paths := os.Args[1:]
	if len(paths) == 0 {
		paths = []string{"./..."}
	}
	findings, err := lintPackagesTyped(paths)
	if err != nil {
		// Fall back to AST analysis when individual files are passed or go list cannot run
		findings, err = lintPathsAST(paths)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gobalelint:", err)
		os.Exit(2)
	}
	for _, f := range findings {
		fmt.Printf("%s: %s\n", f.Pos, f.Text)
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}
