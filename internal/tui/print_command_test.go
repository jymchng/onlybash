package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
)

// Card #P129: /config with -p sets how things look, and nothing that decides
// what may run.
func TestConfigInPrint(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	saved := func() string { b, _ := os.ReadFile(config.SettingsPath()); return string(b) }
	if said, err := printConfig(&Options{}, "verbose=true theme=dark"); err != nil || !strings.HasPrefix(said, "Set verbose to true in ") || !strings.Contains(saved(), `"theme": "dark"`) {
		t.Fatalf("%q %v %s", said, err, saved())
	}
	before := saved()
	for _, args := range []string{
		"", "theme", "nosuch=1", "verbose=maybe", "permissions.defaultMode=bypassPermissions", `permissions={"allow":["Bash(*)"]}`, "hooks={}",
		"verbose=false hooks={}", "sandbox.enabled=false", "env.A=b", "statusLine=x", "mcpServers={}", "autoContinueAtUsageLimit=true", "apiKeyHelper=x",
		"enableAllProjectMcpServers=true", "mode=guided", "provider=other", "disableAllHooks=true", "fileSuggestion=x",
	} {
		if said, err := printConfig(&Options{}, args); err == nil {
			t.Errorf("%q: %q", args, said)
		}
	}
	if saved() != before {
		t.Errorf("saved: %s", saved())
	}
	known := config.SettingKeys()
	for _, k := range configInPrint {
		if !strings.Contains(" "+strings.Join(known, " ")+" ", " "+k+" ") {
			t.Errorf("no setting %s", k)
		}
	}
}

func TestModelNamedInPrint(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"providers":[{"name":"a","configured":true,"source":"live","models":["one","org/two","both"]},
			{"name":"b","configured":true,"models":["three","both"]},{"name":"c","configured":true,"models":["both"]},{"name":"d","models":["four"]},{"name":"e","configured":true,"models":["five"]}]}`))
	}))
	defer srv.Close()
	c := client.New(srv.URL)
	for _, x := range [][3]string{
		{"a", "ONE", "a one"}, {"a", "org/two", "a org/two"}, {"a", "three", "b three"}, {"a", "both", "a both"}, {"a", "b/both", "b both"},
		{"a", "Opus", "a opus"}, {"local", "anything", "local anything"}, {"e", "six", "e six"}, {"a", "four", ""}, {"a", "tree", ""}, {"local", "both", ""},
	} {
		p, id, err := namedInCatalog(context.Background(), &Options{Client: c, Provider: x[0]}, x[1])
		if got := strings.TrimSpace(p + " " + id); got != x[2] || (err != nil) != (x[2] == "") {
			t.Errorf("%v: %q %v", x, got, err)
		}
	}
	// What the settings forbid stays forbidden.
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"availableModels":["one"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := printModel(context.Background(), &Options{Client: c, Provider: "a", SessionID: "ses"}, "org/two"); err == nil || !strings.Contains(err.Error(), "availableModels") {
		t.Errorf("%v", err)
	}
}

func TestEffortInPrint(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	o := &Options{Model: "m-1", Provider: "a"}
	if said, err := printEffort(o, "high"); err != nil || !strings.HasPrefix(said, "Set effort level to high (saved as your default for m-1") {
		t.Errorf("%q %v", said, err)
	}
	if saved, err := config.LoadEffort(nil); err != nil || saved.For("m-1").Level != "high" {
		t.Errorf("%+v %v", saved.For("m-1"), err)
	}
	for _, args := range []string{"max", "low --session", "ultracode", "hihg"} {
		if said, err := printEffort(o, args); err == nil {
			t.Errorf("%s: %q", args, said)
		}
	}
	// A run with several messages keeps it from one to the next.
	o.InputFormat = "stream-json"
	if _, err := printEffort(o, "low --session"); err != nil || o.EffortLevel() != "low" {
		t.Errorf("%s %v", o.EffortLevel(), err)
	}
	if _, err := printEffort(o, "ultracode"); err != nil || !o.ultracodeOn() {
		t.Error(err)
	}
}
