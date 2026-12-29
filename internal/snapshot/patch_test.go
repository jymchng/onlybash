package snapshot

import (
	"context"
	"strings"
	"testing"
)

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
