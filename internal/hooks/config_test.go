package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func TestMatcher(t *testing.T) {
	for _, c := range []struct {
		matcher, tool string
		want          bool
	}{
		{"", "bash", true},
		{"*", "mcp__x__y", true},
		{"Bash", "bash", true},
		{"bash", "bash", true},
		{"Bash", "bash_history", false},
		{"Edit|Write", "write", true},
		{"Edit, Write", "write", true},
		{"Edit|Write", "bash", false},
		{"Task", "task", true},
		{"Agent", "task", true},
		{"mcp__db", "mcp__db__query", false}, // plain names are exact
		{"mcp__db__.*", "mcp__db__query", true},
		{"^Ba", "bash", true},
		{"as", "bash", false},  // still a plain name
		{"[a]s", "bash", true}, // an expression is unanchored
		{"Notebook.*", "bash", false},
	} {
		m, err := compileMatcher(PreToolUse, c.matcher)
		if err != nil {
			t.Fatal(err)
		}
		if got := (Handler{match: m}).matchesTool(c.tool); got != c.want {
			t.Errorf("matcher %q on %s = %v, want %v", c.matcher, c.tool, got, c.want)
		}
	}
}

func TestParseReportsEveryProblem(t *testing.T) {
	for _, c := range []struct{ name, doc, state, problem string }{
		{"not an object", `[]`, StateInvalid, "object"},
		{"event not a list", `{"PreToolUse":{}}`, StateInvalid, "list"},
		{"group without hooks", `{"PreToolUse":[{"matcher":"Bash"}]}`, StateInvalid, "no \"hooks\""},
		{"null group", `{"PreToolUse":[null]}`, StateInvalid, "object"},
		{"hook not an object", `{"PreToolUse":[{"hooks":["x"]}]}`, StateInvalid, "object"},
		{"no command", `{"Stop":[{"hooks":[{"type":"command"}]}]}`, StateInvalid, "command"},
		{"no type", `{"Stop":[{"hooks":[{"command":"x"}]}]}`, StateInvalid, "type"},
		{"bad expression", `{"PreToolUse":[{"matcher":"(?=x)","hooks":[{"type":"command","command":"x"}]}]}`, StateInvalid, "matcher"},
		{"negative timeout", `{"Stop":[{"hooks":[{"type":"command","command":"x","timeout":-1}]}]}`, StateInvalid, "timeout"},
		{"text timeout", `{"Stop":[{"hooks":[{"type":"command","command":"x","timeout":"9"}]}]}`, StateInvalid, "timeout"},
		{"bad onFailure", `{"Stop":[{"hooks":[{"type":"command","command":"x","onFailure":"stop"}]}]}`, StateInvalid, "onFailure"},
		{"bad if", `{"PreToolUse":[{"hooks":[{"type":"command","command":"x","if":"Bash(git"}]}]}`, StateInvalid, "if"},
		{"if without a tool", `{"Stop":[{"hooks":[{"type":"command","command":"x","if":"Bash"}]}]}`, StateInvalid, "if"},
		{"unknown event", `{"NoSuchEvent":[{"hooks":[{"type":"command","command":"x"}]}]}`, StateUnsupported, "NoSuchEvent"},
		{"event there is not", `{"NoSuchEvent":[{"hooks":[{"type":"command","command":"x"}]}]}`, StateUnsupported, "no NoSuchEvent event"},
		{"agent handler", `{"PermissionRequest":[{"hooks":[{"type":"agent","prompt":"x"}]}]}`, StateUnsupported, "PermissionRequest"},
		{"prompt at a start", `{"SessionStart":[{"hooks":[{"type":"prompt","prompt":"x"}]}]}`, StateUnsupported, "SessionStart"},
		{"server at an end", `{"SessionEnd":[{"hooks":[{"type":"mcp_tool","server":"s","tool":"t"}]}]}`, StateUnsupported, "SessionEnd"},
	} {
		hs := parse([]byte(c.doc))
		if len(hs) != 1 || hs[0].State != c.state || !strings.Contains(hs[0].Problem, c.problem) {
			t.Errorf("%s: %+v", c.name, hs)
		}
	}
}

// A malformed hooks value neither stops the settings file from loading nor
// is lost.
func TestMalformedHooksStillLoadTheFile(t *testing.T) {
	w := newWorld(t)
	for _, v := range []string{`"x"`, `[1]`, `{"PreToolUse":7}`, `{"Stop":[{"hooks":[{"command":3}]}]}`} {
		w.write(filepath.Join(w.home, ".onlybash/settings.json"), `{"model":"m","hooks":`+v+`,"disableAllHooks":"maybe"}`)
		t.Chdir(w.home)
		st, err := config.LoadSettings()
		if err != nil || st.Model != "m" {
			t.Fatalf("%s: settings %v %v", v, st, err)
		}
		src := w.source(config.ScopeUser)
		if src.Handlers[0].State != StateInvalid || src.Status != StatusDisabled {
			t.Fatalf("%s: %+v", v, src)
		}
	}
	if len(config.IgnoredKeys()) != 0 {
		t.Fatalf("ignored keys: %v", config.IgnoredKeys())
	}
}

func TestIfFiltersToolCalls(t *testing.T) {
	w := newWorld(t)
	w.write(".onlybash/settings.json", hook(PreToolUse, "Bash", command("true")+`,"if":"Bash(git push *)"`))
	w.approve(config.ScopeProject)
	r := NewRunner(Load(w.project, nil), w.project, func(rule, tool string, input json.RawMessage) bool {
		return rule == "Bash(git push *)" && tool == "bash" && strings.Contains(string(input), "git push")
	})
	if !r.Matches(PreToolUse, "bash", json.RawMessage(`{"command":"git push o"}`)) {
		t.Fatal("the rule did not match")
	}
	if r.Matches(PreToolUse, "bash", json.RawMessage(`{"command":"ls"}`)) || r.Matches(PostToolUse, "bash", nil) {
		t.Fatal("matched another call")
	}
}

func TestInputNamesRoundTrip(t *testing.T) {
	in, _ := json.Marshal(claudeInput("bash", json.RawMessage(`{"command":"ls","timeout_seconds":90}`)))
	if string(in) != `{"command":"ls","timeout":90000}` {
		t.Fatalf("bash input %s", in)
	}
	if out, ok := ownInput("bash", in); !ok || string(out) != `{"command":"ls","timeout_seconds":90}` {
		t.Fatalf("back: %s", out)
	}
	in, _ = json.Marshal(claudeInput("write", json.RawMessage(`{"path":"a","content":"<b>"}`)))
	if !strings.Contains(string(in), `"file_path":"a"`) {
		t.Fatalf("write input %s", in)
	}
}

// The tool and the hook must read the same command.
func TestNormalizeInputClosesKeyTricks(t *testing.T) {
	type args struct {
		Command string `json:"command"`
	}
	for _, raw := range []string{
		`{"command":"ls","command":"rm x"}`, `{"command":"ls","Command":"rm x"}`,
		`{"COMMAND":"ls","command":"rm x"}`, "{\"command\":\"rm x\"}",
	} {
		var before args
		if err := json.Unmarshal([]byte(raw), &before); err != nil {
			t.Fatal(err)
		}
		m, _ := claudeInput("bash", NormalizeInput("bash", json.RawMessage(raw))).(map[string]any)
		if len(m) != 1 || m["command"] != before.Command {
			t.Errorf("%s: the hook sees %v, the tool runs %q", raw, m, before.Command)
		}
	}
	if got := NormalizeInput("mcp__x__y", json.RawMessage(`{"Path":1}`)); string(got) != `{"Path":1}` {
		t.Errorf("MCP keys keep their case: %s", got)
	}
	if foldKey("ſK") != "sk" {
		t.Errorf("foldKey = %q", foldKey("ſK"))
	}
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "onlybash-hooks-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("ONLYBASH_HOME", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// A hook that guards Read also guards view_image, and is told Read.
func TestViewImageIsRead(t *testing.T) {
	for matcher, want := range map[string]bool{"Read": true, "Read|Edit": true, "view_image": true, "": true, "Bash": false, "Edit": false} {
		m, err := compileMatcher(PreToolUse, matcher)
		if err != nil {
			t.Fatal(err)
		}
		if got := (Handler{match: m}).matchesTool("view_image"); got != want {
			t.Errorf("matcher %q: %v", matcher, got)
		}
	}
	in, _ := json.Marshal(claudeInput("view_image", json.RawMessage(`{"path":"a.png"}`)))
	back, ok := ownInput("view_image", in)
	if ToolName("view_image") != "Read" || string(in) != `{"file_path":"a.png"}` || !ok || string(back) != `{"path":"a.png"}` {
		t.Errorf("%s %s %s", ToolName("view_image"), in, back)
	}
}
