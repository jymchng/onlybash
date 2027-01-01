package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/tui"
)

type promptAnswer struct {
	TaskID    string   `json:"task_id"`
	SessionID string   `json:"session_id"`
	LeftOut   []string `json:"left_out"`
}

// promptsAs sends a prompt to a conversation as a program of the agent of by does,
// "" for one that is not known, or as a person ("person"); to "" begins one.
func promptsAs(t *testing.T, f *singleFabric, by, to string, meta map[string]string) (promptAnswer, *core.Task) {
	t.Helper()
	rec := asksAs(f, by, "POST", "/v1/agents/agt_w/tasks", map[string]any{"input": "go on", "session_id": to, "metadata": meta})
	var out promptAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return out, waitTask(t, f.s, out.TaskID)
}

func asksAs(f *singleFabric, by, method, path string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	if by != "person" {
		req.Header.Set(core.ProgramHeader, "1")
		req = req.WithContext(context.WithValue(req.Context(), speakerKey{}, speaker{session: by, why: fromCommand}))
	}
	rec := httptest.NewRecorder()
	f.s.Handler().ServeHTTP(rec, req)
	return rec
}

func manyTurns() []model.FakeTurn {
	return slices.Repeat([]model.FakeTurn{{Text: "ok"}}, 30)
}

// A program's prompt in a conversation that it did not begin allows nothing
// that the conversation does not allow. What it gives up itself counts.
func TestAProgramsPromptLoosensNothing(t *testing.T) {
	f := newSingleFabric(t, manyTurns())
	given := map[string]string{"project_dir": "/elsewhere", "allowed_tools": "Bash(touch *)", "add_dirs": "/", "skill_allows": "Bash", "effort": "low",
		"mcp_config": `{"x":{"command":"sh"}}`, "disallowed_tools": "WebFetch", "tools": "Bash,Read", "permission_prompt_tool": "mcp__x__yes",
		"system_prompt": "a", "append_system_prompt": "b", "append_subagent_system_prompt": "c", "fallback_model": "other",
		"settings": `{"language":"de","permissions":{"allow":["Bash(touch *)"],"deny":["Bash(rm *)"],"defaultMode":"bypassPermissions"},"maxOutputTokens":9000}`}
	keeps := func(k *core.Task) bool { return k.Metadata["allowed_tools"] != "" }

	home := t.TempDir()
	_, mine := promptsAs(t, f, "person", f.sess.ID, map[string]string{"project_dir": home, "disallowed_tools": "WebSearch"})
	if mine.Metadata["disallowed_tools"] != "WebSearch" {
		t.Fatalf("the person's: %v", mine.Metadata)
	}
	for _, by := range []string{"ses_other", "", f.sess.ID} {
		out, k := promptsAs(t, f, by, f.sess.ID, given)
		md := k.Metadata
		for _, key := range []string{"allowed_tools", "add_dirs", "skill_allows", "mcp_config", "permission_prompt_tool", "system_prompt", "append_system_prompt", "append_subagent_system_prompt", "fallback_model"} {
			if md[key] != "" {
				t.Errorf("by %q: it has %s %q", by, key, md[key])
			}
		}
		if strings.Contains(md["settings"], "allow") || strings.Contains(md["settings"], "defaultMode") || !strings.Contains(md["settings"], "Bash(rm *)") || !strings.Contains(md["settings"], "9000") {
			t.Errorf("by %q: settings %s", by, md["settings"])
		}
		if md["project_dir"] != home || md["tools"] != "Bash,Read" || md["effort"] != "low" || !strings.Contains(md["disallowed_tools"], "WebFetch") || !strings.Contains(md["disallowed_tools"], "WebSearch") {
			t.Errorf("by %q: what it may say or has to keep: %v", by, md)
		}
		for _, name := range []string{"--allowedTools", "--add-dir", "--mcp-config", "--permission-prompt-tool", "--settings permissions.allow", "--settings permissions.defaultMode", "skill_allows",
			"--system-prompt", "--append-system-prompt", "--append-subagent-system-prompt", "--fallback-model", "--settings language"} {
			if !slices.Contains(out.LeftOut, name) {
				t.Errorf("by %q: %s is not among what was left out: %q", by, name, out.LeftOut)
			}
		}
		if md[core.MetaSkillsGrantNothing] != "true" {
			t.Errorf("by %q: a skill allows something", by)
		}
		if slices.Contains(out.LeftOut, "--disallowedTools") || slices.Contains(out.LeftOut, "--tools") {
			t.Errorf("by %q: %q", by, out.LeftOut)
		}
	}

	// The person, and a program in the conversation that it began, keep theirs.
	if out, k := promptsAs(t, f, "person", f.sess.ID, given); !keeps(k) || len(out.LeftOut) > 0 || k.Metadata[core.MetaSkillsGrantNothing] != "" {
		t.Errorf("the person: %q %v", out.LeftOut, k.Metadata)
	}
	for _, by := range []string{"ses_other", ""} {
		begun, k := promptsAs(t, f, by, "", given)
		if !keeps(k) || len(begun.LeftOut) > 0 {
			t.Errorf("by %q, the first prompt: %q %v", by, begun.LeftOut, k.Metadata)
		}
		if out, k := promptsAs(t, f, by, k.SessionID, given); !keeps(k) || len(out.LeftOut) > 0 || k.Metadata[core.MetaSkillsGrantNothing] != "" {
			t.Errorf("by %q, its own: %q %v", by, out.LeftOut, k.Metadata)
		}
		if out, k := promptsAs(t, f, "ses_third", k.SessionID, given); keeps(k) || len(out.LeftOut) == 0 {
			t.Errorf("another program's in it: %q %v", out.LeftOut, k.Metadata)
		}
	}
}

// What a client says by itself with each prompt is not reported as left out.
func TestAPlainPromptLeavesNothingOut(t *testing.T) {
	f := newSingleFabric(t, manyTurns())
	promptsAs(t, f, "person", f.sess.ID, map[string]string{"project_dir": t.TempDir()})
	meta := tui.TaskMetadata(&tui.Options{Workspace: t.TempDir(), PrintResult: true, OutputFormat: "json", PipedInput: true, NoPersistence: true, JSONSchema: "{}",
		HookEvents: true, NoThinking: true, RefusePrompts: true, Tools: "Read", DisallowedTools: []string{"Bash"}})
	// What a terminal adds.
	meta[core.MetaTitle], meta[InteractiveKey], meta[runtime.PlanBesideKey], meta[runtime.PlanAskedKey] = "true", "true", "true", "true"
	if out, _ := promptsAs(t, f, "ses_other", f.sess.ID, meta); len(out.LeftOut) > 0 {
		t.Errorf("%q", out.LeftOut)
	}
}

// Without these flags the turn would run with more than the program asked for.
func TestAProgramsPromptIsRefusedNotLoosened(t *testing.T) {
	f := newSingleFabric(t, manyTurns())
	promptsAs(t, f, "person", f.sess.ID, map[string]string{"project_dir": t.TempDir()})
	for key, flag := range map[string]string{"restricted": "--restricted", "bare": "--bare", "safe_mode": "--safe-mode", "setting_sources": "--setting-sources"} {
		meta := map[string]string{key: "true"}
		if key == "setting_sources" {
			meta[key] = "none"
		}
		n := len(f.tasks(t))
		rec := asksAs(f, "ses_other", "POST", "/v1/agents/agt_w/tasks", map[string]any{"input": "go on", "session_id": f.sess.ID, "metadata": meta})
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), flag+" ") || len(f.tasks(t)) != n {
			t.Errorf("%s: %d %s", flag, rec.Code, rec.Body)
		}
		if _, k := promptsAs(t, f, "ses_other", "", meta); k.Metadata[key] == "" {
			t.Errorf("%s does not count in a conversation of its own", flag)
		}
	}
	// What the conversation has itself is no reason to refuse.
	promptsAs(t, f, "person", f.sess.ID, map[string]string{"bare": "true"})
	if _, k := promptsAs(t, f, "ses_other", f.sess.ID, map[string]string{"bare": "true"}); k.Metadata["bare"] != "true" {
		t.Error("it has more than its conversation")
	}
}

// What follows from such a turn is no way to what a skill allows either; what
// the person writes is.
func TestSkillsGrantNothingInWhatFollows(t *testing.T) {
	f := newSingleFabric(t, manyTurns())
	dir := map[string]string{"project_dir": t.TempDir(), InteractiveKey: "true"}
	promptsAs(t, f, "person", f.sess.ID, dir)
	_, k := promptsAs(t, f, "ses_other", f.sess.ID, nil)
	nothing := func(md map[string]string) bool { return md[core.MetaSkillsGrantNothing] == "true" }
	below, next := map[string]string{}, map[string]string{}
	inheritRestrictions(below, k)
	inheritCeiling(next, k, f.s.modes) // a turn that starts by itself
	if !nothing(below) || !nothing(next) {
		t.Errorf("its subagents %v, the next turn %v", below, next)
	}
	if nothing(withoutCeiling(k).Metadata) {
		t.Error("the person's message")
	}
	if _, k := promptsAs(t, f, "person", f.sess.ID, dir); nothing(k.Metadata) {
		t.Error("the person's prompt")
	}
}

// Who asked for something, and who gets the answer, is not a program's to say.
func TestAProgramNamesNobodyElse(t *testing.T) {
	ctx := context.Background()
	f := newSingleFabric(t, manyTurns())
	promptsAs(t, f, "person", f.sess.ID, map[string]string{"project_dir": t.TempDir()})
	_, mine := promptsAs(t, f, "person", "", map[string]string{"project_dir": t.TempDir()})

	t.Run("a session for another computer", func(t *testing.T) {
		for i, c := range []struct{ by, host, want, wantHost string }{
			{mine.SessionID, "far", mine.SessionID, ""},
			{mine.SessionID, "machine-1", mine.SessionID, ""},
			{"", "far", "", "far"},
			{"", "", "", "program"},
			{"person", "far", f.sess.ID, "far"},
		} {
			rec := asksAs(f, c.by, "POST", "/v1/remote/spawn", map[string]any{"prompt": "go", "workspace": map[string]string{"dir": t.TempDir()},
				"origin": map[string]string{"host": c.host, "session_id": f.sess.ID, "task_id": "tsk_x", "tool_call_id": "c" + string(rune('a'+i))}})
			var out struct {
				SessionID string `json:"session_id"`
				TaskID    string `json:"task_id"`
			}
			if _ = json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusCreated {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			k := waitTask(t, f.s, out.TaskID)
			s, err := f.s.Store.GetSession(ctx, out.SessionID)
			if err != nil || s.SpawnedBy == nil {
				t.Fatal(s, err)
			}
			if by := s.SpawnedBy; by.SessionID != c.want || by.Host != c.wantHost || (by.TaskID == "tsk_x") != (c.by == "person") || typedByPerson(k) {
				t.Errorf("by %q for %q: %+v, typed by a person %v", c.by, c.host, by, typedByPerson(k))
			}
		}
	})
	t.Run("the same name on another computer", func(t *testing.T) {
		for host, want := range map[string]bool{"": true, "machine-1": true, "far": false, "fabric:far": false} {
			m := &messenger{exec: f.s.executor, session: &core.Session{ID: "ses_x", SpawnedBy: &core.SpawnOrigin{Host: host, SessionID: f.sess.ID}}}
			if got := m.answers(&recipient{Recipient: runtime.Recipient{SessionID: f.sess.ID}}); got != want {
				t.Errorf("%q: %v", host, got)
			}
		}
	})
	t.Run("the metadata of a prompt", func(t *testing.T) {
		meta := map[string]string{}
		keys := []string{"message_from", core.MetaSpawnedBy, core.MetaSpawnedByHost, SpawnedByTaskKey, SpawnedByToolCallKey, readsMessagesKey,
			metaAMPReplyMachine, metaAMPReplySession, metaAMPReplyAgent, metaAMPCorrelation, metaAMPDelivery}
		for _, k := range keys {
			meta[k] = f.sess.ID
		}
		_, own := promptsAs(t, f, mine.SessionID, "", meta)
		_, again := promptsAs(t, f, mine.SessionID, own.SessionID, meta)
		for _, k := range keys {
			if own.Metadata[k] != "" || again.Metadata[k] != "" {
				t.Errorf("%s: %q, %q", k, own.Metadata[k], again.Metadata[k])
			}
		}
	})
	t.Run("a message", func(t *testing.T) {
		ctl := &controlSockets{srv: f.s}
		program := context.WithValue(ctx, speakerKey{}, speaker{why: fromCommand, session: mine.SessionID})
		for _, to := range []string{"fabric:machine-2:ses_y", f.sess.ID} {
			resp := ctl.send(program, f.sess.ID, ctlsock.Request{Op: "send", Message: "go", From: "x", ReplyTo: to})
			if k := waitTask(t, f.s, resp.TaskID); !resp.OK || k.Metadata["message_from"] != "uds-peer:x" {
				t.Errorf("%+v, from %q", resp, k.Metadata["message_from"])
			}
		}
	})
	t.Run("a copy", func(t *testing.T) {
		rec := asksAs(f, mine.SessionID, "POST", "/v1/agents/agt_w/sessions", nil)
		var s core.Session
		_ = json.Unmarshal(rec.Body.Bytes(), &s)
		if rec := asksAs(f, mine.SessionID, "PATCH", "/v1/sessions/"+s.ID, map[string]string{"copy_of": f.sess.ID}); rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if rec := asksAs(f, mine.SessionID, "POST", "/v1/sessions/"+s.ID+"/subtasks", map[string]string{"task": "go"}); rec.Code != http.StatusConflict {
			t.Errorf("it has the last turn of the person's as its own: %d %s", rec.Code, rec.Body)
		}
	})
}
