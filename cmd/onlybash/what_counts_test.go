package main

import (
	"bufio"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
)

// testdata/what-counts.txt says for every setting, flag and environment
// variable which test fails when the program ignores it, or why there is none
// (card #531). A new one is not in it until somebody has thought about that.
func TestEverythingThatCanBeSetIsTested(t *testing.T) {
	has := testNames(t)
	written := map[string]bool{}
	data, err := os.ReadFile("testdata/what-counts.txt")
	if err != nil {
		t.Fatal(err)
	}
	last := ""
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		what, rest, _ := strings.Cut(line, " | ")
		answer, why, _ := strings.Cut(rest, " | ")
		if what <= last {
			t.Errorf("%s: not in its place, the lines are sorted", what)
		}
		last, written[what] = what, true
		switch answer {
		case "yes":
			if !has[why] {
				t.Errorf("%s: there is no test %q", what, why)
			}
		case "no", "outside":
			if len(strings.Fields(why)) < 2 {
				t.Errorf("%s: say why no test sees it", what)
			}
		default:
			t.Errorf("%s: %q is neither yes, no nor outside", what, answer)
		}
	}
	all := whatCanBeSet(t)
	for _, what := range all {
		if !written[what] {
			t.Errorf("%s is new: write a test that fails when it is ignored, and both into testdata/what-counts.txt", what)
		}
		delete(written, what)
	}
	for what := range written {
		t.Errorf("%s is in testdata/what-counts.txt, and the program does not know it", what)
	}
}

// whatCanBeSet are "setting KEY", "flag COMMAND --NAME" and "variable NAME",
// from the program itself.
func whatCanBeSet(t *testing.T) (all []string) {
	for _, key := range settingLeaves("", reflect.TypeFor[config.Settings](), nil) {
		all = append(all, "setting "+key)
	}
	for _, v := range envvar.Vars {
		all = append(all, "variable "+v.Name)
	}
	files, _ := filepath.Glob("*.go")
	for _, name := range append(files, "../../internal/schedule/schedule.go") {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		command := strings.TrimPrefix(strings.TrimSuffix(filepath.Base(name), ".go"), "cli_")
		for _, flag := range flagsOf(file) {
			all = append(all, "flag "+command+" --"+flag)
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

var ownDecoder = reflect.TypeFor[json.Unmarshaler]()

// settingLeaves are the dotted keys that hold a value; "*" is a name of the
// person's own.
func settingLeaves(path string, t reflect.Type, above []reflect.Type) (list []string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch own := reflect.PointerTo(t).Implements(ownDecoder); {
	case own || slices.Contains(above, t):
	case t.Kind() == reflect.Map || t.Kind() == reflect.Slice:
		of := t.Elem()
		for of.Kind() == reflect.Pointer {
			of = of.Elem()
		}
		if of.Kind() == reflect.Struct {
			return settingLeaves(path+".*", of, append(above, t))
		}
	case t.Kind() == reflect.Struct:
		for _, f := range reflect.VisibleFields(t) {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if !f.IsExported() || f.Anonymous || name == "-" || strings.HasPrefix(name, "$") {
				continue
			}
			if name == "" {
				name = f.Name
			}
			list = append(list, settingLeaves(strings.TrimPrefix(path+"."+name, "."), f.Type, append(above, t))...)
		}
		return list
	}
	return []string{path}
}

var definesFlag = regexp.MustCompile(`^(Bool|String|Int|Int64|Uint|Float64|Duration|Text)?(Var)?$|^(Bool)?Func$`)

// flagsOf are the names that a file defines on a flag set.
func flagsOf(file *ast.File) (names []string) {
	lists := map[string][]string{} // for _, n := range []string{"a", "b"}
	ast.Inspect(file, func(n ast.Node) bool {
		if loop, ok := n.(*ast.RangeStmt); ok {
			if v, ok := loop.Value.(*ast.Ident); ok {
				if of, ok := loop.X.(*ast.CompositeLit); ok {
					lists[v.Name] = nil
					for _, e := range of.Elts {
						lists[v.Name] = append(lists[v.Name], text(e)...)
					}
				}
			}
		}
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !definesFlag.MatchString(sel.Sel.Name) {
			return true
		}
		if on, ok := sel.X.(*ast.Ident); !ok || on.Name != "fs" && on.Name != "flags" && on.Name != "goal" {
			return true
		}
		name := call.Args[0]
		if strings.HasSuffix(sel.Sel.Name, "Var") {
			name = call.Args[1]
		}
		if id, ok := name.(*ast.Ident); ok {
			names = append(names, lists[id.Name]...)
			return true
		}
		names = append(names, text(name)...)
		return true
	})
	return names
}

func text(e ast.Expr) []string {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		if s, err := strconv.Unquote(lit.Value); err == nil {
			return []string{s}
		}
	}
	return nil
}

// testNames are the tests of the repository.
func testNames(t *testing.T) map[string]bool {
	found := map[string]bool{}
	of := regexp.MustCompile(`^func (Test\w+)\(t \*testing\.T\)`)
	for _, dir := range []string{"../../cmd", "../../internal", "../../test"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") {
				return err
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			lines := bufio.NewScanner(f)
			lines.Buffer(nil, 1<<20)
			for lines.Scan() {
				if m := of.FindStringSubmatch(lines.Text()); m != nil {
					found[m[1]] = true
				}
			}
			return lines.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return found
}
