package crash

import (
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func TestPanicLogHoldsNoPrivateText(t *testing.T) {
	l := &Log{Dir: filepath.Join(t.TempDir(), "crashes"), Version: "v1"}
	path := ""
	func() {
		defer func() { path = l.Panic("a turn", recover(), debug.Stack()) }()
		panic(errors.New("sk-fake-key in my prompt"))
	}()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(s, "sk-fake") || !strings.Contains(s, "crash_test.go:") || !strings.Contains(s, "*errors.errorString") {
		t.Fatalf("log:\n%s", s)
	}
	for range Keep + 3 {
		l.Write("x", "y", "z")
	}
	if all, _ := filepath.Glob(filepath.Join(l.Dir, "*")); len(all) != Keep {
		t.Fatalf("%d logs kept", len(all))
	}
	if got := (*Log)(nil).Panic("x", 1, nil); got != "" {
		t.Fatal(got)
	}
}

func TestCleanKeepsOnlyWhatGoWrote(t *testing.T) {
	stack := "\ngoroutine 7 [running]:\nmain.f({0xc000, 0x5})\n\t/src/a.go:12 +0x1d\ncreated by main.g in goroutine 1\n\t/src/a.go:3 +0x2\n"
	for _, c := range []struct{ raw, reason string }{
		{"panic: my prompt\nsecond line sk-fake\n" + stack, "panic (its text is left out: it could be private)"},
		{"panic: runtime error: index out of range [3] with length 3\n" + stack, "runtime error: index out of range [3] with length 3"},
		{"fatal error: concurrent map writes\n" + stack, "fatal error: concurrent map writes"},
	} {
		reason, got, ok := Clean("noise sk-fake\n" + c.raw + "sk-fake my prompt\n")
		if !ok || reason != c.reason {
			t.Errorf("reason %q, want %q", reason, c.reason)
		}
		if strings.Contains(got, "prompt") || strings.Contains(got, "sk-fake") || !strings.Contains(got, "/src/a.go:12") {
			t.Errorf("stack:\n%s", got)
		}
	}
	if _, _, ok := Clean("only noise\n"); ok {
		t.Error("noise is a crash")
	}
}
