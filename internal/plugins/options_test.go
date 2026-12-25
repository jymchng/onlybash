package plugins

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestOptionsAreReadStrictly(t *testing.T) {
	t.Parallel()
	var problems []string
	list := readOptions(json.RawMessage(`{
		"zeta":{"type":"string","title":"Z","description":"d","required":true},
		"port":{"type":"number","title":"P","description":"d","min":1,"max":9,"default":4},
		"tags":{"type":"string","title":"T","description":"d","multiple":true,"default":["a","b"]},
		"mode":{"type":"string","title":"M","description":"d","options":["fast","slow"]},
		"bad key":{"type":"string"},
		"kind":{"type":"color"},
		"typo":{"type":"string","secret":true},
		"far":{"type":"number","max":1,"default":2},
		"ZETA":{"type":"string"}
	}`), func(f string, a ...any) { problems = append(problems, f) })
	var keys []string
	for _, o := range list {
		keys = append(keys, o.Key)
	}
	if strings.Join(keys, " ") != "zeta port tags mode" || len(problems) != 5 {
		t.Fatalf("%v, %d problems", keys, len(problems))
	}
	for _, c := range []struct {
		i        int
		in, want string // want "" is an error
	}{
		{0, " x y ", "x y"}, {1, "7", "7"}, {1, "10", ""}, {1, "NaN", ""}, {1, "many", ""},
		{2, "a, b,,c", "a,b,c"}, {3, "fast", "fast"}, {3, "medium", ""},
	} {
		v, err := list[c.i].Parse(c.in)
		if got := valueText(v); got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%s %q: %q %v", list[c.i].Key, c.in, got, err)
		}
	}
	dir := Option{Type: "directory"}
	if v, err := dir.Parse(t.TempDir()); err != nil || v == "" {
		t.Fatal(v, err)
	}
	if _, err := dir.Parse("not/here"); err == nil {
		t.Fatal("a folder that is not there")
	}
}

func TestVersionFits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		v, rng string
		fits   bool
	}{
		{"1.2.3", "", true}, {"", "", true}, {"", "^1", false},
		{"1.2.3", "1.2.3", true}, {"1.2.4", "1.2.3", false}, {"v1.2.3", "=1.2.3", true},
		{"1.9.0", "^1.2", true}, {"2.0.0", "^1.2", false}, {"0.2.9", "^0.2.3", true}, {"0.3.0", "^0.2.3", false}, {"0.0.4", "^0.0.3", false},
		{"2.1.9", "~2.1.0", true}, {"2.2.0", "~2.1.0", false}, {"2.9.0", "~2", true},
		{"1.5.0", ">=1.4 <2", true}, {"2.0.0", ">= 1.4 < 2", false}, {"1.4.0", ">1.4", false}, {"1.5.0", ">1.4", true},
		{"1.2.9", "<=1.2", true}, {"1.3.0", "<=1.2", false}, {"0.1.0", "<=1.2", true},
		{"1.7.0", "1.x", true}, {"2.0.0", "1.x", false}, {"9.9.9", "*", true},
		{"2.0.0", "1 || 2", true}, {"3.0.0", "1 || 2", false},
		{"2.0.0-beta.1", "^2.0.0", false}, {"2.0.0-beta.2", "^2.0.0-beta.1", true}, {"2.0.0-beta.10", ">=2.0.0-beta.9", true}, {"1.5.0-rc.1", "^1.2", false},
	} {
		if fits, ok := versionFits(c.v, c.rng); !ok || fits != c.fits {
			t.Errorf("%q in %q: %v %v", c.v, c.rng, fits, ok)
		}
	}
	for _, bad := range []string{"latest", "^a", "1.2.3.4", "=>1"} {
		if _, ok := versionFits("1.0.0", bad); ok {
			t.Errorf("%q was read", bad)
		}
	}
}

// market writes a marketplace whose plugins have these manifests.
func market(t *testing.T, name, more string, manifests map[string]string) string {
	files := map[string]string{}
	var list []string
	for n, m := range manifests {
		files[n+"/.claude-plugin/plugin.json"] = m
		files[n+"/commands/go.md"] = "Go"
		list = append(list, `{"name":"`+n+`","source":"./`+n+`"}`)
	}
	files[".claude-plugin/marketplace.json"] = `{"name":"` + name + `","owner":{"name":"x"}` + more + `,"plugins":[` + strings.Join(list, ",") + `]}`
	return write(t, t.TempDir(), files)
}

func TestDependenciesComeAlong(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newStore(t)
	for _, dir := range []string{
		market(t, "team", `,"allowCrossMarketplaceDependenciesOn":["friend"]`, map[string]string{
			"app":    `{"name":"app","dependencies":["lib",{"name":"base","version":"^1.2"},"tool@friend","odd@stranger","gone@nowhere"]}`,
			"lib":    `{"name":"lib","dependencies":["app","base"]}`, // a circle
			"base":   `{"name":"base","version":"1.4.0"}`,
			"new":    `{"name":"new","dependencies":[{"name":"base","version":"^2"}]}`,
			"broken": `{"name":"broken","dependencies":["missing"]}`,
		}),
		market(t, "friend", "", map[string]string{"tool": `{"name":"tool"}`}),
		market(t, "stranger", "", map[string]string{"odd": `{"name":"odd"}`}),
	} {
		if _, err := s.AddMarketplace(ctx, dir, ""); err != nil {
			t.Fatal(err)
		}
	}
	none := func(string) bool { return false }
	b, err := s.PrepareAll(ctx, "app@team", "", none)
	if err != nil {
		t.Fatal(err)
	}
	if b.Names() != "app@team, lib@team, base@team, tool@friend" || len(b.Left) != 2 {
		t.Fatalf("%s, left %v", b.Names(), b.Left)
	}
	text := strings.Join(b.Text(), "\n")
	for _, want := range []string{"4 plugins, because", "does not allow plugins from stranger", "gone@nowhere"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	for _, g := range b.Plugins {
		if err := g.Commit(ctx, ""); err != nil {
			t.Fatal(err)
		}
	}
	// Those that are there are not fetched again, only switched on.
	if b, err = s.PrepareAll(ctx, "app@team", "", none); err != nil || b.Names() != "app@team, lib@team, base@team, tool@friend" || len(b.Plugins) != 1 {
		t.Fatalf("%v %+v", err, b)
	}
	b.Discard()
	for name, want := range map[string]string{"new@team": "1.4.0 is installed", "broken@team": "needs missing@team"} {
		if _, err := s.PrepareAll(ctx, name, "", none); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if left, _ := os.ReadDir(s.Root + "/staging"); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestSecretsAreForTheUserOnly(t *testing.T) {
	t.Parallel()
	ctx, s := context.Background(), newStore(t)
	if err := s.SetSecrets(ctx, "a@m", map[string]any{"token": "s3cret", "other": "x"}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(s.secretsFile())
	if err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", fi.Mode(), err)
	}
	_ = s.SetSecrets(ctx, "a@m", map[string]any{"other": nil})
	if got, err := s.Secrets("a@m"); err != nil || len(got) != 1 || got["token"] != "s3cret" {
		t.Fatal(got, err)
	}
	_ = s.SetSecrets(ctx, "a@m", nil)
	if data, _ := os.ReadFile(s.secretsFile()); strings.Contains(string(data), "a@m") {
		t.Fatalf("%s", data)
	}
}

func TestSourcesThatAreRefusedSayWhy(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	dir := write(t, t.TempDir(), map[string]string{".claude-plugin/marketplace.json": `{"name":"m","owner":{"name":"x"},"plugins":[
		{"name":"a","source":{"source":"npm","package":"a"}},
		{"name":"b","source":{"source":"archive","url":"https://example.com/b.zip"}},
		{"name":"c","source":{"source":"command","command":"make"}}]}`})
	if _, err := s.AddMarketplace(context.Background(), dir, ""); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a": "npm", "b": "archive", "c": "command"} {
		if _, err := s.Prepare(context.Background(), name+"@m", ""); err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "not supported: ") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
