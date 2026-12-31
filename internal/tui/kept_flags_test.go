package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

func TestFlagsThereAndBack(t *testing.T) {
	all := map[string]string{}
	for _, f := range keptFlags {
		all[f[0]] = "true"
	}
	for _, k := range keptKeys {
		all[k] = "x"
	}
	var o Options
	o.SetFlags(all)
	if got := o.Flags(); !maps.Equal(got, all) {
		t.Errorf("%v, want %v", got, all)
	}
	o.SetFlags(nil)
	if got := o.Flags(); len(got) != 0 {
		t.Errorf("left: %v", got)
	}
}

// /resume of a conversation that keeps its flags, and of one that does not.
func TestResumeTakesAndGivesBackFlags(t *testing.T) {
	defer config.UseFlag(nil)
	o := plainOpts()
	o.DisallowedTools, o.AllowBypass, o.Permission = []string{"WebFetch"}, true, core.PermAuto
	m := newModel(o)
	m.width = 100
	kept := map[string]string{"disallowed_tools": "Bash(touch *)\nWebFetch", "tools": "Read", "allowed_tools": "Edit", "settings": `{"permissions":{"deny":["Bash(rm *)"],"disableBypassPermissionsMode":"disable"}}`}
	next, _ := m.Update(resumedMsg{command: "/resume 1", id: "ses_b", title: "B", flags: kept})
	m = next.(model)
	if got := PickFlags(taskMetadata(&m.opts)); !maps.Equal(got, kept) || m.opts.AllowBypass || config.FlagInUse() == nil {
		t.Fatalf("goes on with %v", got)
	}
	if out := stripANSI(strings.Join(m.history, "")); !strings.Contains(strings.Join(strings.Fields(out), " "), "keeps the flags it was started with: --disallowedTools, --tools, --allowedTools, --settings") {
		t.Fatalf("not said:\n%s", out)
	}
	if rules := m.permRules("deny"); !slices.ContainsFunc(rules, func(r config.PermissionRule) bool { return r.Rule == "Bash(touch *)" }) {
		t.Errorf("/permissions shows %v", rules)
	}
	next, _ = m.Update(resumedMsg{command: "/resume 2", id: "ses_c", title: "C"})
	m = next.(model)
	if got := m.opts.Flags(); !maps.Equal(got, map[string]string{"disallowed_tools": "WebFetch"}) || !m.opts.AllowBypass || m.opts.kept().Own != nil || config.FlagInUse() != nil {
		t.Fatalf("back in its own: %v", got)
	}
	if out := stripANSI(strings.Join(m.history, "")); !strings.Contains(out, "The flags of this terminal apply again.") {
		t.Errorf("not said:\n%s", out)
	}
}

func TestResumeReadsTheFlagsFirst(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/sessions/ses_b" {
			fmt.Fprint(w, `{"session_id":"ses_b","background":true}`)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()
	for _, fails := range []bool{false, true} {
		o := plainOpts()
		o.Client, o.Tools = client.New(srv.URL), "Bash"
		o.Keep = &Keeping{Read: func(_ context.Context, _ *client.Client, id string, own map[string]string) (map[string]string, error) {
			if id != "ses_b" || own["tools"] != "Bash" {
				t.Errorf("asked for %s with %v", id, own)
			}
			if fails {
				return nil, errors.New("cannot be read")
			}
			return map[string]string{"tools": "Read"}, nil
		}}
		m := newModel(o)
		msg, _ := m.resumeCommand("ses_b")().(resumedMsg)
		if fails != (msg.err != nil) || !fails && msg.flags["tools"] != "Read" {
			t.Errorf("%+v", msg)
		}
	}
}

// A reply in the hub goes on with the session's flags, or is not sent.
func TestHubKeepsTheSessionsFlags(t *testing.T) {
	var sent []map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/tasks") {
			var in struct{ Metadata map[string]string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			sent = append(sent, in.Metadata)
			fmt.Fprint(w, `{"task_id":"tsk_2"}`)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client, o.AllowedTools = client.New(srv.URL), []string{"Bash"}
	var fail error
	o.Keep = &Keeping{Read: func(context.Context, *client.Client, string, map[string]string) (map[string]string, error) {
		return map[string]string{"disallowed_tools": "Bash(touch *)"}, fail
	}}
	m := newModel(o)
	m.overlay = &overlayState{}
	reply := func() []any {
		return []any{m.replyToSession(hubSession{SessionID: "ses_b", AgentID: "agt_1"}, "go on")(),
			m.sendToAgent(subagentEntry{TaskID: "tsk_b", SessionID: "ses_b", AgentID: "agt_1", HubSession: true}, "go on")()}
	}
	reply()
	if len(sent) != 2 {
		t.Fatalf("sent %v", sent)
	}
	for _, meta := range sent {
		if meta["disallowed_tools"] != "Bash(touch *)" || meta["allowed_tools"] != "" || meta["project_dir"] == "" {
			t.Errorf("sent %v", meta)
		}
	}
	fail = errors.New("cannot be read")
	for _, msg := range reply() {
		if a, _ := msg.(agentActionMsg); a.err == nil {
			t.Errorf("%+v", msg)
		}
	}
	if len(sent) != 2 {
		t.Errorf("sent without its flags: %v", sent[2:])
	}
}
