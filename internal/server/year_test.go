//go:build unix

package server

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/ctlsock"
)

// Card #493: a year of a daemon on one disk, with a kill in the middle of
// everything on each day. What grows is what the person has: the conversations.
// go test -v shows the table; a quarter of a year is enough to see what grows, and
// ONLYBASH_TEST_DAYS=365 takes the whole one.
func TestAYearOnTheDisk(t *testing.T) {
	home, tmp := t.TempDir(), t.TempDir()
	socks, err := os.MkdirTemp("/tmp", "ob-year-")
	mustMake(t, err)
	defer os.RemoveAll(socks)
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("TMPDIR", tmp)
	t.Setenv("ONLYBASH_SOCKET_DIR", socks)
	mustMake(t, os.MkdirAll(filepath.Join(home, "daemon"), 0o700))
	srv := crashServer(t, home, answers(0), func(o *Options) {
		o.StatePath = filepath.Join(home, "daemon", "state.json")
		o.Logger = slog.New(slog.DiscardHandler)
	})
	crashSeed(t, srv)
	ctx := context.Background()
	write := func(size int, parts ...string) {
		path := filepath.Join(parts...)
		mustMake(t, os.MkdirAll(filepath.Dir(path), 0o700))
		mustMake(t, os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o600))
	}
	logFile := filepath.Join(home, "daemon.log")
	crashes := &crash.Log{Dir: filepath.Join(home, "crashes")}
	days := 90
	if n, err := strconv.Atoi(os.Getenv("ONLYBASH_TEST_DAYS")); err == nil && n > 0 {
		days = n
	}
	start, kept := time.Now(), 0
	for day := range days {
		now := start.Add(time.Duration(day) * 24 * time.Hour)
		for i := range 4 {
			id := fmt.Sprintf("ses_%d_%d", day, i)
			mustMake(t, srv.Store.CreateSession(ctx, &core.Session{ID: id, AgentID: "agt_test", Status: core.SessionStopped, Version: 1, CreatedAt: now, UpdatedAt: now}))
			mustMake(t, srv.Store.CreateTask(ctx, &core.Task{ID: "tsk" + id[3:], AgentID: "agt_test", SessionID: id, State: core.TaskCompleted, Input: "a prompt", Version: 1, CreatedAt: now}))
			write(2000, home, "sessions", id, "memory", "transcript.json")
			write(100, home, "tasks", id, "tasks.json")
			if kept++; i < 3 { // three of four are deleted
				mustMake(t, srv.API.PurgeSession(ctx, id))
				kept--
			}
		}
		// The kills.
		name := fmt.Sprint(day + 1000)
		write(20_000, home, "daemon", ".state-"+name+".tmp")
		write(2000, home, "sessions", fmt.Sprintf("ses_%d_3", day), "memory", ".transcript-"+name+".tmp")
		write(1000, home, "projects", "p", "memory", ".memory-"+name)
		write(5000, home, "bundles", name+".bundle")
		write(1000, tmp, "onlybash-workflow-"+name, "x")
		dead, err := net.Listen("unix", ctlsock.PathFor("ses_"+name))
		mustMake(t, err)
		dead.(*net.UnixListener).SetUnlinkOnClose(false)
		_ = dead.Close()
		// The logs.
		write(3000, home, "debug", now.Format("20060102-150405")+".log")
		crashes.Write("a test", "none", "")
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		mustMake(t, err)
		_, err = f.WriteString(strings.Repeat("a line\n", 60_000))
		mustMake(t, err)
		mustMake(t, f.Close())
		for range 50 {
			mustMake(t, srv.Store.(interface {
				AddSpending(context.Context, core.Spending) error
			}).AddSpending(ctx, core.Spending{Day: now.Format("2006-01-02"), Project: "p", Model: "m", Provider: "x", InputTokens: 1}))
		}
		srv.tidy(ctx, now)
		mustMake(t, boundLog(logFile, logMost))
	}
	table, files := map[string]int64{}, map[string]int{}
	for name, root := range map[string]string{"": home, "TMP": tmp, "sockets": socks} {
		_ = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			top, _, _ := strings.Cut(filepath.Join(name, rel), string(filepath.Separator))
			if fi, err := e.Info(); err == nil {
				table[top] += fi.Size()
				files[top]++
			}
			return nil
		})
	}
	for name, size := range table {
		t.Logf("%-14s %5d files %10d bytes", name, files[name], size)
	}
	for name, most := range map[string]int{ // files after a year
		"sessions": kept + 5, "tasks": kept, "daemon": 8, "projects": 3, "bundles": 3, "TMP": 10, "sockets": 3, "debug": 52, "crashes": crash.Keep, "daemon.log": 1, "daemon.log.1": 1,
	} {
		if files[name] > most {
			t.Errorf("%s has %d files, more than %d", name, files[name], most)
		}
	}
	if n := table["daemon.log"] + table["daemon.log.1"]; n > 2*logMost+1<<20 {
		t.Errorf("the logs have %d bytes", n)
	}
	ctlsock.Sweep(start.Add(time.Duration(days+1) * 24 * time.Hour))
	if left, _ := filepath.Glob(filepath.Join(socks, "*.sock")); len(left) != 0 {
		t.Errorf("%d sockets", len(left))
	}
}
