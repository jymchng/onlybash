package lazyregexp

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestPatterns compiles every New pattern in the repository, since a bad one
// would otherwise panic only when first used, and refuses a package-level
// regexp.MustCompile, which every process would pay for at start.
func TestPatterns(t *testing.T) {
	t.Parallel()
	found := 0
	for _, root := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, d := range f.Decls {
				gen, ok := d.(*ast.GenDecl)
				if !ok {
					continue
				}
				ast.Inspect(gen, func(n ast.Node) bool {
					if _, ok := n.(*ast.FuncLit); ok {
						return false // runs when called
					}
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					pkg, _ := sel.X.(*ast.Ident)
					switch {
					case pkg == nil:
					case pkg.Name == "regexp" && sel.Sel.Name == "MustCompile":
						t.Errorf("%s: regexp.MustCompile runs at every start; use lazyregexp.New", fset.Position(call.Pos()))
					case pkg.Name == "lazyregexp" && sel.Sel.Name == "New":
						found++
						lit, ok := call.Args[0].(*ast.BasicLit)
						if !ok {
							t.Errorf("%s: the pattern must be a literal, so that this test can compile it", fset.Position(call.Pos()))
							return true
						}
						p, err := strconv.Unquote(lit.Value)
						if err == nil {
							_, err = regexp.Compile(p)
						}
						if err != nil {
							t.Errorf("%s: %v", fset.Position(call.Pos()), err)
						}
					}
					return true
				})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if found == 0 {
		t.Fatal("no lazyregexp.New found: is the walk right?")
	}
}

// New is inlined into every caller, so what it does is in the program once
// for each pattern: 100 KB when it called sync.OnceValue. A plain literal
// costs no code, the linker finds it in the data.
func TestNewIsOnlyData(t *testing.T) {
	t.Parallel()
	f, err := parser.ParseFile(token.NewFileSet(), "lazyregexp.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "New" {
			continue
		}
		found = true
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n.(type) {
			case *ast.CallExpr, *ast.FuncLit:
				t.Error("New calls or makes a function; return only a literal (PRD-036)")
			}
			return true
		})
	}
	if !found {
		t.Fatal("no function New")
	}
}

func TestBadPatternPanicsOnEveryUse(t *testing.T) {
	t.Parallel()
	r := New("(")
	for range 2 {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("no panic")
				}
			}()
			r.MatchString("x")
		}()
	}
}
