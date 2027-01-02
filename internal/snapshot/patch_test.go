package snapshot

import (
	"context"
	"strings"
	"testing"
)

// While a turn runs its patch, and the session's, has what the files are now.
func TestPatchWhileATurnRuns(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a.txt": "one\n"})
	patch := func(task string) *Patch {
		t.Helper()
		p, err := e.m.Patch(context.Background(), "ses_a", task)
		if err != nil {
			t.Fatalf("%q: %v", task, err)
		}
		return p
	}
	e.turn("ses_a", "tsk_1", func() {
		if p := patch(""); p.Text != "" || p.Behind {
			t.Errorf("before a change: %+v", p)
		}
		e.write("a.txt", "two\n")
		for _, task := range []string{"", "tsk_1"} {
			if p := patch(task); !strings.Contains(p.Text, "+two") || p.Behind || p.Root == "" {
				t.Errorf("%q in the first turn: %+v", task, p)
			}
		}
		e.write("a.txt", "one\n")
		if p := patch(""); p.Text != "" {
			t.Errorf("a change that was taken back: %+v", p)
		}
		e.write("a.txt", "two\n")
	})
	e.turn("ses_a", "tsk_2", func() {
		e.write("new.txt", "hello\n")
		if p := patch(""); !strings.Contains(p.Text, "+two") || !strings.Contains(p.Text, "+hello") {
			t.Errorf("in the second turn: %+v", p)
		}
		if p := patch("tsk_1"); strings.Contains(p.Text, "+hello") || !strings.Contains(p.Text, "+two") {
			t.Errorf("of the turn that is over: %+v", p)
		}
		// The files cannot be looked at: what is over, and that it is not all.
		e.m.limits.Look = 0
		if p := patch(""); !p.Behind || strings.Contains(p.Text, "+hello") || !strings.Contains(p.Text, "+two") {
			t.Errorf("without a look: %+v", p)
		}
		if _, err := e.m.Patch(context.Background(), "ses_a", "tsk_2"); err == nil || !strings.Contains(err.Error(), "while the turn runs") {
			t.Errorf("without a look, of the turn: %v", err)
		}
	})
	if p := patch(""); p.Behind || !strings.Contains(p.Text, "+hello") {
		t.Errorf("when all are over: %+v", p)
	}
}

func TestPatchOfATurnAndTheSession(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a.txt": "one\n", "mine.txt": "x\n"})
	e.write("mine.txt", "changed before\n")
	patch := func(task string) string {
		t.Helper()
		p, err := e.m.Patch(context.Background(), "ses_a", task)
		if err != nil || p.Cut {
			t.Fatalf("%q: %+v, %v", task, p, err)
		}
		return p.Text
	}
	if _, err := e.m.Patch(context.Background(), "ses_a", ""); err == nil {
		t.Error("a session without turns has a patch")
	}
	e.turn("ses_a", "tsk_1", func() { e.write("a.txt", "two\n") })
	e.turn("ses_a", "tsk_2", func() { e.write("new.txt", "hello\n"); e.git("add", "-A"); e.git("commit", "-qm", "all") })
	e.turn("ses_a", "tsk_3", nil)
	for _, c := range []struct {
		task       string
		has, lacks []string
	}{
		{"tsk_1", []string{"--- a/a.txt", "-one", "+two"}, []string{"new.txt", "mine.txt"}},
		{"tsk_2", []string{"+++ b/new.txt", "+hello"}, []string{"a.txt", "mine.txt"}},
		// Also what was committed meanwhile, not what was there before.
		{"", []string{"+two", "+hello"}, []string{"mine.txt"}},
	} {
		got := patch(c.task)
		for _, w := range c.has {
			if !strings.Contains(got, w) {
				t.Errorf("%q lacks %q:\n%s", c.task, w, got)
			}
		}
		for _, w := range c.lacks {
			if strings.Contains(got, w) {
				t.Errorf("%q has %q:\n%s", c.task, w, got)
			}
		}
	}
	if got := patch("tsk_3"); got != "" {
		t.Errorf("a turn that changed nothing: %s", got)
	}
	e.turn("ses_a", "tsk_4", func() {
		e.write("big1.txt", strings.Repeat("some text\n", patchLimit/20))
		e.write("big2.txt", strings.Repeat("some text\n", patchLimit/10))
	})
	p, err := e.m.Patch(context.Background(), "ses_a", "tsk_4")
	if err != nil || !p.Cut || !strings.Contains(p.Text, "big1.txt") || strings.Contains(p.Text, "big2.txt") {
		t.Errorf("a patch that is too long: %+v, %v", p, err)
	}
	e.turn("ses_a", "tsk_5", func() { e.write("a b.bin", "\x00\x01\x02"); e.write("a.txt", "text\n") })
	if p, err := e.m.Patch(context.Background(), "ses_a", "tsk_5"); err != nil || len(p.Sizes) != 1 || p.Sizes["a b.bin"] != 3 {
		t.Errorf("the size of a binary file: %+v, %v", p, err)
	}
}
