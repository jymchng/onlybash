package runtime_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// Card #483: a command's changes go to the person and to PostToolUse hooks,
// not to the model, and only where they are wanted.
func TestChangesOfACommand(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		name, cmd string
		mode      core.PermissionMode
		on        *bool
		looks     int
		want      string // bashEditDiff
	}{
		{"bypass", "make", core.PermBypass, nil, 1, `{"changedFiles":["/w/a.go","/w/n"],"createdFiles":["/w/n"],"files":[{"filePath":"/w/a.go","hunks":[{"lines":[" x","-old","+new"],"newLines":2,"newStart":1,"oldLines":2,"oldStart":1},{"lines":["--- not a header"],"newLines":0,"newStart":8,"oldLines":1,"oldStart":9}]}],"moreFiles":1}`},
		{"turned off", "make", core.PermBypass, &no, 0, ""},
		{"accept edits", "touch a", core.PermAcceptEdits, nil, 0, ""},
		{"accept edits, turned on", "touch a", core.PermAcceptEdits, &yes, 1, "changedFiles"},
		{"only reads", "ls", core.PermBypass, &yes, 0, ""},
		{"moves the tree", "cd x && git -C . stash pop", core.PermBypass, &yes, 0, `{"skipped":true}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			looks := 0
			h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PostToolUse: says(hooks.Outcome{})}}
			result, tr := bashRun(t, c.cmd, h, func(cfg *runtime.Config) {
				cfg.Execution.PermissionMode, cfg.BashEditDiff = c.mode, c.on
				cfg.FileChanges = func(context.Context, string) func(context.Context) *snapshot.Changes {
					looks++
					return func(context.Context) *snapshot.Changes {
						return &snapshot.Changes{Paths: []string{"/w/a.go", "/w/n"}, Created: []string{"/w/n"}, More: 1, Files: []snapshot.FileChange{
							{Path: "/w/a.go", Name: "a.go", Added: 1, Removed: 2, Lines: []string{"@@ -1,2 +1,2 @@", " x", "-old", "+new", "@@ -9 +8,0 @@", "--- not a header"}}}}
					}
				}
			})
			if looks != c.looks || len(h.reqs) != 1 {
				t.Fatalf("%d looks, %d hooks: %s", looks, len(h.reqs), result)
			}
			diff := ""
			response, _ := h.reqs[0].Response.(map[string]any)
			if d, ok := response["bashEditDiff"]; ok {
				b, _ := json.Marshal(d)
				diff = string(b)
			}
			if !strings.Contains(diff, c.want) || (c.want == "") != (diff == "") {
				t.Errorf("hook: %s\nwant %s", diff, c.want)
			}
			if strings.Contains(result, "a.go") || strings.Contains(result, "bashEditDiff") {
				t.Errorf("the model got it: %s", result)
			}
			var shown *runtime.FileChanges
			tr.eventsM.Lock()
			for _, ev := range tr.events {
				if ev.Type == "tool.end" {
					shown, _ = ev.Data["changes"].(*runtime.FileChanges)
				}
			}
			tr.eventsM.Unlock()
			if (shown != nil) != (c.looks > 0) || shown != nil && (shown.Files[0].Path != "a.go" || shown.More != 1 || len(shown.Files[0].Lines) != 6) {
				t.Errorf("the person sees %+v", shown)
			}
			kept := runtime.NewTranscript(tr.cfg.TranscriptPath)
			if err := kept.Load(); err != nil {
				t.Fatal(err)
			}
			for _, en := range kept.Entries() {
				if en.Role == "tool" && (en.Changes != nil) != (c.looks > 0) {
					t.Errorf("kept %+v", en.Changes)
				}
			}
		})
	}
}
