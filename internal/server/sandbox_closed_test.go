package server

import (
	"context"
	"os"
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

// Landlock cannot tell hosts apart: there the network is closed, also where it
// was on as a whole.
func TestStrictHostsWithLandlock(t *testing.T) {
	// Not in the temporary folder, see TestSandboxInfo.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.MkdirTemp(wd, ".sandbox-home-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("ONLYBASH_HOME", home)
	open := func(n config.SandboxNetwork) error {
		st := &config.SandboxSettings{Mode: "workspace-write", Backend: "landlock", Network: n}
		ex, err := ConfinedExecutor(context.Background(), st, sandbox.Policy{Workspace: t.TempDir(), Network: true}, nil, home, sandbox.NewProber(sandbox.HelperCommand()))
		if err != nil {
			return err
		}
		if ex.Confinement().Network {
			t.Error("the network is open")
		}
		return ex.Close()
	}
	if err := open(config.SandboxNetwork{StrictAllowlist: true}); err != nil {
		if os.Getenv("ONLYBASH_TEST_REQUIRE_SANDBOX") == "1" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	if err := open(config.SandboxNetwork{}); err == nil {
		t.Error("without the key Landlock takes an open network")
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
