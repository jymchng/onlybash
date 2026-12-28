package server

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// Card #488: with sandbox.network.strictAllowlist a host that is not listed is
// refused whatever else opens the network, what the person allowed earlier in
// the conversation does not count, and nothing is offered.
func TestStrictHosts(t *testing.T) {
	connect := func(host string) model.ToolCall {
		return bash(`bash -c 'exec 3<>/dev/tcp/127.0.0.1/3128; printf "CONNECT ` + host + `:443 HTTP/1.1\r\n\r\n" >&3; cat <&3'`)
	}
	for name, c := range map[string]struct {
		more   string
		change func(*core.Agent, *core.Task)
	}{
		"by default":           {},
		"sandboxNetwork is on": {more: `,"sandboxNetwork":true`},
		"the agent's network":  {change: func(a *core.Agent, _ *core.Task) { a.Sandbox.Network = true }},
		"bypass mode":          {change: func(a *core.Agent, _ *core.Task) { a.Execution.PermissionMode = core.PermBypass }},
	} {
		t.Run(name, func(t *testing.T) {
			srv, task, _ := sandboxTask(t, `{"sandbox":{"mode":"workspace-write","network":{"strictAllowlist":true}}`+c.more+`}`, sandbox.HelperCommand(),
				func(a *core.Agent, k *core.Task) {
					if c.change != nil {
						c.change(a, k)
					}
				}, connect("new.test"))
			done := waitTask(t, srv, task.ID)
			needSandbox(t, done)
			srv.executor.flushEvents(task.ID)
			out := ""
			for _, ev := range taskEvents(t, srv, task.ID, "tool.end") {
				out += toJSON(ev.Data)
			}
			if !strings.Contains(out, "strictAllowlist") || strings.Contains(out, "is then asked") {
				t.Errorf("the model is told %s", out)
			}
			blocks := srv.modes.AutoBlocks(done.SessionID)
			if len(blocks) != 1 || blocks[0].Detail != "new.test" || blocks[0].Approvable || !strings.Contains(blocks[0].Reason, "strictAllowlist") {
				t.Fatalf("listed %+v", blocks)
			}
			if found, ok := srv.modes.ApproveAutoBlock(done.SessionID, blocks[0].ID, true); !found || ok {
				t.Error("can be approved")
			}
		})
	}
}

// Landlock cannot tell hosts apart: there the network is closed.
func TestStrictHostsWithLandlock(t *testing.T) {
	task, _, results := sandboxRun(t, `{"sandbox":{"mode":"workspace-write","backend":"landlock","network":{"strictAllowlist":true}},"sandboxNetwork":true}`,
		sandbox.HelperCommand(), nil, bash(`bash -c 'exec 3<>/dev/tcp/127.0.0.1/9' 2>&1`))
	needSandbox(t, task)
	if out := strings.Join(results, ""); !strings.Contains(strings.ToLower(out), "permission denied") && !strings.Contains(strings.ToLower(out), "not permitted") {
		t.Errorf("%s: a command may connect: %s %s", task.State, out, task.Error)
	}
}

// What the person allowed earlier in the conversation no longer counts, and
// neither does a network that is on as a whole.
func TestClosedHostsIgnoreTheApproval(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	for _, n := range []config.SandboxNetwork{{}, {StrictAllowlist: true}, {AllowManagedDomainsOnly: true}} {
		n.AllowedDomains, n.DeniedDomains = []string{"a.test", "d.test"}, []string{"d.test"}
		for _, network := range []bool{false, true} {
			h := sandboxHosts(&config.SandboxSettings{Network: n}, network, nil, func(string, string) bool { return false })
			var open []string
			for _, host := range []string{"a.test", "said-yes.test", "d.test"} {
				if _, err := h(host, 443); err == nil {
					open = append(open, host)
				}
			}
			want := "a.test"
			if !n.Closed() {
				want += " said-yes.test"
			}
			if got := strings.Join(open, " "); got != want {
				t.Errorf("%+v, network %t: open %s, want %s", n, network, got, want)
			}
		}
	}
}
