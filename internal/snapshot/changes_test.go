package snapshot

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Card #483: what a command changed, not what was changed before it, and
// without a trace in the project's own repository.
func TestChangesOfACommand(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a.txt": "one\ntwo\nthree\n", "mine.txt": "x\n", "gone.txt": "bye\n", ".gitignore": "out/\n"})
	e.write("mine.txt", "changed before\n")
	ctx := context.Background()
	watch := func(do func()) *Changes {
		t.Helper()
		after := e.m.Watch(ctx, e.dir)
		if after == nil {
			t.Fatal("no snapshots here")
		}
		do()
		return after(ctx)
	}
	root, err := filepath.EvalSymlinks(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	names := func(paths []string) string {
		var out []string
		for _, p := range paths {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return strings.Join(out, " ")
	}
	c := watch(func() {
		e.write("a.txt", "one\n2\nthree\n")
		e.write("new.txt", "hello\n")
		e.write("out/x", "ignored")
		e.git("rm", "-qf", "gone.txt")
	})
	if names(c.Paths) != "a.txt gone.txt new.txt" || names(c.Created) != "new.txt" || names(c.Deleted) != "gone.txt" || c.More != 0 || c.Shared || c.Unavailable {
		t.Errorf("%+v", c)
	}
	if f := c.Files[0]; f.Name != "a.txt" || f.Added != 1 || f.Removed != 1 || !slices.Equal(f.Lines, []string{"@@ -1,3 +1,3 @@", " one", "-two", "+2", " three"}) {
		t.Errorf("%+v", f)
	}
	if !c.Files[1].Deleted || !c.Files[2].Created || c.Files[2].Added != 1 {
		t.Errorf("%+v", c.Files[1:])
	}
	if c = watch(func() {}); len(c.Paths) != 0 || c.Unavailable {
		t.Errorf("nothing changed: %+v", c)
	}
	if c = watch(func() {
		for _, n := range strings.Split("abcdefg", "") {
			e.write("many/"+n, n)
		}
	}); len(c.Paths) != 7 || len(c.Files) != 5 || c.More != 2 {
		t.Errorf("seven files: %+v", c)
	}
	// Two commands at once: either may have changed the file.
	one, two := e.m.Watch(ctx, e.dir), e.m.Watch(ctx, e.dir)
	e.write("a.txt", "both\n")
	if a, b := one(ctx), two(ctx); !a.Shared || !b.Shared || len(a.Paths) != 1 || len(b.Paths) != 1 {
		t.Errorf("%+v %+v", a, b)
	}
}

// In a large project a command does not wait for its snapshots again and again.
func TestSlowLooksPause(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a.txt": "one\n"})
	e.m.limits.Look = time.Nanosecond
	ctx := context.Background()
	if c := e.m.Watch(ctx, e.dir)(ctx); !c.Unavailable {
		t.Errorf("%+v", c)
	}
	e.m.limits.Look = time.Minute
	e.mu.Lock()
	n := len(e.gits)
	e.mu.Unlock()
	if c := e.m.Watch(ctx, e.dir)(ctx); !c.Unavailable {
		t.Errorf("no pause: %+v", c)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if slices.ContainsFunc(e.gits[n:], func(v string) bool { return v != "rev-parse" && v != "config" }) {
		t.Errorf("git ran: %v", e.gits[n:])
	}
	// The snapshots of turns go on.
	if e.m.store(storeKey(e.dir)).off != "" {
		t.Error("the project is off")
	}
}
