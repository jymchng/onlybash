//go:build load && linux

package turns

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	flagCommands     = flag.Int("load.commands", 0, "turns that run a command at the same time, all in the same moment (TestCommands)")
	flagCommandsKind = flag.String("load.commands.kinds", "small,output,children", "small: echo; output: 5 MB; children: 20 processes for 3 s; endless: output until it is stopped")
	flagCommandsBox  = flag.String("load.commands.sandbox", "false,true", "whether they run in the sandbox")
	flagCommandsSay  = flag.Bool("load.commands.strict", false, "fail when a command could not be run")
)

var commandKinds = map[string]string{
	"small":    `echo hello`,
	"output":   `yes some words of output | head -c 5000000`,
	"children": `for i in $(seq 20); do sleep 3 & done; wait; echo hello`,
	"endless":  `timeout 5 yes some words of output`,
}

// below are the processes that the daemon started, and theirs.
func (d *daemon) below() (n int, memory int) {
	parent := map[int]int{}
	rss := map[int]int{}
	dirs, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, path := range dirs {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		s := string(raw)
		pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(path)))
		f := strings.Fields(s[strings.LastIndex(s, ")")+1:])
		if len(f) > 21 && f[0] != "Z" {
			parent[pid], _ = strconv.Atoi(f[1])
			pages, _ := strconv.Atoi(f[21])
			rss[pid] = pages * os.Getpagesize()
		}
	}
	for pid := range parent {
		for p, steps := pid, 0; p > 1 && steps < 50; p, steps = parent[p], steps+1 {
			if parent[p] == d.pid {
				n, memory = n+1, memory+rss[pid]
				break
			}
		}
	}
	return n, memory
}

func treeSize(dir string) (n int64) {
	_ = filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if fi, err := e.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// TestCommands has many turns run a command at once and says what that takes and
// what the model hears.
func TestCommands(t *testing.T) {
	if *flagCommands == 0 {
		t.Skip("-load.commands says how many turns")
	}
	fmt.Println("| command | sandbox | turns | turn p50 | p95 | failed turns | processes | their RSS MB | daemon RSS MB | threads | files | kept on disk MB | left after | processor s |")
	fmt.Println("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	for _, kind := range list(*flagCommandsKind) {
		for _, box := range list(*flagCommandsBox) {
			t.Run(kind+"/"+box, func(t *testing.T) { commands(t, kind, box == "true") })
		}
	}
}

var numbers = regexp.MustCompile(`[0-9]+|[a-z]+_[a-z0-9]{8,}`)

func commands(t *testing.T, kind string, box bool) {
	m := newStandin(t, false, 5, 20*time.Millisecond)
	m.calls, m.other = 1, commandKinds[kind]
	var mu sync.Mutex
	said := map[string]int{}
	m.heard = func(result string) {
		if len(result) > 260 {
			result = result[:260]
		}
		mu.Lock()
		said[numbers.ReplaceAllString(result, "N")]++
		mu.Unlock()
	}
	d := startDaemon(t, m)
	t.Cleanup(func() { // before the daemon is told to end
		raw, _ := os.ReadFile(filepath.Join(d.home, "log"))
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "fatal error:") || strings.HasPrefix(line, "runtime: ") {
				fmt.Println("  the daemon died:", line)
			}
		}
	})
	exec := map[string]any{"permission_mode": "bypassPermissions"}
	settings := filepath.Join(d.home, ".onlybash", "settings.json")
	raw, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(strings.Replace(string(raw), "{", fmt.Sprintf(`{"sandbox":{"enabled":%v,"failIfUnavailable":true},`, box), 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	var agent struct {
		ID string `json:"id"`
	}
	if err := d.call("POST", d.API+"/v1/agents", map[string]any{"name": "load", "model": "standin-1", "execution": exec}, &agent); err != nil {
		t.Fatal(err)
	}
	if _, err := (&session{d: d, m: m, agent: agent.ID, name: "first"}).turn(); err != nil {
		t.Fatal(err)
	}
	before := d.stats(true)
	clear(said)

	stop, sampled := make(chan struct{}), make(chan struct{})
	most := struct{ procs, procMem, rss, threads, files int }{}
	go func() {
		defer close(sampled)
		for {
			n, mem := d.below()
			most.procs, most.procMem = max(most.procs, n), max(most.procMem, mem)
			most.rss, most.threads, most.files = max(most.rss, d.memory()), max(most.threads, d.threads()), max(most.files, d.files())
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	var wg sync.WaitGroup
	var took []time.Duration
	failed := map[string]int{}
	for i := range *flagCommands {
		wg.Go(func() {
			began := time.Now()
			_, err := (&session{d: d, m: m, agent: agent.ID, name: fmt.Sprint("c-", i)}).turn()
			mu.Lock()
			defer mu.Unlock()
			took = append(took, time.Since(began))
			if err != nil {
				failed[numbers.ReplaceAllString(err.Error(), "N")]++
			}
		})
	}
	wg.Wait()
	close(stop)
	<-sampled
	time.Sleep(500 * time.Millisecond)
	left, _ := d.below()
	after := d.stats(false)
	slices.Sort(took)
	bad := 0
	for _, n := range failed {
		bad += n
	}
	mb := func(n int) string { return fmt.Sprintf("%.0f", float64(n)/(1<<20)) }
	fmt.Printf("| %s | %v | %d | %.1f s | %.1f s | %d | %d | %s | %s | %d | %d | %s | %d | %.0f + %.0f |\n", kind, box, *flagCommands,
		took[len(took)/2].Seconds(), took[len(took)*95/100].Seconds(), bad, most.procs, mb(most.procMem), mb(most.rss), most.threads, most.files,
		mb(int(treeSize(filepath.Join(d.home, ".onlybash")))), left, after.CPU-before.CPU, after.ChildCPU-before.ChildCPU)
	print := func(what string, all map[string]int) {
		var lines []string
		for s, n := range all {
			lines = append(lines, fmt.Sprintf("  %s %4d x %s", what, n, s))
		}
		sort.Strings(lines)
		for _, l := range lines[:min(8, len(lines))] {
			fmt.Println(l)
		}
	}
	print("the turn", failed)
	print("the model hears", said)
	if left > 0 {
		t.Errorf("%d processes are left", left)
	}
	if *flagCommandsSay {
		if bad > 0 {
			t.Errorf("%d turns failed", bad)
		}
		for s := range said {
			if strings.Contains(s, "could not be run") {
				t.Errorf("a command could not be run: %s", s)
			}
		}
	}
}
