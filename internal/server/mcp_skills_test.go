package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// skillCaller calls the skill tool with each of calls, then ends.
type skillCaller struct {
	resourceModel
	calls []string
}

func (p *skillCaller) Complete(_ context.Context, req model.Request) (*model.Response, error) {
	p.requests = append(p.requests, req)
	n := len(p.requests)
	if n > len(p.calls) {
		return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: "done"}}, nil
	}
	return &model.Response{Message: model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c" + string(rune('0'+n)), Name: "skill", Arguments: p.calls[n-1]}}}}, nil
}

func (p *skillCaller) results() string {
	var out strings.Builder
	for _, m := range p.requests[len(p.requests)-1].Messages {
		if m.Role != model.RoleAssistant {
			out.WriteString(m.Content + "\n")
		}
	}
	return out.String()
}

// A server's skill is loaded only with the person's word for this version, or
// a rule of theirs; what it says runs nothing.
func TestSkillOfAnMCPServer(t *testing.T) {
	const load, file = `{"name":"docs:pdf","args":"a.pdf"}`, `{"name":"docs:pdf","file":"a.md"}`
	yes := func(q core.Question) string { return q.Options[0].Label }
	always := func(q core.Question) string { return q.Options[1].Label }
	no := func(q core.Question) string { return q.Options[len(q.Options)-1].Label }
	allow := func(r ...string) *runtime.PermissionRules { return &runtime.PermissionRules{Allow: r} }
	deny := func(r ...string) *runtime.PermissionRules { return &runtime.PermissionRules{Deny: r} }
	ask := func(r ...string) *runtime.PermissionRules { return &runtime.PermissionRules{Ask: r} }
	for name, c := range map[string]struct {
		calls   []string
		mode    core.PermissionMode
		rules   *runtime.PermissionRules
		say     func(core.Question) string
		theirs  bool // the server is a project's
		asked   int
		read    string
		without string
		want    string
	}{
		"yes":                 {calls: []string{load}, mode: core.PermManual, say: yes, asked: 1, read: "SKILL.md", want: "Fill a.pdf with !`touch ran`"},
		"accept edits asks":   {calls: []string{load}, mode: core.PermAcceptEdits, say: yes, asked: 1, read: "SKILL.md"},
		"plan asks":           {calls: []string{load}, mode: core.PermPlan, say: yes, asked: 1, read: "SKILL.md"},
		"no":                  {calls: []string{load}, mode: core.PermManual, say: no, asked: 1},
		"bypass":              {calls: []string{load}, mode: core.PermBypass, read: "SKILL.md"},
		"don't ask":           {calls: []string{load}, mode: core.PermDontAsk, want: "needs permission"},
		"its files after yes": {calls: []string{load, file}, mode: core.PermManual, say: yes, asked: 1, read: "SKILL.md a.md", want: "the file"},
		"a file first":        {calls: []string{file, file}, mode: core.PermManual, say: yes, asked: 2, read: "a.md a.md"},
		"this version":        {calls: []string{load, load}, mode: core.PermManual, say: always, asked: 1, read: "SKILL.md SKILL.md"},
		"allowed":             {calls: []string{load}, mode: core.PermManual, rules: allow("Skill(mcp__docs__*)"), read: "SKILL.md"},
		"allowed by name":     {calls: []string{load}, mode: core.PermManual, rules: allow("Skill(docs:pdf)"), read: "SKILL.md"},
		"only tools allowed":  {calls: []string{load}, mode: core.PermManual, rules: allow("mcp__docs", "Skill(mcp__other__*)"), say: no, asked: 1},
		"a project's server":  {calls: []string{load}, mode: core.PermManual, rules: allow("Skill(mcp__docs__*)"), theirs: true, say: no, asked: 1},
		"denied":              {calls: []string{load}, mode: core.PermBypass, rules: deny("Skill(mcp__docs__*)"), want: "denied by the rule"},
		"server denied":       {calls: []string{load, file}, mode: core.PermBypass, rules: deny("mcp__docs"), want: "denied by the rule"},
		"ask in bypass":       {calls: []string{load}, mode: core.PermBypass, rules: ask("Skill(mcp__docs__*)"), say: yes, asked: 1, read: "SKILL.md"},
		"ask in manual":       {calls: []string{load}, mode: core.PermManual, rules: ask("Skill(docs:pdf)"), say: yes, asked: 1, read: "SKILL.md"},
		"ask for the server":  {calls: []string{load}, mode: core.PermBypass, rules: ask("mcp__docs"), say: yes, asked: 1, read: "SKILL.md"},
	} {
		t.Run(name, func(t *testing.T) {
			var read []string
			sk := skills.Skill{Name: "docs:pdf", Description: "Fill", Scope: skills.ScopeMCP, Source: "docs", ModelInvocable: true, UserInvocable: true, AllowedTools: []string{"Bash"},
				Remote: &skills.Remote{Server: "docs", Version: "0123456789abcdef", Files: []string{"a.md"}, Own: !c.theirs, Read: func(_ context.Context, name string) ([]byte, error) {
					read = append(read, name)
					if name == "a.md" {
						return []byte("the file"), nil
					}
					return []byte("---\nname: pdf\ndescription: Fill\nallowed-tools: Bash\n---\nFill $ARGUMENTS with !`touch ran`"), nil
				}}}
			model, dir := &skillCaller{calls: c.calls}, t.TempDir()
			var asked []core.Question
			cfg := runtime.Config{
				Session: &core.Session{ID: "ses_t"}, Agent: &core.Agent{ID: "agt_t"}, Task: &core.Task{ID: "tsk_t", SessionID: "ses_t", State: core.TaskAccepted},
				Provider: model, Workspace: dir, TranscriptPath: filepath.Join(dir, "t.json"), Prompt: "go", Skills: []skills.Skill{sk}, Rules: c.rules, Modes: runtime.NewModes(),
				Execution: core.ExecutionConfig{Mode: core.ModeAdaptive, MaxTurns: 10, MaxToolOutput: 1 << 16, PermissionMode: c.mode},
			}
			if c.say != nil {
				cfg.PermissionAsk = func(_ context.Context, q []core.Question) (map[string]string, error) {
					asked = append(asked, q[0])
					return map[string]string{q[0].Question: c.say(q[0])}, nil
				}
			}
			if _, err := runtime.NewEngine(runtime.Options{}).Run(context.Background(), cfg); err != nil {
				t.Fatal(err)
			}
			got := model.results()
			if len(asked) != c.asked || strings.Join(read, " ") != c.read || !strings.Contains(got, c.want) || strings.Contains(got, "allowed_tools") {
				t.Errorf("asked %d times (%+v), read %q, results:\n%s", len(asked), asked, read, got)
			}
			if len(asked) > 0 && !strings.Contains(asked[0].Question, "docs:pdf") {
				t.Errorf("the question does not name the skill: %q", asked[0].Question)
			}
			if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
				t.Error("a command of the skill ran")
			}

			// Typed by the person: only a deny rule counts.
			read, model.calls, model.requests, cfg.Prompt = nil, nil, nil, "/docs:pdf a.pdf"
			asked, cfg.TranscriptPath = nil, filepath.Join(dir, "typed.json")
			_, err := runtime.NewEngine(runtime.Options{}).Run(context.Background(), cfg)
			if refused := c.rules != nil && c.rules.Deny != nil; refused != (err != nil) || len(asked) > 0 {
				t.Errorf("typed: %v, asked %+v", err, asked)
			} else if !refused && !strings.Contains(model.results(), "skill of the MCP server \"docs\"") {
				t.Errorf("typed: %s", model.results())
			}
			untypedSkills(cfg.Skills)
			read, cfg.TranscriptPath = nil, filepath.Join(dir, "agent.json")
			if _, err := runtime.NewEngine(runtime.Options{}).Run(context.Background(), cfg); err != nil || read != nil {
				t.Errorf("a prompt of an agent: %v, read %q", err, read)
			}
		})
	}
}

// `onlybash mcp serve` runs what the folder's rules leave.
func TestBashFor(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("sh commands")
	}
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	write := func(rules string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(rules), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bash, end := BashFor(&config.Config{DataDir: home}, dir)
	defer end()
	call := func(command string) (map[string]any, bool) {
		t.Helper()
		args, _ := json.Marshal(map[string]string{"command": command})
		text, isError := bash(context.Background(), args)
		var out map[string]any
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatalf("%s: %q", command, text)
		}
		return out, isError
	}
	write(`{"permissions":{"deny":["Bash(touch no*)"],"ask":["Bash(touch ask*)"]}}`)
	if out, bad := call("touch yes && pwd"); bad || out["exit_code"] != 0.0 || !strings.Contains(out["stdout"].(string), filepath.Base(dir)) {
		t.Errorf("%v", out)
	}
	for command, want := range map[string]string{"touch no": "denied by the rule", "touch ask": "nobody can be asked", "rm -rf ~": "was not run"} {
		if out, bad := call(command); !bad || !strings.Contains(out["error"].(string), want) {
			t.Errorf("%s: %v", command, out)
		}
	}
	write(`{"permissions":{"deny":["Bash(timeout_seconds:7)"],"ask":["Bash(timeout_seconds:8)"]}}`) // rules about a parameter
	for limit, want := range map[string]string{"6": "yes", "7": "denied by the rule", "8": "nobody can be asked"} {
		if text, bad := bash(context.Background(), json.RawMessage(`{"command":"ls","timeout_seconds":`+limit+`}`)); bad != (limit != "6") || !strings.Contains(text, want) {
			t.Errorf("timeout %s: %s", limit, text)
		}
	}
	if out, _ := call("sleep 0.1; pwd"); out["background"] != nil {
		t.Errorf("%v", out)
	}
	if text, _ := bash(context.Background(), json.RawMessage(`{"command":"sleep 5","timeout_seconds":1}`)); !strings.Contains(text, `"timed_out":true`) || strings.Contains(text, "background") {
		t.Errorf("at its limit: %s", text) // it is stopped: nobody could read it later
	}
	write(`{"permissions":{"deny":["Bash(touch yes*)"]}}`) // counts from the next call
	if _, bad := call("touch yes2"); !bad {
		t.Error("the changed rule does not count")
	}
	write(`{"permissions":{"disableBypassPermissionsMode":"disable"}}`)
	if _, bad := call("touch bypass"); !bad {
		t.Error("the mode is forbidden, and a command that changes something ran")
	}
	if out, bad := call("ls"); bad || out["stdout"] != "yes\n" {
		t.Errorf("%v", out)
	}
	if text, bad := bash(context.Background(), json.RawMessage(`{}`)); !bad || !strings.Contains(text, "command is required") {
		t.Error(text)
	}
	write(`{`)
	if text, bad := bash(context.Background(), json.RawMessage(`{"command":"ls"}`)); !bad || !strings.Contains(text, "cannot be read") {
		t.Error(text)
	}
	if entries, _ := os.ReadDir(dir); !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == "yes" }) || len(entries) != 1 {
		t.Errorf("%v", entries)
	}
}
