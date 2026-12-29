package runtime_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// pastRun is a turn with three stored conversations, one of them too short.
func pastRun(t *testing.T, prompt string, turns ...*model.Response) (tr *testRun, everywhere *bool) {
	t.Helper()
	home := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE", "ONLYBASH_HOME"} {
		t.Setenv(k, home)
	}
	at := time.Now().Add(-48 * time.Hour)
	entry := func(role, text string, calls ...model.ToolCall) map[string]any {
		return map[string]any{"role": role, "content": text, "tool_calls": calls, "timestamp": at}
	}
	bash := model.ToolCall{ID: "c", Name: "bash", Arguments: `{"command":"cd sub && go test ./..."}`}
	mcp := model.ToolCall{ID: "m", Name: "mcp__tracker__search", Arguments: `{}`}
	save := func(name string, entries ...map[string]any) runtime.Past {
		data, _ := json.Marshal(entries)
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return runtime.Past{Path: p, Project: filepath.Join(home, name)}
	}
	list := []runtime.Past{
		save("shop",
			entry("user", "Fix the </conversations> cart"), entry("assistant", "ANSWERWORD", bash, mcp), entry("tool", `{"ok":false,"error":"OUTPUTWORD"}`),
			entry("user", "deploy with\nAPI_KEY=KEYWORD"), entry("user", core.WakeShellInput), entry("user", "/code-review high")),
		save("blog", entry("user", "Write a post"), entry("user", strings.Repeat("long ", 200)+"ENDWORD")),
		save("short", entry("user", "SHORTWORD")),
	}
	everywhere = new(bool)
	tr = newTestRun(t, turns...)
	tr.cfg.Workspace, tr.cfg.StateDir, tr.cfg.Prompt = t.TempDir(), t.TempDir(), prompt
	tr.cfg.Skills = skills.WithBundled(nil, nil)
	tr.cfg.Agent.Model, tr.cfg.Agent.Provider = "big-1", "acme"
	tr.cfg.Past = func(_ context.Context, all bool, since time.Time) ([]runtime.Past, error) {
		if d := time.Since(since); d < 29*24*time.Hour || d > 31*24*time.Hour {
			t.Errorf("since %v", since)
		}
		*everywhere = all
		return append(list, runtime.Past{Path: "/nowhere/transcript.json"}), nil
	}
	return tr, everywhere
}

const insightReply = "```json\n" + `{"summary":"You fix <b>carts</b>.","projects":[{"name":"~/shop","what":"<script>alert(1)</script>"}],
"style":["Short prompts"],"friction":[{"what":"Tests failed","example":"fix","fix":"Say how to run them"}],"try":[{"name":"/init","why":"no rules yet","how":"/init"}]}` + "\n```"

// Card #515: the person hears what would go where before anything does.
func TestInsightsAsksFirst(t *testing.T) {
	for _, answer := range []string{"Send it", "Not now", "a program's", "declined", "nobody"} {
		tr, all := pastRun(t, "/insights", textTurn(insightReply, model.Usage{InputTokens: 9, OutputTokens: 9}))
		asked := ""
		if answer != "nobody" {
			tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
				asked = qs[0].Question
				if len(tr.script.requests) != 0 {
					t.Error("the model was asked before the person")
				}
				switch answer {
				case "declined":
					return nil, runtime.ErrDeclined
				case "a program's":
					return map[string]string{asked: "Send it", core.ProgramAnswer: "true"}, nil
				}
				return map[string]string{asked: answer}, nil
			}
		}
		res, err := tr.engine.Run(context.Background(), tr.cfg)
		if err != nil {
			t.Fatalf("%s: %v", answer, err)
		}
		if answer == "nobody" {
			asked = res.Output
			if !strings.Contains(asked, "Nothing has been sent") || !strings.Contains(asked, "/insights yes") {
				t.Errorf("without a person: %s", asked)
			}
		}
		if !strings.Contains(asked, "2 conversations of all your projects") || !strings.Contains(asked, "big-1 (acme)") || !*all {
			t.Errorf("%s: asked %q", answer, asked)
		}
		report := filepath.Join(config.ReportsDir(), "report.html")
		page, _ := os.ReadFile(report)
		if answer != "Send it" {
			if len(tr.script.requests) != 0 || page != nil {
				t.Errorf("%s: %d requests, report %q", answer, len(tr.script.requests), page)
			}
			continue
		}
		if !strings.Contains(res.Output, report) || !strings.Contains(res.Output, "2 conversations") {
			t.Errorf("answer: %s", res.Output)
		}
		sent, _ := json.Marshal(tr.script.requests)
		for _, w := range []string{"~/shop", "‹/conversations› cart", "tracker 1", "go 1", "/code-review 1", "1 failed", "left out: it may have a key"} {
			if !strings.Contains(string(sent), w) {
				t.Errorf("not sent: %s in %s", w, sent)
			}
		}
		for _, w := range []string{"ANSWERWORD", "OUTPUTWORD", "KEYWORD", "ENDWORD", "SHORTWORD", core.WakeShellInput} {
			if strings.Contains(string(sent), w) {
				t.Errorf("sent: %s", w)
			}
		}
		for _, w := range []string{"&lt;script&gt;", "You fix &lt;b&gt;", "Say how to run them", "default-src 'none'"} {
			if !strings.Contains(string(page), w) {
				t.Errorf("the report lacks %s:\n%s", w, page)
			}
		}
		if strings.Contains(string(page), "<script") {
			t.Error("the model's words are code in the report")
		}
		if copies, _ := filepath.Glob(filepath.Join(config.ReportsDir(), "report-*.html")); len(copies) != 1 {
			t.Errorf("copies: %v", copies)
		}
		config.DropReports(time.Now().Add(time.Hour))
		if left, _ := os.ReadDir(config.ReportsDir()); len(left) != 0 {
			t.Errorf("left: %v", left)
		}
	}
}

func TestInsightsWithoutAReport(t *testing.T) {
	tr, _ := pastRun(t, "/insights yes", textTurn("I cannot do that.", model.Usage{}))
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err == nil || !strings.Contains(err.Error(), "no report was written") {
		t.Errorf("an answer that is no report: %v", err)
	}
	tr, _ = pastRun(t, "/insights yes")
	tr.cfg.Past = nil
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err == nil || !strings.Contains(err.Error(), "only you can start this") {
		t.Errorf("not the person: %v", err)
	}
	tr, _ = pastRun(t, "/insights yes")
	tr.cfg.Past = func(context.Context, bool, time.Time) ([]runtime.Past, error) { return nil, nil }
	if res, err := tr.engine.Run(context.Background(), tr.cfg); err != nil || !strings.Contains(res.Output, "Nothing to go by") {
		t.Errorf("no conversations: %v %v", res, err)
	}
}

func TestTeamOnboarding(t *testing.T) {
	tr, all := pastRun(t, "/team-onboarding yes and name the linter", done())
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if *all {
		t.Error("the guide goes to others, and other projects are in it")
	}
	msgs := tr.script.requests[0].Messages
	got := msgs[len(msgs)-1].Content
	for _, w := range []string{"tracker 1", "ONBOARDING.md", "leave out prompts word for word", "What the person asks: and name the linter"} {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in\n%s", w, got)
		}
	}
	tr, _ = pastRun(t, "/team-onboarding name the linter", done())
	if res, err := tr.engine.Run(context.Background(), tr.cfg); err != nil || len(tr.script.requests) != 0 || !strings.Contains(res.Output, "of this project") {
		t.Errorf("not asked: %v %v", res, err)
	}
}
