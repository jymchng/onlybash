package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/daemon"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/tui"
	"github.com/jymchng/onlybash/internal/update"
)

func init() {
	subcommands["status"] = runStatus
	subcommands["restart"] = runRestart
	subcommands["stop"] = runStop
	subcommands["kill"] = stopConversation
	subcommands["logs"] = runLogs
	subcommands["update"] = runUpdate
}

// runStatus is `onlybash status`: the per-user daemon's state.
func runStatus(args []string, stdout, stderr io.Writer) int {
	m := daemonManager()
	st := m.Status(context.Background())
	if st.Lock == nil {
		fmt.Fprintln(stdout, "daemon: not running (it starts with the next `onlybash`)")
		fmt.Fprintf(stdout, "binary: %s\n", buildInfo())
		return exitOK
	}
	state := "running"
	if !st.Running {
		state = "process alive but not answering"
	}
	l := st.Lock
	fmt.Fprintf(stdout, "daemon:  %s\npid:     %d\nversion: %s\nurl:     %s\nuptime:  %s\nstarted: by %s (pid %d) in %s\nlog:     %s\nbinary:  %s\n",
		state, l.PID, l.Version, l.URL, time.Since(l.StartedAt).Round(time.Second),
		l.SpawnedBy.Label, l.SpawnedBy.PID, l.SpawnedBy.Cwd, m.LogPath(), buildInfo())
	printSchedules(m, st, stdout)
	if l.Version != version {
		fmt.Fprintln(stdout, "\nThe daemon runs a different version; `onlybash restart` switches it to this binary.")
	}
	return exitOK
}

// printSchedules says how many schedules keep the daemon up (PRD-063), and what it
// could not save.
func printSchedules(m daemon.Manager, st daemon.Status, stdout io.Writer) {
	if !st.Running {
		return
	}
	key, err := m.ControlKey()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := client.New(st.Lock.URL, client.WithToken(key))
	info, err := c.RuntimeInfo(ctx)
	if err != nil {
		return
	}
	defer printNow(ctx, c, info.BackgroundShells, time.Now(), stdout)
	if info.Unsaved != nil {
		fmt.Fprintf(stdout, "unsaved: conversations are in memory only, because %s. Please %s\n", info.Unsaved.Reason, info.Unsaved.Remedy)
	}
	if info.ActiveSchedules == 0 {
		return
	}
	fmt.Fprintf(stdout, "schedules: %d active", info.ActiveSchedules)
	if info.NextScheduleAt != nil {
		fmt.Fprintf(stdout, ", next %s", info.NextScheduleAt.Local().Format("Mon 2006-01-02 15:04"))
	}
	fmt.Fprintln(stdout, " (they keep the daemon running)")
}

// runRestart is `onlybash restart`: stop the daemon and start a fresh one so
// it picks up a new binary, settings or credentials.
func runRestart(args []string, stdout, stderr io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if !(len(args) > 0 && args[0] == "--force") {
		if err := refuseUnsaved(ctx, "restart", unsavedWait); err != nil {
			return fail(stderr, err)
		}
	}
	l, err := daemonManager().Restart(ctx, "onlybash restart")
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "✓ daemon restarted (pid %d, %s, %s)\n", l.PID, l.Version, l.URL)
	return exitOK
}

// runStop is `onlybash stop`.
func runStop(args []string, stdout, stderr io.Writer) int {
	force := len(args) == 1 && args[0] == "--force"
	if len(args) > 0 && !force {
		return stopConversation(args, stdout, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if !force {
		if err := refuseUnsaved(ctx, "stop", unsavedWait); err != nil {
			return fail(stderr, err)
		}
	}
	was, err := daemonManager().Stop(ctx)
	if err != nil {
		return fail(stderr, err)
	}
	if was {
		fmt.Fprintln(stdout, "✓ daemon stopped")
	} else {
		fmt.Fprintln(stdout, "daemon was not running")
	}
	return exitOK
}

// refuseUnsaved is the error for a stop or a restart of a daemon that has
// conversations in its memory only: they would be gone. It waits a round of saves
// first, as there may be room again.
func refuseUnsaved(ctx context.Context, verb string, wait time.Duration) error {
	m := daemonManager()
	l, err := m.ReadLock()
	if err != nil || l.URL == "" {
		return nil
	}
	key, err := m.ControlKey()
	if err != nil {
		return nil
	}
	c := client.New(l.URL, client.WithToken(key))
	for left := wait; ; left -= time.Second {
		asked, cancel := context.WithTimeout(ctx, 2*time.Second)
		info, err := c.RuntimeInfo(asked)
		cancel()
		if err != nil || info.Unsaved == nil {
			return nil // it does not answer, or all is saved
		}
		if left <= 0 {
			return errs.Errorf("the daemon goes on: conversations are in its memory only, because %s. Please %s; they are saved within seconds, then %s again. `onlybash %s --force` does it now, and what is not saved is lost", info.Unsaved.Reason, info.Unsaved.Remedy, verb, verb)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// unsavedWait is a little more than the time between two saves.
const unsavedWait = 6 * time.Second

// stopConversation cancels work in a single session and retains its transcript.
func stopConversation(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash kill <session_id>", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "expected one session ID")
	}
	ctx, cancel := signalContext()
	defer cancel()
	c := newAPIClient(cf)
	ref, onRemote := rest[0], false
	if pc, _, onHost, ok := remoteTarget(ctx, c, ref); ok {
		// <host>:<name|id>: stop the session on its host, through the
		// daemon's proxy.
		c, ref, onRemote = pc, onHost, true
	}
	sessions, err := c.ListSessions(ctx, nil)
	if err != nil {
		return fail(stderr, err)
	}
	var selected *core.Session
	for _, session := range sessions {
		if session.ID == ref {
			selected = session
			break
		}
	}
	if selected == nil && onRemote {
		// On a host the session is named as attach and logs take it.
		s, rerr := resolveAttachment(ctx, c, ref)
		if rerr != nil {
			return fail(stderr, rerr)
		}
		selected = s
	}
	if selected == nil {
		return fail(stderr, errs.Errorf("no session matching %q. Run 'onlybash agents' to list sessions", ref))
	}
	if err := tui.StopSession(ctx, c, selected, stderr); err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, map[string]string{"session_id": selected.ID}); err != nil {
			return fail(stderr, err)
		}
	} else {
		fmt.Fprintf(stdout, "Stopped session %s. Resume with onlybash --resume %s\n", selected.ID, selected.ID)
	}
	return exitOK
}

// runLogs prints a session's recent conversation (`onlybash logs <id|name>`,
// as Claude Code's `claude logs`), or the daemon log's tail with no session.
func runLogs(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash logs [<id|name>]", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) > 1 {
		return usageError(stderr, "expected one session id or name (quote a name with spaces)")
	}
	if len(rest) == 1 {
		ctx, cancel := signalContext()
		defer cancel()
		c := newAPIClient(cf)
		ref := rest[0]
		if pc, _, onHost, ok := remoteTarget(ctx, c, ref); ok {
			c, ref = pc, onHost // a session on another host
		}
		session, err := resolveAttachment(ctx, c, ref)
		if err != nil {
			return fail(stderr, err)
		}
		page, err := c.TranscriptTail(ctx, session.ID, 100) // only the last 100 are shown (PRD-049)
		if err != nil {
			return fail(stderr, err)
		}
		entries := page.Entries
		_, _ = io.WriteString(stdout, tailLines([]byte(tui.PlainTranscript(entries, 100))))
		return exitOK
	}
	b, err := os.ReadFile(daemonManager().LogPath())
	if err != nil {
		return fail(stderr, err)
	}
	_, _ = stdout.Write([]byte(tailLines(b)))
	return exitOK
}

// tailLines keeps the last 16 KiB of b, starting at a whole line.
func tailLines(b []byte) string {
	const tail = 16 << 10
	if len(b) > tail {
		b = b[len(b)-tail:]
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	return string(b)
}

// runUpdate is `onlybash update`: install the latest release over this
// binary (checksum-verified), then restart the daemon if it was running.
func runUpdate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "only report whether an update is available")
	force := fs.Bool("force", false, "reinstall even when already up to date")
	if err := fs.Parse(args); err != nil {
		return flagExit(err)
	}
	if !*check && envvar.Truthy("DISABLE_UPDATES") {
		// Claude Code's variable: no installs, even by hand.
		return fail(stderr, errors.New("updates are turned off (DISABLE_UPDATES); `onlybash update --check` still reports"))
	}
	ctx, cancel := signalContext()
	defer cancel()
	cfg := loadedConfig() // the settings' "env" may name the proxy
	st := config.Settings{}
	if cfg != nil {
		st = *cfg.Settings()
	}
	rel, err := update.Wanted(ctx, st.AutoUpdatesChannel, st.MinimumVersion, config.MinimumVersion())
	if err != nil {
		return fail(stderr, err)
	}
	newer := update.Newer(rel.Tag, version)
	if !newer && !*force {
		fmt.Fprintf(stdout, "onlybash %s is up to date (%s %s)\n", version, firstNonEmptyStr(st.AutoUpdatesChannel, update.Latest), rel.Tag)
		return exitOK
	}
	if *check {
		fmt.Fprintf(stdout, "update available: %s → %s (run `onlybash update`)\n", version, rel.Tag)
		return exitOK
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(stderr, err)
	}
	if update.Newer(version, rel.Tag) {
		fmt.Fprintf(stdout, "%s is older than this version, %s: you go back to it.\n", rel.Tag, version)
	}
	fmt.Fprintf(stdout, "Downloading %s…\n", update.ArchiveName(rel.Tag))
	if err := foldState(ctx, daemonManager(), stdout); err != nil {
		return fail(stderr, errs.Errorf("nothing was installed: %w", err))
	}
	if err := update.Install(ctx, rel, exe); err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "✓ updated %s → %s (%s)\n", version, rel.Tag, exe)
	printUpdateNotes(ctx, exe, version, stdout)
	m := daemonManager()
	m.Exe = exe
	if st := m.Status(ctx); st.Lock != nil {
		switchDaemon(m, st, rel.Tag, stdout, stderr)
	}
	return exitOK
}

// foldState puts what a daemon that was killed left in the journal of its state
// file into the file, which another version may not read otherwise. A daemon
// that runs does so itself when it ends.
func foldState(ctx context.Context, m daemon.Manager, stdout io.Writer) error {
	state := filepath.Join(m.Home, "daemon", "state.json")
	if !store.HasJournal(state) {
		return nil
	}
	return m.WhileStopped(ctx, func() error {
		folded, kept, err := store.FoldJournal(state)
		if folded {
			fmt.Fprintln(stdout, "Saved the last changes of a daemon that did not end by itself.")
		}
		if kept != "" {
			fmt.Fprintf(stdout, "A journal that belonged to another list of conversations is kept as %s.\n", kept)
		}
		return err
	})
}

// switchDaemon makes the running daemon give way to m.Exe, just installed.
// As in Claude Code, an update stops nothing: a daemon that works switches
// once its turns and background shells end (PRD-052).
func switchDaemon(m daemon.Manager, st daemon.Status, to string, stdout, stderr io.Writer) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if key, err := m.ControlKey(); err == nil && st.Running {
		c := client.New(st.Lock.URL, client.WithToken(key))
		info, err := c.RuntimeInfo(ctx)
		if err == nil && info.RunningTasks+info.BackgroundShells > 0 {
			then := "and switches to " + to + " afterwards"
			if !info.StaysOpen() || inAgentsCommand() || c.Handover(ctx) != nil { // see upgradeDaemon
				then = "and the next start of onlybash after that switches it to " + to
			}
			fmt.Fprintf(stdout, "The daemon stays on %s while %d %s and %d %s run, %s. `onlybash restart` switches now and stops them.\n",
				st.Lock.Version, info.RunningTasks, plural(info.RunningTasks, "task", "tasks"), info.BackgroundShells, plural(info.BackgroundShells, "background shell", "background shells"), then)
			return
		}
	}
	if l, err := m.Restart(ctx, "onlybash update"); err != nil {
		fmt.Fprintf(stderr, "onlybash: restart the daemon with `onlybash restart`: %v\n", err)
	} else {
		fmt.Fprintf(stdout, "✓ daemon restarted on %s\n", l.Version)
	}
}
