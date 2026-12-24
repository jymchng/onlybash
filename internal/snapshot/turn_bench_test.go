//go:build linux

package snapshot

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// BenchmarkSnapshotTurn is what the two snapshots of one turn cost: time,
// processor time and disk space, by the size of the project. It makes 1,000
// files; name other sizes, and a disk with room, to measure large projects
// (100,000 files need about 1 GB):
//
//	SNAPSHOT_BENCH_FILES=1000,20000,100000 TMPDIR=/some/disk \
//	  go test ./internal/snapshot -run '^$' -bench SnapshotTurn -benchtime 5x -v
func BenchmarkSnapshotTurn(b *testing.B) {
	sizes := os.Getenv("SNAPSHOT_BENCH_FILES")
	if sizes == "" {
		sizes = "1000"
	}
	for _, size := range strings.Split(sizes, ",") {
		n, err := strconv.Atoi(size)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(size, func(b *testing.B) { benchTurns(b, n, true) })
		b.Run(size+"/no-git", func(b *testing.B) { benchTurns(b, n, false) })
	}
}

func benchTurns(b *testing.B, files int, repo bool) {
	home := b.TempDir()
	b.Setenv("HOME", home)
	b.Setenv("XDG_CONFIG_HOME", home)
	b.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	b.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir, data := b.TempDir(), b.TempDir()
	write := func(name, content string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	name := func(i int) string { return fmt.Sprintf("d%02d/s%02d/f%d.txt", i%50, i/50%50, i) }
	for i := range files - 2 { // two large files come on top
		write(name(i), strings.Repeat(fmt.Sprintf("a line of file %d\n", i), 100))
	}
	big := func(name string, c string) { write(name, strings.Repeat(c, 50<<20)) }
	big("tracked.bin", "a")
	if repo {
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
		git("repack", "-adq")
	}
	lim := DefaultLimits()
	lim.Time = time.Minute // what it costs, not when it is given up
	m := New(data, lim, slog.New(slog.NewTextHandler(io.Discard, nil)))
	type step struct {
		verb string
		at   time.Time
	}
	var mu sync.Mutex
	var steps []step
	m.onGit = func(args []string) {
		mu.Lock()
		defer mu.Unlock()
		steps = append(steps, step{verb(args), time.Now()})
	}
	if err := os.MkdirAll(filepath.Join(data, "sessions", "ses_a"), 0o755); err != nil {
		b.Fatal(err)
	}
	disk := func() (size int64) {
		stores, _ := filepath.Glob(filepath.Join(data, "snapshots", "*.git"))
		for _, s := range stores {
			n, _ := usage(s)
			size += n
		}
		return size
	}
	ctx, turns := context.Background(), 0
	turn := func(label string, edit func()) time.Duration {
		turns++
		id := fmt.Sprint("tsk_", turns)
		steps = nil
		had, cpu, t0 := disk(), cpuTime(), time.Now()
		t := m.Begin(ctx, "ses_a", id, dir, true)
		before := time.Since(t0)
		cpuBefore := cpuTime() - cpu
		steps = append(steps, step{"-", time.Now()})
		if edit != nil {
			edit()
		}
		cpu, t0 = cpuTime(), time.Now()
		m.End(ctx, t)
		after := time.Since(t0)
		if label == "" {
			return before + after
		}
		steps = append(steps, step{"-", time.Now()})
		took := map[string]time.Duration{}
		for i := range steps[1:] {
			took[steps[i].verb] += steps[i+1].at.Sub(steps[i].at)
		}
		delete(took, "-")
		var verbs []string
		for v := range took {
			verbs = append(verbs, v)
		}
		sort.Slice(verbs, func(i, j int) bool { return took[verbs[i]] > took[verbs[j]] })
		var top strings.Builder
		for _, v := range verbs[:min(5, len(verbs))] {
			fmt.Fprintf(&top, " %s %d", v, took[v].Milliseconds())
		}
		recs, _, err := m.Records("ses_a")
		if err != nil {
			b.Fatal(err)
		}
		r := recs[len(recs)-1]
		fmt.Printf("%7d git=%-5v %-24s before %5d ms, after %5d ms, cpu %5d ms, disk %+7d KB, %2d git |%s | %d skipped %s\n", files, repo, label,
			before.Milliseconds(), after.Milliseconds(), (cpuBefore + cpuTime() - cpu).Milliseconds(), (disk()-had)>>10, len(steps)-2, top.String(), len(r.Skipped), r.Error)
		return before + after
	}
	unchanged := func(name string) {
		cpu, t0 := cpuTime(), time.Now()
		for range b.N {
			turn("", nil)
		}
		b.ReportMetric(float64(time.Since(t0).Milliseconds())/float64(b.N), name+"-ms/turn")
		b.ReportMetric(float64((cpuTime()-cpu).Milliseconds())/float64(b.N), name+"-cpu-ms/turn")
	}
	turn("first turn", nil)
	turn("nothing changed", nil)
	unchanged("unchanged")
	turn("one file edited", func() { write(name(7), "edited\n") })
	turn("next, unchanged", nil)
	big("untracked.bin", "b")
	turn("new 50 MB file", nil)
	big("tracked.bin", "c") // same size: only its contents tell
	turn("tracked 50 MB edited", nil)
	turn("next, unchanged", nil)
	unchanged("large-edited")
}

func cpuTime() time.Duration {
	var total time.Duration
	for _, who := range []int{syscall.RUSAGE_SELF, syscall.RUSAGE_CHILDREN} {
		var ru syscall.Rusage
		if syscall.Getrusage(who, &ru) == nil {
			total += time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
		}
	}
	return total
}
