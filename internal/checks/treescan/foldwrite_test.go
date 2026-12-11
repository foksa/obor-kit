package treescan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// foldedWriteExceptions are the writes to folded state (docs/state-model.md "Folded vs live") that the rule allows
// outside a fold, one reason each: its named exceptions. A write matches an entry by its function's name and a path
// equal to or under one of its fields.
var foldedWriteExceptions = []struct {
	funcs []string
	paths []string
	why   string
}{
	{[]string{"clear"}, []string{"proj.folded.active", "proj.folded.woke"},
		"setLanes' clear: a lanes read ends the watchdog facts of tasks no lane holds (nothing recorded)"},
	{[]string{"syncLanes", "load"}, []string{"proj.folded.lr.written", "proj.folded.lr.synced",
		"proj.folded.lr.err", "proj.folded.lr.live"},
		"the lane rows' write state (written, synced, err, live): the table is a projection, written live"},
	{[]string{"dropLaneRows"}, []string{"proj.folded.lr.rows"},
		"the load drops the rows of lanes the config no longer names"},
	{[]string{"nightly"}, []string{"proj.night.running"},
		"the run's live flag while runNightly runs"},
	{[]string{"nightlySettled"}, []string{"proj.night.unsettled"},
		"the outcome cleared once its needs-you is settled"},
	{[]string{"reviewPass"}, []string{"proj.folded.review.held"},
		"the pass's wait for the open review (not folded)"},
	{[]string{"init"}, []string{"mtask"},
		"the states table's verdict rules write the task; (*mtask).verdict, a fold, calls them"},
}

// TestOnlyAFoldWritesFoldedState holds docs/state-model.md "Folded vs live": only a `fold*` function, a helper only
// folds call, or one of foldedWriteExceptions writes p.folded, a merge task's fields or the lane rows; live code
// reads them. The package is type-checked with go/types, so a write is an assignment, ++/--, delete or clear. A
// write to a *mtask wherever it appears (a method's receiver, a parameter) is a merge task's field; the same holds
// for a *nightlyState, a *laneRows and a *store.LaneRow. A value of one of them is a copy unless it is a field of
// proj.
func TestOnlyAFoldWritesFoldedState(t *testing.T) {
	fset, files, info := appTypeCheck(t)
	if len(files) < 50 {
		t.Fatalf("scanned %d files: not internal/app", len(files))
	}
	violations, writes, used := foldedWriteViolations(fset, files, info)
	if writes < 100 {
		t.Fatalf("found %d writes to folded state: the scan is not reading the package", writes)
	}
	for i, ex := range foldedWriteExceptions {
		if !used[i] {
			t.Errorf("the exception for %s (%s) matches no write: drop it or name the write it allows",
				strings.Join(ex.funcs, ", "), ex.why)
		}
	}
	for _, v := range violations {
		t.Error(v)
	}
}

// TestOnlyAFoldWritesFoldedStateCatchesAPlant: the rule above fails a write outside a fold. The planted file writes
// folded state from a live function, through a pointer taken from a field, through a *mtask parameter and from a
// (*mtask) method live code calls, and from a `fold*` one: only the live writes are violations.
func TestOnlyAFoldWritesFoldedStateCatchesAPlant(t *testing.T) {
	const plant = `package app

func plantedFoldWrites(p *proj, m *mtask) {
	p.folded.pause = nil
	n := &p.night
	n.running = true
	m.needs = block{}
}

func (m *mtask) plantedMethod() {
	m.state = "x"
}

func plantedCallsMethod(m *mtask) {
	m.plantedMethod()
}

func foldPlanted(p *proj) {
	p.folded.pause = nil
}
`
	fset, files, imp := appSource(t)
	info := appTypeCheckFiles(t, fset, files, imp)
	if got, _, _ := foldedWriteViolations(fset, files, info); len(got) != 0 {
		t.Fatalf("precondition: internal/app has violations without the plant: %s", strings.Join(got, "\n"))
	}
	file, err := parser.ParseFile(fset, "planted_fold_writes.go", plant, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	planted := append(slices.Clone(files), file)
	got, _, _ := foldedWriteViolations(fset, planted, appTypeCheckFiles(t, fset, planted, imp))
	if len(got) != 4 {
		t.Fatalf("the plant writes folded state four times outside a fold, the rule names %d: %s", len(got), strings.Join(got, "\n"))
	}
	for _, want := range []string{
		"planted_fold_writes.go:4:2: plantedFoldWrites writes proj.folded.pause outside a fold",
		"planted_fold_writes.go:6:2: plantedFoldWrites writes nightlyState.running outside a fold",
		"planted_fold_writes.go:7:2: plantedFoldWrites writes mtask.needs outside a fold",
		"planted_fold_writes.go:11:2: plantedMethod writes mtask.state outside a fold",
	} {
		if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, want) }) {
			t.Errorf("no violation reads %q:\n%s", want, strings.Join(got, "\n"))
		}
	}
}

// foldedWriteViolations scans files (already type-checked into info) for writes to folded state outside a fold or
// an exception, and returns them as messages, the number of writes it saw, and which exceptions matched a write.
func foldedWriteViolations(fset *token.FileSet, files []*ast.File, info *types.Info) (msgs []string, writes int, used []bool) {
	// The locals that name folded state: a pointer, map or slice taken from a tracked field (mt :=
	// p.folded.loop[t], n := &p.night, rows := p.folded.lr.rows). A value of a struct type is a copy and writes
	// nothing there.
	vars := map[*types.Var]string{}
	path := foldedPathOf(info, vars)
	tracked := func(p string) bool {
		for _, root := range []string{"proj.folded", "proj.night", "folded", "mtask", "laneRows", "laneRow", "nightlyState"} {
			if p == root || strings.HasPrefix(p, root+".") {
				return true
			}
		}
		return false
	}
	for changed := true; changed; {
		changed = false
		for _, f := range files {
			ast.Inspect(f, func(n ast.Node) bool {
				var lhs, rhs []ast.Expr
				switch x := n.(type) {
				case *ast.AssignStmt:
					lhs, rhs = x.Lhs, x.Rhs
				case *ast.ValueSpec:
					if len(x.Names) != len(x.Values) {
						return true
					}
					for _, name := range x.Names {
						lhs = append(lhs, name)
					}
					rhs = x.Values
				case *ast.RangeStmt:
					p, _ := path(x.X)
					if !tracked(p) {
						return true
					}
					for _, e := range []ast.Expr{x.Key, x.Value} {
						id, ok := e.(*ast.Ident)
						if !ok {
							continue
						}
						if v, _ := info.Defs[id].(*types.Var); v != nil && referenceLike(v.Type()) && vars[v] == "" {
							vars[v] = p + "[*]"
							changed = true
						}
					}
					return true
				}
				for i, l := range lhs {
					if i >= len(rhs) {
						break
					}
					id, ok := l.(*ast.Ident)
					if !ok {
						continue
					}
					v, ok := info.Defs[id].(*types.Var)
					if !ok {
						v, _ = info.Uses[id].(*types.Var)
					}
					if v == nil || !referenceLike(v.Type()) {
						continue
					}
					if p, _ := path(rhs[i]); tracked(p) && vars[v] == "" {
						vars[v] = p
						changed = true
					}
				}
				return true
			})
		}
	}
	folded := foldedByRule(files, info)
	used = make([]bool, len(foldedWriteExceptions))
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			// A write in a function literal is the literal's enclosing function's: a fold's closure is the fold's.
			obj, _ := info.Defs[fd.Name].(*types.Func)
			note := func(e ast.Expr) {
				p, _ := path(e)
				if !tracked(p) {
					return
				}
				writes++
				if obj != nil && folded[obj] {
					return
				}
				for i, ex := range foldedWriteExceptions {
					if !slices.Contains(ex.funcs, fd.Name.Name) {
						continue
					}
					for _, allowed := range ex.paths {
						if p == allowed || strings.HasPrefix(p, allowed+".") {
							used[i] = true
							return
						}
					}
				}
				msgs = append(msgs, fmt.Sprintf("%s: %s writes %s outside a fold: only a fold writes folded state "+
					"(docs/state-model.md \"Folded vs live\")", fset.Position(e.Pos()), fd.Name.Name, p))
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.AssignStmt:
					for _, l := range x.Lhs {
						if writesField(l) {
							note(l)
						}
					}
				case *ast.IncDecStmt:
					if writesField(x.X) {
						note(x.X)
					}
				case *ast.CallExpr:
					id, ok := x.Fun.(*ast.Ident)
					if !ok || len(x.Args) == 0 {
						return true
					}
					if b, ok := info.Uses[id].(*types.Builtin); ok && (b.Name() == "delete" || b.Name() == "clear") {
						note(x.Args[0])
					}
				}
				return true
			})
		}
	}
	sort.Strings(msgs)
	return msgs, writes, used
}

// foldedByRule: the functions whose writes to folded state the rule allows: a `fold*` function, or a helper no live
// code reaches (a call path from a non-fold entry that does not pass through a fold). init is no live entry: it
// registers the states table, whose verdict closures only folds call. An in-package call through a function value or
// an interface method is not resolved, so it is no caller.
func foldedByRule(files []*ast.File, info *types.Info) map[*types.Func]bool {
	var funcs []*types.Func
	calls := map[*types.Func][]*types.Func{}
	callers := map[*types.Func]int{}
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil || fd.Name.Name == "init" {
				// init is no live entry: it registers the states table, whose verdict closures fold calls.
				continue
			}
			fn, ok := info.Defs[fd.Name].(*types.Func)
			if !ok {
				continue
			}
			funcs = append(funcs, fn)
			seen := map[*types.Func]bool{}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				var callee *types.Func
				switch fun := call.Fun.(type) {
				case *ast.Ident:
					callee, _ = info.Uses[fun].(*types.Func)
				case *ast.SelectorExpr:
					if sel := info.Selections[fun]; sel != nil && sel.Kind() == types.MethodVal {
						callee, _ = sel.Obj().(*types.Func)
					} else {
						callee, _ = info.Uses[fun.Sel].(*types.Func)
					}
				}
				if callee == nil || callee.Pkg() != fn.Pkg() || seen[callee] {
					return true
				}
				seen[callee] = true
				calls[fn] = append(calls[fn], callee)
				callers[callee]++
				return true
			})
		}
	}
	isFold := func(fn *types.Func) bool { return strings.HasPrefix(fn.Name(), "fold") }
	// Live are the non-fold functions external code can reach (no in-package caller) and every non-fold function
	// they call; a fold is where a live path's folded writes belong, so the walk stops there.
	live := map[*types.Func]bool{}
	var queue []*types.Func
	for _, fn := range funcs {
		if !isFold(fn) && callers[fn] == 0 {
			live[fn] = true
			queue = append(queue, fn)
		}
	}
	for len(queue) > 0 {
		fn := queue[0]
		queue = queue[1:]
		for _, callee := range calls[fn] {
			if isFold(callee) || live[callee] {
				continue
			}
			live[callee] = true
			queue = append(queue, callee)
		}
	}
	allowed := map[*types.Func]bool{}
	for _, fn := range funcs {
		if !live[fn] {
			allowed[fn] = true
		}
	}
	return allowed
}

// foldedPathOf resolves an expression to the folded state it writes: a field path from a project
// ("proj.folded.loop[*].state") or from the type a pointer names ("mtask.needs", "nightlyState.running"), and its
// type. It reads the locals vars holds for the alias case (q := p.folded.review; q.held).
func foldedPathOf(info *types.Info, vars map[*types.Var]string) func(ast.Expr) (string, types.Type) {
	var path func(ast.Expr) (string, types.Type)
	path = func(e ast.Expr) (string, types.Type) {
		switch x := e.(type) {
		case *ast.ParenExpr:
			return path(x.X)
		case *ast.StarExpr:
			p, t := path(x.X)
			if p == "" || t == nil {
				return "", nil
			}
			if ptr, ok := t.Underlying().(*types.Pointer); ok {
				t = ptr.Elem()
			}
			return p, t
		case *ast.UnaryExpr:
			if x.Op != token.AND {
				return "", nil
			}
			p, t := path(x.X)
			if p == "" || t == nil {
				return "", nil
			}
			return p, types.NewPointer(t)
		case *ast.IndexExpr:
			p, _ := path(x.X)
			if p == "" {
				return "", nil
			}
			return p + "[*]", info.Types[x].Type
		case *ast.SelectorExpr:
			sel := info.Selections[x]
			if sel == nil || sel.Kind() != types.FieldVal {
				return "", nil
			}
			if root, ok := foldedTypeRoot(info.Types[x.X].Type); ok {
				return root + "." + x.Sel.Name, sel.Type()
			}
			p, _ := path(x.X)
			if p == "" {
				return "", nil
			}
			return p + "." + x.Sel.Name, sel.Type()
		case *ast.Ident:
			obj := info.Uses[x]
			if obj == nil {
				obj = info.Defs[x]
			}
			if v, ok := obj.(*types.Var); ok {
				if p, ok := vars[v]; ok {
					return p, v.Type()
				}
				if isProjType(v.Type()) {
					return "proj", v.Type()
				}
			}
		}
		return "", nil
	}
	return path
}

// writesField: e names a field, a map or slice element, or a dereference. A bare variable is an assignment to the
// local, not to the state it aliases.
func writesField(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return writesField(x.X)
	case *ast.SelectorExpr, *ast.IndexExpr, *ast.StarExpr:
		return true
	}
	return false
}

// foldedTypeRoot: t is a pointer to a type whose values are folded state, and the name its path starts from: a
// merge task, the lane rows and the lane row type, the nightly state or the folded struct. A write through such a
// pointer (a method's receiver, a parameter, an element of folded.loop) is a folded write wherever it appears; a
// value of one of them is a copy unless it names a field of proj.
func foldedTypeRoot(t types.Type) (string, bool) {
	ptr, ok := t.Underlying().(*types.Pointer)
	if !ok {
		return "", false
	}
	n, ok := ptr.Elem().(*types.Named)
	if !ok {
		return "", false
	}
	obj := n.Obj()
	if obj.Pkg() == nil {
		return "", false
	}
	switch {
	case obj.Pkg().Path() == "obor/internal/app" &&
		slices.Contains([]string{"folded", "mtask", "laneRows", "nightlyState"}, obj.Name()):
		return obj.Name(), true
	case obj.Pkg().Path() == "obor/internal/store" && obj.Name() == "LaneRow":
		return "laneRow", true
	}
	return "", false
}

// referenceLike: a value of this type aliases other state (a pointer, a map, a slice); a struct value is a copy.
func referenceLike(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Pointer, *types.Map, *types.Slice:
		return true
	}
	return false
}

func isProjType(t types.Type) bool {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	return ok && n.Obj().Name() == "proj" && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "obor/internal/app"
}

// appTypeCheck type-checks internal/app's production files with go/types: the package from its parsed files, its
// imports from the build's export data (`go list -export -deps`).
func appTypeCheck(t *testing.T) (*token.FileSet, []*ast.File, *types.Info) {
	t.Helper()
	fset, files, imp := appSource(t)
	return fset, files, appTypeCheckFiles(t, fset, files, imp)
}

// appSource parses internal/app's production files and returns the importer its check reads its imports with.
func appSource(t *testing.T) (*token.FileSet, []*ast.File, types.Importer) {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		goBin = filepath.Join(runtime.GOROOT(), "bin", "go")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, goBin, "list", "-buildvcs=false", "-export", "-deps", "-json", "./internal/app")
	cmd.Dir = filepath.Join("..", "..", "..")
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			t.Fatalf("go list: %v\n%s", err, ee.Stderr)
		}
		t.Fatalf("go list: %v", err)
	}
	exports := map[string]string{}
	var dir string
	var names []string
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p struct {
			ImportPath string
			Export     string
			Dir        string
			GoFiles    []string
			Error      *struct{ Err string }
		}
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("decode go list: %v", err)
		}
		if p.Error != nil {
			t.Fatalf("go list %s: %s", p.ImportPath, p.Error.Err)
		}
		if p.Export != "" {
			exports[p.ImportPath] = p.Export
		}
		if p.ImportPath == "obor/internal/app" {
			dir, names = p.Dir, p.GoFiles
		}
	}
	if dir == "" {
		t.Fatal("go list did not report obor/internal/app")
	}
	fset := token.NewFileSet()
	files := make([]*ast.File, 0, len(names))
	for _, n := range names {
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		f, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %q", path)
		}
		return os.Open(f)
	})
	return fset, files, imp
}

// appTypeCheckFiles type-checks files as obor/internal/app with imp and returns their objects.
func appTypeCheckFiles(t *testing.T, fset *token.FileSet, files []*ast.File, imp types.Importer) *types.Info {
	t.Helper()
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
		Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	if _, err := (&types.Config{Importer: imp}).Check("obor/internal/app", fset, files, info); err != nil {
		t.Fatalf("type-check internal/app: %v", err)
	}
	return info
}
