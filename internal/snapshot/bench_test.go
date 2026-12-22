package snapshot

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// BenchmarkSnapshot50k measures PRD-059 §6 on a generated git project of
// 50,000 files of about 6 KB. The tree is made below TMPDIR and removed.
//
//	TMPDIR=/some/disk go test ./internal/snapshot -run '^$' -bench 50k -benchtime 5x
func BenchmarkSnapshot50k(b *testing.B) {
	home := b.TempDir()
	b.Setenv("HOME", home)
	b.Setenv("XDG_CONFIG_HOME", home)
	b.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	b.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir, data := b.TempDir(), b.TempDir()
	name := func(i int) string { return filepath.Join(dir, fmt.Sprintf("d%02d/s%02d/f%d.txt", i%50, i/50%50, i)) }
	write := func(i int, tag string) {
		p := name(i)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Repeat(fmt.Sprintf("%s line of file %d\n", tag, i), 250)), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	for i := range 50_000 {
		write(i, "first")
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "gc.auto=0"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			b.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "init")
	m := New(data, DefaultLimits(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := os.MkdirAll(filepath.Join(data, "sessions", "ses_a"), 0o755); err != nil {
		b.Fatal(err)
	}
	ctx, n := context.Background(), 0
	turn := func(edit func()) (before, after time.Duration, id string) {
		n++
		id = fmt.Sprint("tsk_", n)
		t0 := time.Now()
		t := m.Begin(ctx, "ses_a", id, dir, true)
		before = time.Since(t0)
		if edit != nil {
			edit()
		}
		t0 = time.Now()
		m.End(ctx, t)
		after = time.Since(t0)
		recs, _, err := m.Records("ses_a")
		if err != nil || recs[len(recs)-1].Error != "" {
			b.Fatalf("%v %+v", err, recs[len(recs)-1])
		}
		return before, after, id
	}
	first, _, _ := turn(nil)
	stores, _ := filepath.Glob(filepath.Join(data, "snapshots", "*.git"))
	size, _ := usage(stores[0])
	b.Logf("first snapshot %v, store %d KB", first, size>>10)
	for _, c := range []int{100, 1000} {
		_, after, id := turn(func() {
			for i := range c {
				write(i*7, fmt.Sprint("edit ", c))
			}
		})
		t0 := time.Now()
		res, err := m.Restore(ctx, Request{Session: "ses_a", TaskID: id})
		if err != nil || len(res.Restored) != c || len(res.Failed) > 0 {
			b.Fatalf("%v %+v", err, res)
		}
		b.Logf("%d files changed: snapshot %v, restore %v", c, after, time.Since(t0))
	}
	git("commit", "-q", "--allow-empty", "-m", "objects changed")
	afterCommit, _, _ := turn(nil)
	b.Logf("unchanged, right after a commit: %v", afterCommit)
	b.ResetTimer()
	var worst time.Duration
	for range b.N {
		before, after, _ := turn(nil)
		worst = max(worst, before, after)
	}
	b.ReportMetric(float64(b.Elapsed().Milliseconds())/float64(2*b.N), "ms/snapshot")
	b.ReportMetric(float64(worst.Milliseconds()), "ms/worst")
}
