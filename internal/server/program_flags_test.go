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
	b, _ := json.Marshal(map[string]any{"input": "go on", "session_id": to, "metadata": meta})
	req := httptest.NewRequest("POST", "/v1/agents/agt_w/tasks", bytes.NewReader(b))
	if by != "person" {
		req.Header.Set(core.ProgramHeader, "1")
		req = req.WithContext(context.WithValue(req.Context(), speakerKey{}, speaker{session: by, why: fromCommand}))
	}
	rec := httptest.NewRecorder()
	f.s.Handler().ServeHTTP(rec, req)
	var out promptAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return out, waitTask(t, f.s, out.TaskID)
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
		"settings": `{"permissions":{"allow":["Bash(touch *)"],"deny":["Bash(rm *)"],"defaultMode":"bypassPermissions"},"maxOutputTokens":9000}`}
	keeps := func(k *core.Task) bool { return k.Metadata["allowed_tools"] != "" }

	home := t.TempDir()
	_, mine := promptsAs(t, f, "person", f.sess.ID, map[string]string{"project_dir": home, "disallowed_tools": "WebSearch"})
	if mine.Metadata["disallowed_tools"] != "WebSearch" {
		t.Fatalf("the person's: %v", mine.Metadata)
	}
	for _, by := range []string{"ses_other", "", f.sess.ID} {
		out, k := promptsAs(t, f, by, f.sess.ID, given)
		md := k.Metadata
		for _, key := range []string{"allowed_tools", "add_dirs", "skill_allows", "mcp_config", "permission_prompt_tool"} {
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
		for _, name := range []string{"--allowedTools", "--add-dir", "--mcp-config", "--permission-prompt-tool", "--settings permissions.allow", "--settings permissions.defaultMode", "skill_allows"} {
			if !slices.Contains(out.LeftOut, name) {
				t.Errorf("by %q: %s is not among what was left out: %q", by, name, out.LeftOut)
			}
		}
		if slices.Contains(out.LeftOut, "--disallowedTools") || slices.Contains(out.LeftOut, "--tools") {
			t.Errorf("by %q: %q", by, out.LeftOut)
		}
	}

	// The person, and a program in the conversation that it began, keep theirs.
	if out, k := promptsAs(t, f, "person", f.sess.ID, given); !keeps(k) || len(out.LeftOut) > 0 {
		t.Errorf("the person: %q %v", out.LeftOut, k.Metadata)
	}
	for _, by := range []string{"ses_other", ""} {
		begun, k := promptsAs(t, f, by, "", given)
		if !keeps(k) || len(begun.LeftOut) > 0 {
			t.Errorf("by %q, the first prompt: %q %v", by, begun.LeftOut, k.Metadata)
		}
		if out, k := promptsAs(t, f, by, k.SessionID, given); !keeps(k) || len(out.LeftOut) > 0 {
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
		HookEvents: true, NoThinking: true, RefusePrompts: true, Tools: "Read", FallbackModel: "m", AppendSystemPrompt: "x", DisallowedTools: []string{"Bash"}})
	// What a terminal adds.
	for _, k := range []string{core.MetaTitle, InteractiveKey, runtime.PlanBesideKey, runtime.PlanAskedKey, runtime.WorkflowKeywordKey, core.MetaFileMentions, core.MetaNamedFiles, core.MetaPastedImages} {
		meta[k] = ""
	}
	meta[core.MetaTitle], meta[InteractiveKey], meta[runtime.PlanBesideKey] = "true", "true", "true"
	if out, _ := promptsAs(t, f, "ses_other", f.sess.ID, meta); len(out.LeftOut) > 0 {
		t.Errorf("%q", out.LeftOut)
	}
}
