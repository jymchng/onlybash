package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
)

// Card #404: in a session, instruction files are told once when it starts, a
// compaction afterwards, and the input has the session's folder.
func TestInstructionsLoadedAndPostCompact(t *testing.T) {
	h := newHookHarness(t, append(texts(1), texts(5)...))
	log := filepath.Join(t.TempDir(), "log")
	h.write(filepath.Join(h.project, "CLAUDE.md"), "Be kind. @more.md")
	h.write(filepath.Join(h.project, "more.md"), "And brief.")
	h.write(config.SettingsPath(), `{"compactKeepTokens":1}`)
	entry := `[{"hooks":[{"type":"command","command":"cat >> '` + log + `'; echo >> '` + log + `'"}]}]`
	h.write(h.shared(), `{"hooks":{"InstructionsLoaded":`+entry+`,"PostCompact":`+entry+`}}`)
	h.approve()
	id := h.turn("", "one", nil).SessionID
	rows := func(n int) (out []map[string]any) {
		for deadline := time.Now().Add(10 * time.Second); len(out) < n && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			data, _ := os.ReadFile(log)
			out = nil
			for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				var row map[string]any
				if json.Unmarshal([]byte(line), &row) == nil {
					out = append(out, row)
				}
			}
		}
		return out
	}
	got := rows(2)
	if len(got) != 2 || got[0]["load_reason"] != "session_start" || got[0]["memory_type"] != "Project" || filepath.Base(got[0]["file_path"].(string)) != "CLAUDE.md" ||
		got[1]["load_reason"] != "include" || filepath.Base(got[1]["parent_file_path"].(string)) != "CLAUDE.md" {
		t.Fatalf("%v", got)
	}
	if dir, _ := got[0]["scratchpad_dir"].(string); !strings.Contains(dir, id) {
		t.Errorf("scratchpad %q", dir)
	}
	h.turn(id, "two", nil)
	if code, body := h.post(id, "compact", `{}`); code != 200 {
		t.Fatal(code, body)
	}
	got = rows(5)
	if len(got) == 5 && (got[3]["load_reason"] != "compact" || filepath.Base(got[3]["file_path"].(string)) != "CLAUDE.md" || got[4]["load_reason"] != "include") {
		t.Errorf("after the compaction: %v", got[3:])
	}
	if len(got) != 5 || got[2]["hook_event_name"] != "PostCompact" || got[2]["trigger"] != "manual" || got[2]["compact_summary"] == "" {
		t.Errorf("%v", got)
	}
}

// Nobody waits for InstructionsLoaded hooks, but none outlives the server.
func TestInstructionsLoadedEndsWithTheServer(t *testing.T) {
	h := newHookHarness(t, texts(1))
	h.write(filepath.Join(h.project, "AGENTS.md"), "Be brief.")
	late := filepath.Join(t.TempDir(), "late")
	h.write(h.shared(), `{"hooks":{"InstructionsLoaded":[{"hooks":[{"type":"command","command":"touch '`+late+`.began'; sleep 1; touch '`+late+`'"}]}]}}`)
	h.approve()
	h.turn("", "one", nil)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(late + ".began"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the hook did not run")
		}
	}
	_ = h.srv.Close()
	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(late); err == nil {
		t.Error("the hook went on after the server had stopped")
	}
}
