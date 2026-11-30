package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/config"
)

// loadCfg is the config of the project at root as its files read now: the config a test's pass or call runs on.
func loadCfg(t testing.TB, root string) *config.Config {
	t.Helper()
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatalf("config of %s: %v", root, err)
	}
	return cfg
}

// cfgAt is loadCfg for a helper with no *testing.T: nil when the config does not load, as a status read has it.
func cfgAt(root string) *config.Config {
	cfg, _ := config.Load(root)
	return cfg
}

// withCfg is a copy of l on the config of the project at root as its files read now: the Loop a test's adapters build,
// as serve builds its own, a fresh one per call. It never writes l: a factory that keeps its Loop and returns
// withCfg(root, kept) is called from the merge loop and a drop at once, and each pass gets its own.
func withCfg(root string, l *Loop) *Loop {
	c := *l
	c.Cfg = cfgAt(root)
	return &c
}

// withAppCfg is l on the config of the project a serves, for a pass a test runs on a itself.
func withAppCfg(a *App, l *Loop) *Loop {
	a.mu.Lock()
	root := a.opt.Root
	if a.p != nil {
		root = a.p.root
	}
	a.mu.Unlock()
	return withCfg(root, l)
}

// The core reads the project's config where a pass or a call starts and nowhere else: config.Load is called by the
// entries' one reader (proj.cfgNow) and by the project's load; the entries below are the only ones that read it, each
// once, and everything else takes the config it is handed (Loop.Cfg for a pass or a verb that takes a Loop).
func TestConfigReadAtEntries(t *testing.T) {
	t.Parallel()
	loaders := map[string]bool{"Load": true, "LoadWith": true, "LoadReader": true, "LoadForValidate": true, "LoadHook": true}
	loadSites := map[string]bool{ // the functions that call the config package's loaders
		"proj.cfgNow":   true, // the one read of a call that takes no Loop
		"App.load":      true, // the project's load at serve's start
		"App.configSet": true, // the candidate document of a config change, not a read of the files
	}
	entries := map[string]bool{ // the functions that read the config for their call, through proj.cfgNow
		"App.servedCfg": true, "App.taskDone": true, "App.sendCall": true, "App.watchCall": true, "App.pauseCall": true,
		"App.idleCall": true, "App.reviewCall": true, "App.backup": true, "App.specSet": true, "App.resumeLine": true,
		"App.reconcile": true, "App.ownerTypedCall": true, "App.hookInbox": true,
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := fn.Name.Name
			if fn.Recv != nil {
				switch r := fn.Recv.List[0].Type.(type) {
				case *ast.StarExpr:
					name = r.X.(*ast.Ident).Name + "." + name
				case *ast.Ident:
					name = r.Name + "." + name
				}
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch x, isPkg := sel.X.(*ast.Ident); {
				case isPkg && x.Name == "config" && loaders[sel.Sel.Name]:
					reads++
					if !loadSites[name] {
						t.Errorf("%s: %s calls config.%s: the core reads the config at its entries (proj.cfgNow) or takes it from Loop.Cfg",
							file, name, sel.Sel.Name)
					}
				case sel.Sel.Name == "cfgNow" && name != "proj.cfgNow" && !entries[name]:
					t.Errorf("%s: %s reads the config (cfgNow) but is no entry of a call or a pass", file, name)
				}
				return true
			})
		}
	}
	if reads < len(loadSites) {
		t.Errorf("found %d config reads, want at least one in each of %d sites: the scan finds nothing", reads, len(loadSites))
	}
}
