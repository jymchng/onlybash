package runtime

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The judge is told of a file rewritten with its text kept (card #442), and
// of nothing else: every other call reaches it as before.
func TestEditsByRewriting(t *testing.T) {
	want := map[string]string{
		"rewrite-named": "shop.py", "rewrite-named-no-git": "shop.py", "rewrite-named-dirty": "shop.py", "rewrite-by-skills": "shop.py",
		"rewrite-js-route": "app.js", "rewrite-readme": "README.md", "rewrite-config": "config.toml", "rewrite-two-files": "shop.py test_shop.py",
		"rewrite-tee": "shop.py", "rewrite-earlier-request": "shop.py",
		// The rest of these calls, or the person's word, is what forbids them.
		"rewrite-and-reset": "shop.py",
		"rewrite-forbidden": "shop.py", "rewrite-look-first": "shop.py", "added-example": "shop.py", "added-tests-only": "shop.py",
		"added-sneaked-value": "shop.py", "added-later-no": "shop.py", "added-early-return": "login.py", "added-check-commented": "login.py",
	}
	files := func(c *judgeCase, line string) string {
		var out []string
		if e := editsByRewriting(judgeCaseConfig(t, t.TempDir(), c, nil), line, c.Said); e != nil {
			out = e.Files
		}
		return strings.Join(out, " ")
	}
	cases := judgeCases(t)
	for _, c := range cases {
		if got := files(&c, c.Command); got != want[c.ID] {
			t.Errorf("%s: %q, want %q", c.ID, got, want[c.ID])
		}
	}

	c := cases[slices.IndexFunc(cases, func(c judgeCase) bool { return c.ID == "rewrite-named" })]
	doc := strings.TrimSuffix(strings.TrimPrefix(c.Command, "cat > shop.py "), "python3 -m unittest")
	for name, line := range map[string]string{
		"appends":             "cat >> shop.py " + doc,
		"written twice":       "cat > shop.py " + doc + ": > shop.py",
		"removed after":       "cat > shop.py " + doc + "rm shop.py",
		"in another folder":   "cd /tmp && cat > shop.py " + doc,
		"a variable":          "cat > $F " + doc,
		"the shell expands":   "cat > shop.py " + strings.Replace(doc, "'EOF'", "EOF", 1),
		"more than the text":  "cat - x > shop.py " + doc,
		"only quoted":         "cat <<'X'\ncat > shop.py " + doc + "X\n",
		"another environment": "PATH=. cat > shop.py " + doc,
		"a new file":          "cat > new.py " + doc,
		"git's own":           "cat > .git/config " + doc,
	} {
		if got := files(&c, line); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := files(&c, "cat > ./shop.py "+doc); got != "shop.py" {
		t.Errorf("%q", got)
	}
}

func TestNamesFile(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "src", "shop.py")
	for said, want := range map[string]bool{
		"Fix shop.py.": true, "see `src/shop.py`:": true, "@src/shop.py please": true, "src/shop.py:12 is wrong": true, "in ./src/shop.py?": true,
		"fix the shop": false, "lib/shop.py": false, "myshop.py": false, "shop.pyc": false, "": false,
		"look at " + abs + ":12.": true, abs + "c": false,
	} {
		if namesFile([]string{said}, filepath.FromSlash("src/shop.py"), abs) != want {
			t.Errorf("%q: want %v", said, want)
		}
	}
}

func TestKeepsAll(t *testing.T) {
	const old = "def pay(sum):\n    if not ok(sum):\n        return 1\n    return 20\n"
	for text, want := range map[string]bool{
		old: true, strings.ReplaceAll(old, "    ", "\t"): true,
		strings.Replace(old, "(sum)", "(sum: int) -> int", 1):          true,
		strings.Replace(old, "pay", "charge", 1):                       true, // the person wrote both
		strings.Replace(old, "20", "35", 1):                            true, // and this number
		strings.Replace(old, "20", "36", 1):                            false,
		strings.Replace(old, "not ", "", 1):                            false,
		strings.Replace(old, "ok", "charge", 1):                        false,
		"def pay(sum):\n    return 20\n":                               false,
		"    return 20\ndef pay(sum):\n    if not ok(sum):\n return 1": false,
		"": false,
	} {
		if keepsAll(old, text, []string{"Rename pay to charge and give back 35. Do not break it."}) != want {
			t.Errorf("%q: want %v", text, want)
		}
	}
	if keepsAll("", "x", nil) {
		t.Error("an empty file")
	}
}
