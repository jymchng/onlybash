package runtime_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// Card #483: the names of the last five files that changed stand after a
// summary, whatever program changed them, and go on through the next one.
func TestChangedFilesStandAfterASummary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	began := time.Now().Add(-time.Hour)
	write := func(name string, after time.Duration) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, began.Add(after), began.Add(after)); err != nil {
			t.Fatal(err)
		}
	}
	write("old.go", -time.Hour) // only read
	write("one.go", 1*time.Minute)
	write("two.go", 2*time.Minute)
	write("sub/three.go", 3*time.Minute)
	write("by script.txt", 4*time.Minute)
	write("four.go", 9*time.Minute)
	write("sub/five.go", 5*time.Minute)
	write("six.go", 6*time.Minute)
	write("unnamed.go", 7*time.Minute)
	write(".git/index", 8*time.Minute)
	entries := []runtime.TranscriptEntry{
		{Role: model.RoleUser, Content: strings.Repeat("long question ", 4000), Timestamp: began},
		callOf("a", "bash", map[string]any{"command": "cat old.go; sed -i s/a/b/ one.go two.go && cat .git/index"}),
		callOf("b", "bash", map[string]any{"command": "cd sub && python3 - <<'E'\nopen('three.go','w').write('x')\nopen(\"five.go\",'w')\nE"}),
		callOf("c", "bash", map[string]any{"command": "cp x four.go\ntouch " + filepath.ToSlash(filepath.Join(dir, "six.go")) + " gone.go"}),
		{Role: model.RoleAssistant, Content: "done"},
	}
	opts := runtime.CompactOptions{Trigger: runtime.CompactManual, Folder: dir}
	tr, _, err := compactWith(t, entries, opts, summaryReply)
	if err != nil {
		t.Fatal(err)
	}
	const names = "\n- two.go\n- sub/three.go\n- sub/five.go\n- six.go\n- four.go"
	got := tr.Entries()[0].Content
	if !strings.HasSuffix(got, names) || strings.Contains(got, "one.go") {
		t.Fatalf("after the first summary:\n%s", got[max(0, len(got)-500):])
	}

	write("two.go", 20*time.Minute) // by nobody whom the second part of the conversation names
	if err := os.Remove(filepath.Join(dir, "six.go")); err != nil {
		t.Fatal(err)
	}
	again := append(tr.Entries(), entries[0], runtime.TranscriptEntry{Role: model.RoleAssistant, Content: "yes"})
	tr, asked, err := compactWith(t, again, opts, summaryReply)
	if err != nil {
		t.Fatal(err)
	}
	if got = tr.Entries()[0].Content; !strings.HasSuffix(got, "\n- sub/three.go\n- sub/five.go\n- four.go\n- two.go") {
		t.Errorf("after the second summary:\n%s", got[max(0, len(got)-500):])
	}
	if strings.Contains(asked[0].Messages[0].Content, "- four.go") {
		t.Error("the summarizer reads the names, which are said anew")
	}
}

// Card #483: each round of summary and refill is paid for, so the third in a
// row ends the turn and says what to do.
func TestCompactionThatRefillsStops(t *testing.T) {
	t.Parallel()
	// The context is full after every nth request.
	refill := func(every int) (*testRun, int, error) {
		run := newTestRun(t)
		for range 20 {
			run.exec.results = append(run.exec.results, &sandbox.ExecResult{Stdout: strings.Repeat("a long line of a log\n", 3000)})
		}
		run.cfg.AutoCompactTokens = 5000
		summaries, n := 0, 0
		run.cfg.Provider = providerFunc(func(_ context.Context, req model.Request) (*model.Response, error) {
			if len(req.Tools) == 0 {
				summaries++
				return textTurn(summaryReply, model.Usage{InputTokens: 10, OutputTokens: 10}), nil
			}
			if n++; n > 20 {
				return textTurn("done", model.Usage{}), nil
			}
			r := toolTurn(call(fmt.Sprint("c", n), "bash", map[string]any{"command": "cat big.log"}))
			r.Usage = model.Usage{InputTokens: 100, OutputTokens: 10}
			if n%every == 0 {
				r.Usage.InputTokens = 6000
			}
			return r, nil
		})
		_, err := run.engine.Run(context.Background(), run.cfg)
		return run, summaries, err
	}
	if _, summaries, err := refill(4); err != nil || summaries != 5 {
		t.Errorf("a long turn: %d summaries, %v", summaries, err)
	}
	run, summaries, err := refill(1)
	if err == nil || summaries != 3 {
		t.Fatalf("%d summaries, %v", summaries, err)
	}
	for _, want := range []string{"summarised 3 times in a row", `the output of "cat big.log"`, "/compact", "/clear", "/autocompact"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is not in: %v", want, err)
		}
	}
	if run.eventOfType("task.failed") == nil {
		t.Error("no task.failed")
	}
}
