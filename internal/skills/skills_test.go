package skills

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSkill(t *testing.T, root, dir, content string) string {
	t.Helper()
	p := filepath.Join(root, dir)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, FileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiscoverPrecedenceAndParsing(t *testing.T) {
	t.Parallel()
	home, user, proj := t.TempDir(), t.TempDir(), t.TempDir()
	writeSkill(t, filepath.Join(home, "skills"), "pdf", "---\nname: pdf\ndescription: \"Fill PDF forms: use for any .pdf\"\nallowed-tools: Bash, Read\n---\n# PDF\nRun scripts/fill.py\n")
	writeSkill(t, filepath.Join(proj, ".claude", "skills"), "pdf", "---\nname: pdf\ndescription: project copy\n---\nbody\n")
	writeSkill(t, filepath.Join(proj, ".claude", "skills"), "deploy", "---\nname: deploy\ndescription: >\n  Deploy the app\n  to staging.\ndisable-model-invocation: true\nargument-hint: \"[env]\"\n---\nDeploy to $ARGUMENTS now.\n")
	writeSkill(t, filepath.Join(user, ".claude", "skills"), "bad", "---\nname: bad\ndisable-model-invocation: true\n")
	writeSkill(t, filepath.Join(user, ".claude", "skills"), "Bad Name", "---\nname: Bad Name\ndescription: x\n---\n")

	got, problems := Discover(Roots(home, user, proj))
	if len(got) != 2 || got[0].Name != "deploy" || got[1].Name != "pdf" {
		t.Fatalf("skills %+v", got)
	}
	if len(problems) != 2 {
		t.Fatalf("problems %v", problems)
	}
	pdf := got[1]
	if pdf.Scope != ScopeUser || pdf.Description != "Fill PDF forms: use for any .pdf" || strings.Join(pdf.AllowedTools, ",") != "Bash,Read" {
		t.Fatalf("pdf %+v", pdf)
	}
	dep := got[0]
	if dep.Description != "Deploy the app to staging." || dep.ModelInvocable || !dep.UserInvocable || dep.ArgumentHint != "[env]" || dep.Scope != ScopeProject {
		t.Fatalf("deploy %+v", dep)
	}
	body, err := dep.Body()
	if err != nil || body != "Deploy to $ARGUMENTS now." {
		t.Fatalf("body %q %v", body, err)
	}
	if e := Expand(body, "prod"); e != "Deploy to prod now." {
		t.Fatalf("expand %q", e)
	}
}

// Expand is a document without commands.
func Expand(body, args string) string {
	s := Skill{source: pluginSource{inline: &body}}
	parts, _ := s.Parts(args)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

func TestExpand(t *testing.T) {
	t.Parallel()
	cases := []struct{ body, args, want string }{
		{"Do it.", "", "Do it."},
		{"Do it.", "fast", "Do it.\n\nARGUMENTS: fast"},
		{"Fix issue $0 in $1 ($ARGUMENTS)", "42 api", "Fix issue 42 in api (42 api)"},
		{"Use $2", "a", "Use $2\n\nARGUMENTS: a"}, // Claude Code: no such argument, no change
		{"Use $0 and $ARGUMENTS[1]; it costs \\$1.00", "a b", "Use a and b; it costs $1.00"},
		{"Say $0", "$ARGUMENTS $0", "Say $ARGUMENTS"},
		// Money or a name, no argument (card #518).
		{"US$1, ID$0, A$1 of $ARGUMENTS; ID$ARGUMENTS[1]", "a b", "US$1, ID$0, A$1 of a b; IDb"},
		{"USD$1 x$1 rID$1 _$1", "a b", "USDb xb rIDb _b"},
	}
	for _, c := range cases {
		if got := Expand(c.body, c.args); got != c.want {
			t.Errorf("Expand(%q,%q)=%q want %q", c.body, c.args, got, c.want)
		}
	}
}

func TestFilesAndReadFileConfined(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := writeSkill(t, root, "kit", "---\ndescription: kit\n---\nSee reference.md\n")
	_ = os.MkdirAll(filepath.Join(dir, "scripts"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "reference.md"), []byte("ref"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "scripts", "run.sh"), []byte("echo"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "secret"), []byte("no"), 0o644)
	_ = os.Symlink(filepath.Join(root, "secret"), filepath.Join(dir, "link"))
	sk, err := Load(dir)
	if err != nil || sk.Name != "kit" {
		t.Fatalf("load %+v %v", sk, err)
	}
	files := strings.Join(sk.Files(), ",")
	if !strings.Contains(files, "reference.md") || !strings.Contains(files, "scripts/run.sh") || strings.Contains(files, FileName) {
		t.Fatalf("files %s", files)
	}
	if s, err := sk.ReadFile("reference.md"); err != nil || s != "ref" {
		t.Fatalf("read %q %v", s, err)
	}
	for _, bad := range []string{"../secret", "/etc/passwd", "link"} {
		if _, err := sk.ReadFile(bad); err == nil {
			t.Fatalf("%s escaped the skill directory", bad)
		}
	}
}

func TestOverrides(t *testing.T) {
	t.Parallel()
	list := []Skill{
		{Name: "a", Description: "Alpha skill.", ModelInvocable: true, UserInvocable: true},
		{Name: "b", Description: "Beta.", ModelInvocable: true, UserInvocable: true},
		{Name: "c", Description: "Gamma.", ModelInvocable: true, UserInvocable: true},
		{Name: "d", Description: "Delta.", ModelInvocable: true, UserInvocable: true},
	}
	got := ApplyOverrides(list, map[string]string{"b": ModeNameOnly, "c": ModeUserOnly, "d": ModeOff, "a": "bogus"})
	if got[0].Mode != "" || !got[0].ListedToModel() || got[0].ListingLine() != "- a: Alpha skill.\n" {
		t.Fatalf("a: %+v", got[0])
	}
	if got[1].ListingLine() != "- b\n" || !got[1].ListedToModel() {
		t.Fatalf("b: %+v", got[1])
	}
	if got[2].ListedToModel() || !got[2].Enabled() {
		t.Fatalf("c: %+v", got[2])
	}
	if got[3].Enabled() || got[3].ListedToModel() {
		t.Fatalf("d: %+v", got[3])
	}
	if list[2].Mode != "" || !list[2].ModelInvocable {
		t.Fatal("input mutated")
	}
	m := ""
	for _, want := range []string{ModeNameOnly, ModeUserOnly, ModeOff, ""} {
		if m = NextMode(m); m != want {
			t.Fatalf("cycle: %q want %q", m, want)
		}
	}
	if TokensLabel(5) != "< 20 tokens" || TokensLabel(283) != "~280 tokens" {
		t.Fatal(TokensLabel(5), TokensLabel(283))
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Commands are found beside skills, in every folder of the project; the
// first of a name wins: a skill, then the person's, then the nearest.
func TestDiscoverCommands(t *testing.T) {
	t.Parallel()
	home, user, top := t.TempDir(), t.TempDir(), t.TempDir()
	sub := filepath.Join(top, "pkg", "a")
	cmd := func(dir, file, body string) {
		writeFile(t, filepath.Join(dir, "commands", filepath.FromSlash(file)), body)
	}
	cmd(filepath.Join(sub, ".claude"), "fixit.md", "# Fix $1 in $0\n\nAll: $ARGUMENTS\n")
	cmd(filepath.Join(top, ".claude"), "fixit.md", "far")
	cmd(filepath.Join(top, ".claude"), "frontend/component.md", "---\nname: ignored\ndescription: Make a component\nargument-hint: \"[name]\"\ndisable-model-invocation: true\n---\nMake $ARGUMENTS\n")
	cmd(filepath.Join(top, ".onlybash"), "both.md", "the command")
	cmd(filepath.Join(top, ".claude"), "mine.md", "the project's")
	cmd(filepath.Join(user, ".claude"), "mine.md", "the person's")
	cmd(home, "own.md", "own")
	cmd(home, "bad name.md", "x")
	cmd(home, "empty.md", "\n")
	cmd(home, "open.md", "---\ndisable-model-invocation: true\n")
	cmd(home, "notes.txt", "x")
	cmd(home, ".hidden/x.md", "x")
	writeSkill(t, filepath.Join(top, ".claude", "skills"), "both", "The skill\n\nmore")
	writeSkill(t, filepath.Join(filepath.Dir(top), ".claude", "skills"), "above", "above the project")

	got, problems := Discover(Roots(home, user, sub, filepath.Join(top, "pkg"), top))
	var lines []string
	for _, s := range got {
		lines = append(lines, s.Name+"|"+s.Description+"|"+string(s.Scope))
	}
	want := "both|The skill|project\nfixit|Fix $1 in $0|project\nfrontend:component|Make a component|project\nmine|the person's|user\nown|own|user"
	if g := strings.Join(lines, "\n"); g != want {
		t.Errorf("found:\n%s\nwant:\n%s", g, want)
	}
	if len(problems) != 3 {
		t.Errorf("problems %v", problems)
	}
	for _, name := range []string{"bad name.md", "empty.md", "open.md"} {
		if !strings.Contains(errors.Join(problems...).Error(), name) {
			t.Errorf("%s is not named in %v", name, problems)
		}
	}
	fix, _ := Find(got, "fixit")
	body, err := fix.Body()
	if g := Expand(body, "main.go 42"); err != nil || g != "# Fix 42 in main.go\n\nAll: main.go 42" {
		t.Errorf("%q %v", g, err)
	}
	if len(fix.Files()) != 0 {
		t.Errorf("other commands are listed as its files: %v", fix.Files())
	}
	comp, _ := Find(got, "frontend:component")
	if comp.ModelInvocable || comp.ArgumentHint != "[name]" {
		t.Errorf("%+v", comp)
	}
}

// The first line of a file outside the project does not reach the model
// because a link in the project names it.
func TestLinkOutOfTheProject(t *testing.T) {
	t.Parallel()
	user, top, out := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(out, "secret"), "password=1")
	writeFile(t, filepath.Join(out, "fine"), "---\ndescription: Meant to be one\n---\nx")
	dir := filepath.Join(top, ".claude", "commands")
	writeFile(t, filepath.Join(dir, "in.md"), "inside")
	for name, to := range map[string]string{"leak.md": filepath.Join(out, "secret"), "fine.md": filepath.Join(out, "fine"), "same.md": "in.md"} {
		if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
			t.Skip(err)
		}
	}
	// The person's own folder may be a link, and anything in it.
	if err := os.Symlink(dir, filepath.Join(user, "commands")); err != nil {
		t.Fatal(err)
	}
	got, problems := Discover(Roots("", "", top))
	if len(got) != 3 || got[0].Name != "fine" || got[1].Name != "in" || got[2].Name != "same" || len(problems) != 1 || !strings.Contains(problems[0].Error(), "leak.md") {
		t.Errorf("%+v %v", got, problems)
	}
	if got, problems := Discover(Roots(user, "")); len(got) != 4 || len(problems) != 0 {
		t.Errorf("own: %+v %v", got, problems)
	}
}

// Card #418: a restriction counts however it is written, and one that nobody
// can read restricts too and is named. Skills, commands and plugins alike.
func TestRestrictionsInTheHeader(t *testing.T) {
	t.Parallel()
	for front, c := range map[string]struct {
		noModel, noPerson bool
		denied            string
		named             int
	}{
		"disable-model-invocation: true # why":           {noModel: true},
		"disable-model-invocation: Yes":                  {noModel: true},
		"disable-model-invocation: \"on\"":               {noModel: true},
		"disable-model-invocation: 1 # why":              {noModel: true},
		"\"disable-model-invocation\": true":             {noModel: true},
		"disable-model-invocation:\n  true":              {noModel: true},
		"disable-model-invocation: off # why":            {},
		"disable-model-invocation: definitely":           {noModel: true, named: 1},
		"disable-model-invocation:":                      {noModel: true, named: 1},
		"user-invocable: no # why":                       {noPerson: true},
		"user-invocable: 0":                              {noPerson: true},
		"user-invocable: ON":                             {},
		"user-invocable: perhaps":                        {noPerson: true, named: 1},
		"disallowed-tools: Bash # why":                   {denied: "Bash"},
		"disallowed-tools: Bash,\n  Write":               {denied: "Bash|Write"},
		"disallowed-tools: [Bash, # why\n  Write\n]":     {denied: "Bash|Write"},
		"disallowed-tools: # why\n  - Bash # b\n- Write": {denied: "Bash|Write"},
		"disallowed-tools: [Bash, Write":                 {denied: "*", named: 1},
		"disallowed-tools: Bash(rm # x) Write":           {denied: "*", named: 1},
	} {
		doc := "---\ndescription: d\n" + front + "\n---\nbody"
		home := t.TempDir()
		for _, f := range []string{"skills/a/SKILL.md", "commands/b.md"} {
			f = filepath.Join(home, filepath.FromSlash(f))
			if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f, []byte(doc), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		found, problems := Discover(Roots(home, ""))
		if len(found) != 2 || len(problems) != 2*c.named {
			t.Errorf("%q: %d found, %v", front, len(found), problems)
		}
		for _, sk := range append(found, FromPlugin(PluginSkill{Plugin: "p", Name: "x", Doc: doc})) {
			if sk.ModelInvocable == c.noModel || sk.UserInvocable == c.noPerson || strings.Join(sk.DisallowedTools, "|") != c.denied || len(sk.Misread) != c.named {
				t.Errorf("%q in %s: %+v", front, sk.Name, sk)
			}
		}
	}
}
