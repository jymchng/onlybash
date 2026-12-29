package goalflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/workflow"
)

// S64-8: a run without checks gives the prompts, tool results, events and
// snapshots it gave before checks existed. The golden file was written by
// this test at the commit before PRD-064 (UPDATE_GOLDEN=1).
func TestRunWithoutChecksIsUnchanged(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{SkipClarify: true})
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	f.clock = func() time.Time { return at }
	var b strings.Builder
	var prev *Context
	f.SetPersist(func(raw json.RawMessage) error {
		c, err := Decode(raw)
		if err != nil {
			return err
		}
		for _, ev := range Diff(prev, c) {
			d, _ := json.Marshal(ev.Data)
			fmt.Fprintf(&b, "event %s %s\n", ev.Type, d)
		}
		prev = c
		return nil
	})
	do := func(name string, args map[string]any) {
		s := spec(t, f)
		fmt.Fprintf(&b, "input %q\n", s.Input)
		d, isErr := call(t, tool(t, s.Tools, name), args)
		raw, _ := json.Marshal(d)
		fmt.Fprintf(&b, "%s %v %s\n", name, isErr, raw)
		if name == "append_goal" {
			return
		}
		v, err := f.After(completed("t"))
		fmt.Fprintf(&b, "verdict {Done:%v Fail:%s Pause:%s Ask:%+v} %v\n", v.Done, v.Fail, v.Pause, v.Ask, err)
	}
	impl := map[string]any{"summary": "did it", "files": []string{"a.go"}}
	do("finalize_goals", map[string]any{"goals": []any{"first", map[string]any{"text": "second"}, "third"}})
	do("append_goal", map[string]any{"goal": "fourth"})
	do("goal_implemented", impl)
	do("verify_goal", map[string]any{"satisfied": true})
	do("verify_goal", map[string]any{"satisfied": false, "evidence": "it fails"})
	do("goal_implemented", impl)
	do("verify_goal", map[string]any{"satisfied": true, "evidence": "it works"})
	do("skip_goal", map[string]any{"goal_id": "gol_002", "reason": "not needed"})
	do("goal_implemented", impl)
	do("verify_goal", map[string]any{"satisfied": true, "evidence": "ok"})
	do("goal_implemented", impl)
	do("verify_goal", map[string]any{"satisfied": true, "evidence": "ok"})
	do("complete_workflow", impl)
	snap, _ := f.Snapshot()
	fmt.Fprintf(&b, "snapshot %s\n", snap)

	path := filepath.Join("testdata", "no_checks.golden")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		got, old := strings.Split(b.String(), "\n"), strings.Split(string(want), "\n")
		for i := range got {
			if i >= len(old) || got[i] != old[i] {
				t.Fatalf("line %d:\n got %s\nwant %s", i+1, got[i], old[min(i, len(old)-1)])
			}
		}
		t.Fatal("the golden file has more lines")
	}
}
