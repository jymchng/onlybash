package server

// What a daemon of many months would leave without end (card #493): files of
// writes that a kill cut short, logs, sockets that nobody serves. It is swept with
// the clock of the cleanup, but needs no setting: nothing here is a person's.

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	trees "github.com/jymchng/onlybash/internal/worktree"
)

const (
	// leftoverAge is when no write can be at work on such a file any more.
	leftoverAge = 24 * time.Hour
	// tempAge is that of a folder below the system's temporary one, where a
	// workflow may run for days.
	tempAge = 7 * 24 * time.Hour
	// logMost is what daemon.log may grow to; as much is kept as daemon.log.1.
	logMost = 10 << 20
	// The logs of --debug stay for debugAge, and the newest debugKeep longer.
	debugAge = 30 * 24 * time.Hour
	// receivedAge is how long a file from another computer stays.
	receivedAge = 30 * 24 * time.Hour
	debugKeep   = 20
)

var (
	// halfWritten are the names that a write has before it is complete: those of
	// disk.Replace and of what does the same with its own hands.
	halfWritten = lazyregexp.New(`^(\..+-\d+\.tmp|\.history-\d+\.jsonl|\.memory-\d+|cleanup\.json\.\d+\.tmp|room-\d+\.tmp)$`)
	// probes are the folders of the sandbox's test and of a snapshot's.
	probes = lazyregexp.New(`^(\.sandbox-probe-|ignore-)\d+$`)
	// tempFolders are OnlyBash's own in the system's temporary folder. What an
	// editor or /copy left there has a person's text, so it is not among them.
	tempFolders = lazyregexp.New(`^(onlybash-workflow-|onlybash-bundle-|onlybash-doctor-|ob-probe-)\d+$`)
)

// tidy removes what was left in the OnlyBash folder and in the temporary one.
func (s *Server) tidy(ctx context.Context, now time.Time) {
	home := config.Home()
	data, err := s.DataDir()
	if err != nil {
		return
	}
	n := 0
	old := func(e fs.DirEntry, age time.Duration) bool {
		fi, err := e.Info()
		return err == nil && now.Sub(fi.ModTime()) > age
	}
	in := func(dir string) {
		if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() { // no link: see purge.go
			return
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			half := e.Type().IsRegular() && halfWritten.MatchString(e.Name())
			if (half || e.IsDir() && probes.MatchString(e.Name())) && old(e, leftoverAge) && os.RemoveAll(filepath.Join(dir, e.Name())) == nil {
				n++
			}
		}
	}
	below := func(dir string) (out []string) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				out = append(out, filepath.Join(dir, e.Name()))
			}
		}
		return out
	}
	dirs := []string{home, filepath.Join(home, "daemon"), filepath.Join(home, "plugins"), filepath.Join(home, "sandbox"), filepath.Join(home, "snapshots")}
	if data != home {
		dirs = append(dirs, data, filepath.Join(data, "snapshots"))
	}
	dirs = append(dirs, below(filepath.Join(home, "tasks"))...)
	for _, root := range slices.Compact([]string{home, data}) {
		dirs = append(dirs, below(filepath.Join(root, "snapshots"))...)
	}
	for _, p := range below(filepath.Join(home, "projects")) {
		dirs = append(dirs, filepath.Join(p, "memory"))
	}
	for _, x := range below(filepath.Join(data, "sessions")) {
		for _, d := range []string{"", "memory", "images", "artifact"} { // not workspace: there the agent works
			dirs = append(dirs, filepath.Join(x, d))
		}
	}
	for _, d := range dirs {
		if ctx.Err() != nil {
			return
		}
		in(d)
	}

	remove := func(dir string, age time.Duration, which func(fs.DirEntry) bool) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if which(e) && old(e, age) && os.RemoveAll(filepath.Join(dir, e.Name())) == nil {
				n++
			}
		}
	}
	remove(os.TempDir(), tempAge, func(e fs.DirEntry) bool { return e.IsDir() && tempFolders.MatchString(e.Name()) })
	// What another host sent for a session here; it was cloned at once.
	remove(filepath.Join(data, "bundles"), leftoverAge, func(e fs.DirEntry) bool {
		return e.Type().IsRegular() && filepath.Ext(e.Name()) == ".bundle"
	})
	// What a terminal on another computer sent for a prompt; the conversation
	// may come back to it for a while.
	remove(config.ReceivedDir(), receivedAge, func(e fs.DirEntry) bool { return e.IsDir() })
	// The names of the logs are their times, and ReadDir sorts.
	debug := filepath.Join(home, "debug")
	logs, _ := filepath.Glob(filepath.Join(debug, "*.log"))
	first := len(logs) - debugKeep
	remove(debug, debugAge, func(e fs.DirEntry) bool {
		at, ok := slices.BinarySearch(logs, filepath.Join(debug, e.Name()))
		return ok && at < first && e.Type().IsRegular()
	})
	n += ctlsock.Sweep(now)
	if n > 0 {
		s.Logger.Info("removed what killed processes had left", "count", n)
	}
}

// boundLog keeps the end of a log that has grown over most as path.1 and empties
// it. The daemon goes on writing to the same file, at its new end. Cut short, the
// text is there twice.
func boundLog(path string, most int64) error {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() <= most {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.NewSectionReader(f, fi.Size()-most, most))
	if err == nil {
		err = disk.Replace(path+".1", b, 0o600)
	}
	if err != nil {
		return err
	}
	return os.Truncate(path, 0)
}

// dropCutTrees removes the worktrees of subagents that the last daemon did not live
// to end, where they had changed nothing: as when a subagent ends by itself. All
// others stay, for the person to look at.
func (e *Executor) dropCutTrees(ctx context.Context, cut []*core.Task) {
	for _, t := range cut {
		path, branch := t.Metadata["worktree"], t.Metadata["worktree_branch"]
		id := strings.ToLower(t.ID)
		// Its own, see the delegator: a subagent can also work in that of another.
		if own := ownBranch("agent-" + id[max(0, len(id)-8):]); t.ParentTaskID == "" || path == "" || branch != own.Branch || ctx.Err() != nil {
			continue
		}
		if fi, err := os.Lstat(path); err != nil || !fi.IsDir() {
			continue
		}
		common, err := git(ctx, path, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			continue
		}
		repo := filepath.Dir(common)
		if !trees.Known(ctx, repo, path) || trees.Work(ctx, path, branch, "") != "" {
			continue
		}
		if err := trees.Remove(ctx, repo, path, branch); err != nil {
			slog.Warn("remove the worktree of an interrupted subagent", "path", path, "err", err)
		}
	}
}
