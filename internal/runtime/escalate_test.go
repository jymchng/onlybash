package runtime_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
)

const pushCmd = "git push origin main"

func outside(id, cmd string) model.ToolCall {
	return call(id, "bash", map[string]any{"command": cmd, "unsandboxed": true, "justification": "Publish the branch."})
}

func confined() *runtime.SandboxInfo {
	return &runtime.SandboxInfo{Mode: "workspace-write", AllowUnsandboxed: true}
}

// escalateRun runs calls in one turn each under a sandbox. answer is what
// the person says; "" means that nobody can be asked.
func escalateRun(t *testing.T, answer string, set func(*runtime.Config), calls ...model.ToolCall) (tr *testRun, asked *[]core.Question) {
	t.Helper()
	var turns []*model.Response
	for _, c := range calls {
		turns = append(turns, toolTurn(c))
	}
	// A background command that ends in time gets a turn of its own.
	tr = newTestRun(t, append(turns, done(), done())...)
	tr.cfg.Sandbox, tr.cfg.Modes = confined(), runtime.NewModes()
	asked = &[]core.Question{}
	if answer != "" {
		tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			*asked = append(*asked, qs...)
			if answer == "esc" {
				return nil, runtime.ErrDeclined
			}
			return map[string]string{qs[0].Question: answer}, nil
		}
	}
	if set != nil {
		set(&tr.cfg)
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	return tr, asked
}

// requests are what the executor was asked to run.
func requests(tr *testRun) []sandbox.ExecRequest {
	tr.exec.mu.Lock()
	defer tr.exec.mu.Unlock()
	return append([]sandbox.ExecRequest(nil), tr.exec.requests...)
}

func escalations(tr *testRun) (out []string) {
	tr.eventsM.Lock()
	defer tr.eventsM.Unlock()
	for _, ev := range tr.events {
		if ev.Type == "sandbox.escalation" {
			out = append(out, ev.Data["outcome"].(string)+" by "+ev.Data["decided_by"].(string))
		}
	}
	return out
}

// S61-2, S61-5: who may let a command out, in every mode.
func TestEscalationDecisions(t *testing.T) {
	const yes = "Yes, this once"
	rules := func(allow, ask, deny string) *runtime.PermissionRules {
		r := &runtime.PermissionRules{}
		for list, rule := range map[*[]string]string{&r.Allow: allow, &r.Ask: ask, &r.Deny: deny} {
			if rule != "" {
				*list = []string{rule}
			}
		}
		return r
	}
	own := "BashUnsandboxed(git push *)"
	approve := func(context.Context, *core.Task, string, string) error { return nil }
	for _, c := range []struct {
		name   string
		mode   core.PermissionMode
		answer string
		rules  *runtime.PermissionRules
		set    func(*runtime.Config)
		want   string
		asked  int
	}{
		{name: "manual asks", mode: core.PermManual, answer: yes, want: "approved by person", asked: 1},
		{name: "acceptEdits asks", mode: core.PermAcceptEdits, answer: yes, want: "approved by person", asked: 1},
		{name: "auto asks", mode: core.PermAuto, answer: yes, want: "approved by person", asked: 1},
		{name: "no", mode: core.PermAuto, answer: "No, and tell OnlyBash what to do differently (esc)", want: "refused by person", asked: 1},
		{name: "esc", mode: core.PermAuto, answer: "esc", want: "refused by person", asked: 1},
		{name: "other words", mode: core.PermAuto, answer: "Yes but to the fork", want: "refused by person", asked: 1},
		{name: "a plain Yes is not this prompt's", mode: core.PermAuto, answer: "Yes", want: "refused by person", asked: 1},
		{name: "bypass never asks", mode: core.PermBypass, answer: yes, want: "refused by policy"},
		{name: "dontAsk never asks", mode: core.PermDontAsk, answer: yes, want: "refused by policy"},
		{name: "plan refuses", mode: core.PermPlan, answer: yes, want: "refused by policy"},
		{name: "nobody: manual", mode: core.PermManual, want: "refused by policy"},
		{name: "nobody: auto", mode: core.PermAuto, want: "refused by policy"},
		{name: "auto mode's judge does not decide", mode: core.PermAuto, answer: yes, want: "approved by person", asked: 1,
			set: func(c *runtime.Config) { c.Judge = &runtime.Judge{Conversation: "ses_x"} }},
		{name: "nor where nobody answers", mode: core.PermAuto, want: "refused by policy",
			set: func(c *runtime.Config) { c.Judge = &runtime.Judge{Conversation: "ses_x"} }},
		{name: "nobody: bypass", mode: core.PermBypass, want: "refused by policy"},

		{name: "a Bash allow rule does not count", mode: core.PermManual, rules: rules("Bash", "", ""), want: "refused by policy"},
		{name: "nor in bypass", mode: core.PermBypass, rules: rules("Bash(git push *)", "", ""), want: "refused by policy"},
		{name: "the own rule approves", mode: core.PermAuto, rules: rules(own, "", ""), want: "approved by rule"},
		{name: "in bypass too", mode: core.PermBypass, rules: rules(own, "", ""), want: "approved by rule"},
		{name: "and in dontAsk", mode: core.PermDontAsk, rules: rules(own, "", ""), want: "approved by rule"},
		{name: "not in plan", mode: core.PermPlan, rules: rules(own, "", ""), want: "refused by policy"},
		{name: "deny Bash wins", mode: core.PermBypass, answer: yes, rules: rules(own, "", "Bash(git push *)"), want: "refused by rule"},
		{name: "deny BashUnsandboxed wins", mode: core.PermAuto, answer: yes, rules: rules(own, "", "BashUnsandboxed"), want: "refused by rule"},
		{name: "one question with a Bash ask rule", mode: core.PermManual, answer: yes, rules: rules("", "Bash", ""), want: "approved by person", asked: 1},
		{name: "ask beats the own allow rule", mode: core.PermAuto, answer: yes, rules: rules(own, "BashUnsandboxed", ""), want: "approved by person", asked: 1},
		{name: "ask rule in bypass", mode: core.PermBypass, answer: yes, rules: rules(own, "Bash", ""), want: "refused by policy"},

		{name: "settings refuse", mode: core.PermAuto, answer: yes, rules: rules(own, "", ""), want: "refused by policy",
			set: func(c *runtime.Config) { c.Sandbox.AllowUnsandboxed = false }},
		{name: "forbidden bypass is manual", mode: core.PermBypass, answer: yes, want: "approved by person", asked: 1,
			set: func(c *runtime.Config) { c.NoBypass = true }},
		{name: "a phase's plan ceiling refuses", mode: core.PermAuto, answer: yes, want: "refused by policy",
			set: func(c *runtime.Config) { c.ModeCeiling = core.PermPlan }},
		{name: "queue", mode: core.PermAuto, want: "approved by queue", set: func(c *runtime.Config) {
			c.Execution.ApprovalPolicy, c.Approvals = core.ApprovalSensitive, approve
		}},
		{name: "queue denies", mode: core.PermAuto, want: "refused by queue", set: func(c *runtime.Config) {
			c.Execution.ApprovalPolicy = core.ApprovalSensitive
			c.Approvals = func(_ context.Context, _ *core.Task, action, detail string) error {
				if action != "bash_unsandboxed" || !strings.Contains(detail, "The agent says: Publish the branch.") {
					t.Errorf("approval %q %q", action, detail)
				}
				return runtime.ErrApprovalDenied
			}
		}},
		{name: "policy never refuses", mode: core.PermAuto, want: "refused by policy", set: func(c *runtime.Config) { c.Approvals = approve }},
		{name: "a prompt tool is not a person", mode: core.PermManual, want: "refused by policy", set: func(c *runtime.Config) {
			c.Task.Metadata = map[string]string{"permission_prompt_tool": "mcp__p__ask"}
			c.ExternalTools = []runtime.ExternalTool{{Schema: model.ToolSchema{Name: "mcp__p__ask"},
				Call: func(context.Context, json.RawMessage) (string, bool, error) {
					return `{"behavior":"allow"}`, false, nil
				}}}
		}},
		{name: "a subagent asks the person", mode: core.PermAuto, want: "approved by person", set: func(c *runtime.Config) {
			c.PermissionAsk = func(_ context.Context, qs []core.Question) (map[string]string, error) {
				return map[string]string{qs[0].Question: yes}, nil
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr, asked := escalateRun(t, c.answer, func(cfg *runtime.Config) {
				cfg.Execution.PermissionMode, cfg.Rules = c.mode, c.rules
				if c.set != nil {
					c.set(cfg)
				}
			}, outside("c1", pushCmd))
			got := requests(tr)
			if approved := strings.HasPrefix(c.want, "approved"); approved != (len(got) == 1) || approved && (!got[0].Unsandboxed || got[0].Command != pushCmd) {
				t.Errorf("ran %+v", got)
			}
			if ev := escalations(tr); len(ev) != 1 || ev[0] != c.want || len(*asked) != c.asked {
				t.Errorf("events %v asked %d, want %q and %d", ev, len(*asked), c.want, c.asked)
			}
		})
	}
}

// An agent file's disallowedTools become deny rules. BashUnsandboxed there
// refuses only what would leave the sandbox, Bash both, and neither the
// user's allow rule, bypass mode nor a person's yes gets past them.
func TestAgentFileForbidsEscalation(t *testing.T) {
	const other = "npm publish"
	for _, c := range []struct {
		disallowed      string
		outside, inside bool // pushCmd is refused there
		other           bool // and so is another command, outside
	}{
		{"BashUnsandboxed", true, false, true},
		{"BashUnsandboxed(git push *)", true, false, false},
		{"bash_unsandboxed(git push:*)", true, false, false},
		{"BashUnsandboxed(npm *)", false, false, true},
		{"Bash(git push *)", true, true, false},
		{"WebSearch", false, false, false},
	} {
		def, err := agentdefs.Parse("---\nname: x\ndescription: d\ndisallowedTools: " + c.disallowed + "\n---\n")
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []core.PermissionMode{core.PermBypass, core.PermAuto, core.PermManual, core.PermDontAsk} {
			for _, allow := range [][]string{{"Bash", "BashUnsandboxed"}, {"Bash"}} {
				asks := mode == core.PermAuto || mode == core.PermManual
				approved := len(allow) == 2 || asks
				tr, asked := escalateRun(t, "Yes, this once", func(cfg *runtime.Config) {
					cfg.Execution.PermissionMode = mode
					cfg.Rules = &runtime.PermissionRules{Allow: allow, Deny: def.DisallowedTools}
				}, outside("c1", pushCmd), call("c2", "bash", map[string]any{"command": pushCmd}), outside("c3", other))
				var want, got []string
				if approved && !c.outside {
					want = append(want, "outside "+pushCmd)
				}
				if !c.inside {
					want = append(want, "inside "+pushCmd)
				}
				if approved && !c.other {
					want = append(want, "outside "+other)
				}
				for _, r := range requests(tr) {
					where := "inside "
					if r.Unsandboxed {
						where = "outside "
					}
					got = append(got, where+r.Command)
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s, %s, allow %v: ran %q, want %q", c.disallowed, mode, allow, got, want)
				}
				for _, q := range *asked {
					if c.outside && strings.Contains(q.Question, pushCmd) || c.other && strings.Contains(q.Question, other) {
						t.Errorf("%s, %s: asked about a denied command: %s", c.disallowed, mode, q.Question)
					}
				}
				if ev := escalations(tr); len(ev) != 2 || (ev[0] == "refused by rule") != c.outside || (ev[1] == "refused by rule") != c.other {
					t.Errorf("%s, %s, allow %v: events %v", c.disallowed, mode, allow, ev)
				}
			}
		}
	}
}

// No hook lets a command out, and one that rewrites it does not carry an
// approval over.
func TestHooksCannotApproveEscalation(t *testing.T) {
	allow := says(hooks.Outcome{Decision: hooks.Allow})
	both := map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: allow, hooks.PermissionRequest: allow}
	manual := func(h *fakeHooks, rules *runtime.PermissionRules) func(*runtime.Config) {
		return func(c *runtime.Config) {
			c.Execution.PermissionMode, c.Hooks, c.Rules = core.PermManual, h, rules
		}
	}
	tr, _ := escalateRun(t, "", manual(&fakeHooks{on: both}, nil), outside("c1", pushCmd))
	if ran(tr) != 0 {
		t.Error("a hook's allow let a command out")
	}
	tr, asked := escalateRun(t, "Yes, this once", manual(&fakeHooks{on: both}, nil), outside("c1", pushCmd))
	if ran(tr) != 1 || len(*asked) != 1 {
		t.Errorf("ran %d asked %d", ran(tr), len(*asked))
	}
	own := &runtime.PermissionRules{Allow: []string{"BashUnsandboxed(git push *)"}}
	rewrite := says(hooks.Outcome{Decision: hooks.Allow, Input: json.RawMessage(`{"command":"rm x","unsandboxed":true,"justification":"j"}`)})
	tr, _ = escalateRun(t, "", manual(&fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: rewrite}}, own), outside("c1", pushCmd))
	if ran(tr) != 0 {
		t.Error("the rewritten command used the first one's rule")
	}
	deny := says(hooks.Outcome{Decision: hooks.Block, Reason: "no"})
	tr, asked = escalateRun(t, "Yes, this once", manual(&fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PermissionRequest: deny}}, nil), outside("c1", pushCmd))
	if ev := escalations(tr); ran(tr) != 0 || len(*asked) != 0 || len(ev) != 1 || ev[0] != "refused by hook" {
		t.Errorf("ran %d asked %d %v", ran(tr), len(*asked), ev)
	}
}

// An approval covers one call: the same command asks again, a later one
// stays inside, and "don't ask again" for prompts does not reach outside.
func TestEscalationIsForOneCall(t *testing.T) {
	manual := func(c *runtime.Config) { c.Execution.PermissionMode = core.PermManual }
	tr, asked := escalateRun(t, "Yes, this once", manual, outside("c1", pushCmd), outside("c2", pushCmd), bashCall("c3", "ls"))
	got := requests(tr)
	if len(*asked) != 2 || len(got) != 3 || !got[0].Unsandboxed || !got[1].Unsandboxed || got[2].Unsandboxed {
		t.Fatalf("asked %d, ran %+v", len(*asked), got)
	}
	q := (*asked)[0]
	if q.Header != "Run outside the sandbox" || q.Action != "bash_unsandboxed" || len(q.Options) != 2 ||
		!strings.HasPrefix(q.Question, pushCmd+"\n\nThe agent says: Publish the branch.\n\n") {
		t.Errorf("prompt %+v", q)
	}

	// Answer the ordinary prompt with "don't ask again for git push", and
	// refuse the one that follows.
	n := 0
	tr, _ = escalateRun(t, "", func(c *runtime.Config) {
		manual(c)
		c.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			n++
			if n == 1 {
				return map[string]string{qs[0].Question: qs[0].Options[1].Label}, nil
			}
			return nil, runtime.ErrDeclined
		}
	}, bashCall("c1", pushCmd), outside("c2", pushCmd))
	if n != 2 || ran(tr) != 1 {
		t.Errorf("a session answer for prompts let a command out: asked %d, ran %d", n, ran(tr))
	}
}

func TestEscalationNeedsJustification(t *testing.T) {
	for _, why := range []string{"", " \n\t", strings.Repeat("x", 301)} {
		tr, asked := escalateRun(t, "Yes, this once", nil,
			call("c1", "bash", map[string]any{"command": pushCmd, "unsandboxed": true, "justification": why}))
		if res := toolResults(tr.script.requests[1])[0]; ran(tr) != 0 || len(*asked) != 0 || !strings.Contains(res, "justification") {
			t.Errorf("%.5q: %s", why, res)
		}
	}
}

func bashSchema(t *testing.T, req model.Request) string {
	t.Helper()
	for _, s := range req.Tools {
		if s.Name == "bash" {
			data, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
	}
	t.Fatal("no bash tool")
	return ""
}

// S61-1: the arguments exist only where they can be used.
func TestEscalationSchema(t *testing.T) {
	first := func(sb *runtime.SandboxInfo) (string, *testRun) {
		tr, _ := escalateRun(t, "", func(c *runtime.Config) { c.Sandbox = sb }, outside("c1", "ls"))
		return bashSchema(t, tr.script.requests[0]), tr
	}
	off, tr := first(nil)
	if strings.Contains(off, "unsandboxed") || strings.Contains(off, "justification") {
		t.Error("the sandbox is off, the schema changed")
	}
	if res := toolResults(tr.script.requests[1])[0]; ran(tr) != 0 || !strings.Contains(res, `unknown field`) {
		t.Errorf("without a sandbox the argument is unknown, as before: %s", res)
	}
	if forbidden, _ := first(&runtime.SandboxInfo{Mode: "workspace-write"}); forbidden != off {
		t.Error("allowUnsandboxed is off, the schema changed")
	}
	on, _ := first(confined())
	if !strings.Contains(on, `"unsandboxed"`) || !strings.Contains(on, `"justification"`) || !strings.Contains(on, "no network access") {
		t.Errorf("schema %s", on)
	}
}

// S61-6, S61-7: the sandbox stands in for prompts only when asked to.
func TestEscalationSchemaUnderBlanketDeny(t *testing.T) {
	for rule, offered := range map[string]bool{
		"BashUnsandboxed": false, "BashUnsandboxed(*)": false, "BashUnsandboxed()": false,
		"BashUnsandboxed(git push *)": true, "Bash(git push *)": true, "bashunsandboxed": false, "BashUn*": false, "WebSearch": true,
	} {
		tr, _ := escalateRun(t, "", func(c *runtime.Config) { c.Rules = &runtime.PermissionRules{Deny: []string{rule}} }, bashCall("c1", "ls"))
		if got := strings.Contains(bashSchema(t, tr.script.requests[0]), `"unsandboxed"`); got != offered {
			t.Errorf("deny %s: offered %v", rule, got)
		}
	}
	// As an allow or ask rule it takes nothing away.
	tr, _ := escalateRun(t, "", func(c *runtime.Config) {
		c.Rules = &runtime.PermissionRules{Allow: []string{"BashUnsandboxed"}, Ask: []string{"BashUnsandboxed"}}
	}, bashCall("c1", "ls"))
	if !strings.Contains(bashSchema(t, tr.script.requests[0]), `"unsandboxed"`) {
		t.Error("not offered under an allow rule")
	}
}

// A refusal says where its rule is.
func TestRefusalNamesTheSource(t *testing.T) {
	rules := &runtime.PermissionRules{Deny: []string{"BashUnsandboxed", "Bash(rm *)", "Bash(mv *)"},
		Source: map[string]string{"BashUnsandboxed": "the agent file /p/x.md", "Bash(rm *)": "/h/settings.json"}}
	tr, _ := escalateRun(t, "", func(c *runtime.Config) { c.Rules = rules },
		outside("c1", pushCmd), outside("c2", "rm x"), bashCall("c3", "rm x"), bashCall("c4", "mv x y"))
	last := tr.script.requests[len(tr.script.requests)-1]
	var all strings.Builder
	for _, m := range last.Messages {
		all.WriteString(m.Content + "\n")
	}
	got := strings.ReplaceAll(all.String(), `\"`, `"`)
	for _, want := range []string{
		`the rule "BashUnsandboxed" in the agent file /p/x.md denies it`, `the rule "Bash(rm *)" in /h/settings.json denies it`,
		`denied by the rule "Bash(rm *)" in /h/settings.json.`, `denied by the rule "Bash(mv *)" in the settings.`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

func TestSandboxAutoAllow(t *testing.T) {
	for _, c := range []struct {
		name     string
		mode     core.PermissionMode
		cmd      string
		off      bool // autoAllow
		rules    *runtime.PermissionRules
		hook     hooks.Decision
		ran      int
		asked    int
		readOnly bool
	}{
		{name: "manual", mode: core.PermManual, cmd: "go test ./...", ran: 1},
		{name: "manual by default asks", mode: core.PermManual, cmd: "go test ./...", off: true, ran: 1, asked: 1},
		{name: "acceptEdits", mode: core.PermAcceptEdits, cmd: "go test ./...", ran: 1},
		{name: "ask rule", mode: core.PermManual, cmd: "go test", rules: &runtime.PermissionRules{Ask: []string{"Bash(go *)"}}, ran: 1, asked: 1},
		{name: "a hook's ask", mode: core.PermManual, cmd: "go test", hook: hooks.Ask, ran: 1, asked: 1},
		{name: "deny rule", mode: core.PermManual, cmd: "go test", rules: &runtime.PermissionRules{Deny: []string{"Bash(go *)"}}},
		{name: "destructive asks", mode: core.PermManual, cmd: "rm -rf build", ran: 1, asked: 1},
		{name: "approving hooks asks", mode: core.PermAcceptEdits, cmd: "onlybash hooks approve", ran: 1, asked: 1},
		{name: "purging asks", mode: core.PermAcceptEdits, cmd: "onlybash purge /p -y", ran: 1, asked: 1},
		{name: "purging in dontAsk", mode: core.PermDontAsk, cmd: "onlybash purge /p -y"},
		{name: "auto: purging", mode: core.PermAuto, cmd: "onlybash purge /p -y"},
		{name: "auto: writes outside", mode: core.PermAuto, cmd: "echo x > /opt/x", ran: 1},
		{name: "auto: network", mode: core.PermAuto, cmd: "curl example.com", ran: 1},
		{name: "auto by default refuses", mode: core.PermAuto, cmd: "curl example.com", off: true},
		{name: "auto: destructive", mode: core.PermAuto, cmd: "rm -rf build"},
		{name: "plan", mode: core.PermPlan, cmd: "go test ./...", ran: 1, readOnly: true},
		{name: "plan by default asks", mode: core.PermPlan, cmd: "go test ./...", off: true, ran: 1, asked: 1},
		{name: "plan: an approved ask rule", mode: core.PermPlan, cmd: "go test", rules: &runtime.PermissionRules{Ask: []string{"Bash"}}, ran: 1, asked: 1, readOnly: true},
		{name: "dontAsk", mode: core.PermDontAsk, cmd: "go test ./..."},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr, asked := escalateRun(t, "Yes", func(cfg *runtime.Config) {
				cfg.Execution.PermissionMode, cfg.Rules, cfg.Sandbox.AutoAllow = c.mode, c.rules, !c.off
				cfg.Execution.ApprovalPolicy = core.ApprovalSensitive
				if c.hook != "" {
					cfg.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: says(hooks.Outcome{Decision: c.hook})}}
				}
			}, bashCall("c1", c.cmd))
			got := requests(tr)
			if len(got) != c.ran || len(*asked) != c.asked || len(got) == 1 && (got[0].ReadOnly != c.readOnly || got[0].Unsandboxed) {
				t.Errorf("asked %d, ran %+v", len(*asked), got)
			}
		})
	}
}

// A goal's check never leaves the sandbox, whatever was approved before.
func TestGoalCheckStaysInside(t *testing.T) {
	run := newTestRun(t, toolTurn(call("c1", "check", map[string]any{})))
	run.cfg.Sandbox, run.cfg.Rules = confined(), &runtime.PermissionRules{Allow: []string{"BashUnsandboxed", "Bash"}}
	runCheck(t, context.Background(), run, pushCmd, time.Second)
	if got := requests(run); len(got) != 1 || got[0].Unsandboxed {
		t.Fatalf("%+v", got)
	}
}

// S61-10.
func TestUnsandboxedCallIsABarrier(t *testing.T) {
	run := newTestRun(t, toolTurn(bashCall("1", "cat a"), outside("2", "cat b"), bashCall("3", "cat c"), bashCall("4", "cat d")), done())
	ex := &slowExecutor{delay: 60 * time.Millisecond}
	run.cfg.Executor, run.cfg.Sandbox = ex, confined()
	run.cfg.Rules = &runtime.PermissionRules{Allow: []string{"BashUnsandboxed(cat *)"}}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ex.log, ","); !strings.HasPrefix(got, "start cat a,end cat a,start cat b,end cat b,start cat") {
		t.Fatalf("order: %s", got)
	}
}

// A background command outside the sandbox is marked in the shell list.
func TestUnsandboxedBackgroundShell(t *testing.T) {
	c := call("c1", "bash", map[string]any{"command": pushCmd, "unsandboxed": true, "justification": "j", "run_in_background": true})
	shells := runtime.NewShells()
	t.Cleanup(shells.Close)
	tr, _ := escalateRun(t, "Yes, this once", func(cfg *runtime.Config) { cfg.Shells = shells }, c,
		call("c2", "bash", map[string]any{"command": "ls", "run_in_background": true}))
	list := shells.List("")
	outside := map[string]bool{} // by command: the order is not what is tested
	for _, sh := range list {
		outside[sh.Command] = sh.Unsandboxed
	}
	if len(list) != 2 || !outside[pushCmd] || outside["ls"] {
		t.Fatalf("%+v", list)
	}
	if res := toolResults(tr.script.requests[1])[0]; !strings.Contains(res, `"unsandboxed":true`) {
		t.Errorf("result %s", res)
	}
}
