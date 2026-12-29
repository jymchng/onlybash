// Command texts lists the interface's texts that the translations lack, and
// those that nothing uses any more:
//
//	go run ./internal/i18n/texts        # list
//	go run ./internal/i18n/texts -fix   # and put them right in the files
//
// With -fix a missing text gets an empty translation, which shows in English
// until somebody fills it in.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
)

func main() {
	fix := flag.Bool("fix", false, "write the files")
	flag.Parse()
	if err := run(".", *fix, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// entry is a text in the code.
type entry struct {
	one   string // the English singular of a text that counts
	where string
}

func run(root string, fix bool, out io.Writer) error {
	used, err := inCode(root)
	if err != nil {
		return err
	}
	for _, l := range i18n.Languages {
		if l.Code == "en" {
			continue
		}
		path := filepath.Join(root, "internal", "i18n", l.Code+".json")
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var have map[string]i18n.Text
		if err := json.Unmarshal(b, &have); err != nil {
			return errs.Errorf("%s: %w", path, err)
		}
		open := 0
		for _, key := range slices.Sorted(maps.Keys(used)) {
			t, ok := have[key]
			if ok && (t.Forms != nil) == (used[key].one != "") {
				if !translated(t, l) {
					open++
					fmt.Fprintf(out, "%s: not translated: %q (%s)\n", l.Code, key, used[key].where)
				}
				continue
			}
			open++
			fmt.Fprintf(out, "%s: new: %q (%s)\n", l.Code, key, used[key].where)
			t = i18n.Text{}
			if used[key].one != "" {
				t.Forms = map[string]string{}
				for _, f := range l.Forms {
					t.Forms[f] = ""
				}
			}
			have[key] = t
		}
		for _, key := range slices.Sorted(maps.Keys(have)) {
			if _, ok := used[key]; !ok {
				was, _ := json.Marshal(have[key])
				fmt.Fprintf(out, "%s: not used any more: %q, was %s\n", l.Code, key, was)
				delete(have, key)
			}
		}
		fmt.Fprintf(out, "%s: %d of %d texts translated\n", l.Code, len(used)-open, len(used))
		if fix {
			if err := os.WriteFile(path, encode(have), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

func translated(t i18n.Text, l i18n.Language) bool {
	if t.Forms == nil {
		return t.One != ""
	}
	return !slices.ContainsFunc(l.Forms, func(f string) bool { return t.Forms[f] == "" })
}

// encode writes a file: sorted, so that changes to different texts merge.
func encode(texts map[string]i18n.Text) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	_ = e.Encode(texts) // strings only
	return b.Bytes()
}

// inCode finds the texts in the literals that i18n's functions are called with.
func inCode(root string) (map[string]entry, error) {
	used := map[string]entry{}
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil || !bytes.Contains(src, []byte(`onlybash/internal/i18n"`)) {
				return err
			}
			return inFile(path, src, used)
		})
		if err != nil {
			return nil, err
		}
	}
	return used, nil
}

func inFile(path string, src []byte, used map[string]entry) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	var bad error
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, _ := sel.X.(*ast.Ident); pkg == nil || pkg.Name != "i18n" {
			return true
		}
		at, e := 0, entry{where: fset.Position(call.Pos()).String()}
		switch sel.Sel.Name {
		case "T", "F", "Mark":
		case "N":
			at = 2
			if e.one, ok = literal(call.Args[1]); !ok {
				bad = errs.Errorf("%s: N needs literals", e.where)
			}
		default:
			return true
		}
		key, ok := literal(call.Args[at])
		if !ok || key == "" {
			bad = errs.Errorf("%s: %s needs a literal; for a text from elsewhere use Mark there and Look here", e.where, sel.Sel.Name)
			return true
		}
		if was, ok := used[key]; ok && was.one != e.one {
			bad = errs.Errorf("%s: %q is used with another singular, or without one, at %s", e.where, key, was.where)
		} else if !ok {
			used[key] = e
		}
		return true
	})
	return bad
}

// literal is the value of a string literal or of several with "+" between.
func literal(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(e.Value)
		return s, err == nil && e.Kind == token.STRING
	case *ast.BinaryExpr:
		a, ok := literal(e.X)
		b, ok2 := literal(e.Y)
		return a + b, ok && ok2 && e.Op == token.ADD
	case *ast.ParenExpr:
		return literal(e.X)
	}
	return "", false
}
