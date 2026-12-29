package store

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #501: a newer version was here, somebody went back to this one, worked on
// and saved. What the newer one wrote is still there when it comes back.
func TestFieldsOfANewerVersionAreKept(t *testing.T) {
	defer func(n int) { journalFrom = n }(journalFrom)
	for _, how := range []string{"whole", "journal", "killed, then folded"} {
		t.Run(how, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			path := filepath.Join(dir, "state.json")
			open := func() *Memory {
				t.Helper()
				m, err := OpenMemoryFileWithSessionLogs(path, filepath.Join(dir, "sessions"), 0)
				must(t, err)
				return m
			}
			journalFrom = 1 << 20
			m := open()
			must(t, m.CreateAgent(ctx, testAgent("agt_1")))
			for _, id := range []string{"ses_1", "ses_2"} {
				must(t, m.CreateSession(ctx, &core.Session{ID: id, AgentID: "agt_1", Status: core.SessionStopped, Resources: core.Resources{MaxTokens: 5}}))
			}
			must(t, m.CreateSchedule(ctx, &core.Schedule{ID: "sch_1", Status: core.ScheduleActive, Prompt: "look"}))
			must(t, m.Close())

			// The newer version.
			b, err := os.ReadFile(path)
			must(t, err)
			s := string(b)
			for from, to := range map[string]string{
				`"session_id":"ses_1",`:            `"session_id":"ses_1","colour":{"name":"teal"},`,
				`"id":"sch_1",`:                    `"id":"sch_1","quiet_hours":["22:00","07:00"],`,
				`"fields":"` + knownFields() + `"`: `"fields":"0123456789abcdef"`,
				`"max_tokens":5`:                   `"max_tokens":5,"gpu":2`,
				`"agents":[`:                       `"notebooks":[{"id":"nb_1"}],"agents":[`,
			} {
				if !strings.Contains(s, from) {
					t.Fatalf("no %s in %s", from, s)
				}
				s = strings.ReplaceAll(s, from, to)
			}
			must(t, os.WriteFile(path, []byte(s), 0o600))

			if how != "whole" {
				journalFrom = 1
			}
			for range 2 { // the second time the file is one of this version's
				m = open()
				change := func(title string, tokens int64) {
					t.Helper()
					ses, err := m.GetSession(ctx, "ses_1")
					must(t, err)
					ses.Title, ses.Resources.MaxTokens = title, tokens
					must(t, m.UpdateSession(ctx, ses, ses.Version))
				}
				change("changed by the older version", 6)
				must(t, m.Save()) // whole
				change("twice", 7)
				must(t, m.CreateSchedule(ctx, &core.Schedule{ID: "sch_" + time.Now().Format("150405.000000000"), Status: core.ScheduleActive, Prompt: "x"}))
				must(t, m.Save()) // to the journal, if there is one
				if how != "killed, then folded" {
					must(t, m.Close())
					continue
				}
				if folded, _, err := FoldJournal(path); err != nil || !folded {
					t.Fatalf("folded %v, %v", folded, err)
				}
			}
			b, err = os.ReadFile(path)
			must(t, err)
			if !bytes.HasPrefix(b, []byte(`{"version":1,`)) {
				t.Errorf("begins with %.40s", b)
			}
			var after struct {
				Notebooks json.RawMessage
				Sessions  []struct {
					ID        string `json:"session_id"`
					Title     string
					Colour    struct{ Name string }
					Resources struct {
						CPU int `json:"max_tokens"`
						GPU int
					}
				}
				Schedules []struct {
					ID    string
					Quiet []string `json:"quiet_hours"`
				}
			}
			must(t, json.Unmarshal(b, &after))
			if string(after.Notebooks) != `[{"id":"nb_1"}]` || len(after.Sessions) != 2 || len(after.Schedules) != 3 {
				t.Fatalf("%s", b)
			}
			for _, s := range after.Sessions {
				if s.Resources.GPU != 2 || (s.ID == "ses_1") != (s.Colour.Name == "teal" && s.Resources.CPU == 7 && strings.HasSuffix(s.Title, "twice")) {
					t.Errorf("%+v", s)
				}
			}
			for _, s := range after.Schedules {
				if (s.ID == "sch_1") != (len(s.Quiet) == 2) {
					t.Errorf("%+v", s)
				}
			}
		})
	}
}

// A file of an older or of the same version is not read a second time, and a
// deleted conversation takes its unknown fields along.
func TestUnknownFieldsOnlyFromOthers(t *testing.T) {
	line := `{"version":1,"sessions":[{"session_id":"ses_1","old":1}]}`
	for fields, want := range map[string]bool{"": false, knownFields(): false, knownFields() + "+": true, "another": true} {
		var s memorySnapshot
		must(t, json.Unmarshal([]byte(line), &s))
		s.findUnknown([]byte(line), fields)
		if got := s.unknown.tidy() != nil; got != want {
			t.Errorf("%q: %v", fields, got)
		}
	}
}
