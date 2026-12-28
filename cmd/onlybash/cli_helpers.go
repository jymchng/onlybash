package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/daemon"
	"github.com/jymchng/onlybash/internal/editdist"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Exit codes returned by runCLI and every subcommand.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// commonFlags are the flags shared by every API-backed subcommand.
type commonFlags struct {
	server string
	token  string
	json   bool
}

// addCommon registers --server, --token and --json on fs. Defaults come from
// the environment so the global flags may also be set once per shell.
func addCommon(fs *flag.FlagSet, cf *commonFlags) {
	server, token := envOr("ONLYBASH_SERVER", ""), os.Getenv("ONLYBASH_API_TOKEN")
	if cfg := loadedConfig(); cfg != nil {
		server, token = cfg.Server, cfg.APIToken
	}
	// Empty means the per-user daemon (started on demand).
	fs.StringVar(&cf.server, "server", server, "API base URL (default: the per-user daemon)")
	fs.StringVar(&cf.token, "token", token, "bearer token for the API")
	fs.BoolVar(&cf.json, "json", false, "emit machine-readable JSON")
}

// newAPIClient builds a typed client from the common flags. With no server
// named it connects to the per-user daemon, starting it if needed; a daemon
// that cannot start ends the command.
func newAPIClient(cf commonFlags) *client.Client {
	if cf.server == "" {
		c, err := daemonClient(context.Background())
		if err != nil {
			fmt.Fprintln(os.Stderr, "onlybash:", err)
			os.Exit(exitError)
		}
		return c
	}
	opts := []client.Option{}
	if cf.token != "" {
		opts = append(opts, client.WithToken(cf.token))
	}
	return client.New(cf.server, opts...)
}

// signalContext returns a context cancelled on SIGINT/SIGTERM. Not inlined: a
// copy in each of its calls costs binary size, and a command calls it once.
//
//go:noinline
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// stopSignal is the signal that ended a printContext.
type stopSignal struct{ syscall.Signal }

func (s stopSignal) Error() string { return s.String() }

// printContext is signalContext for -p, which tells the signals apart. A
// closed terminal counts too, but not under nohup. The first signal ends the
// context, so that the work is stopped; a second one ends the program, also
// when the daemon does not answer.
func printContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(context.Background())
	sigs := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		sigs = append(sigs, syscall.SIGHUP)
	}
	// Without this a closed pipe on stdout ends the program at the next write,
	// before it can stop the turn; so the write fails instead.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	ch, done := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(ch, sigs...)
	go func() {
		var first time.Time
		for {
			select {
			case s := <-ch:
				n, _ := s.(syscall.Signal)
				if first.IsZero() {
					first = time.Now()
					cancel(stopSignal{n})
				} else if time.Since(first) > 300*time.Millisecond { // timeout(1) sends the first one twice
					os.Exit(128 + int(n))
				}
			case <-done:
				return
			}
		}
	}()
	return ctx, sync.OnceFunc(func() { signal.Stop(ch); close(done); cancel(nil) })
}

// stopCode is the exit code of a command that a signal stopped, else 0.
func stopCode(ctx context.Context) int {
	var s stopSignal
	if errors.As(context.Cause(ctx), &s) {
		return 128 + int(s.Signal)
	}
	return 0
}

// envOr returns the environment value for key, or def when unset.
func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// flagProblem is the flag package's error with the option as it is typed, and
// for an unknown one the nearest that there is.
func flagProblem(fs *flag.FlagSet, err error) string {
	msg := err.Error()
	for _, p := range [][2]string{
		{"flag provided but not defined: -", "unknown option -"},
		{"flag needs an argument: -", "a value is missing after -"},
	} {
		if name, ok := strings.CutPrefix(msg, p[0]); ok {
			if len(name) > 1 {
				name = "-" + name
			}
			hint := " (`onlybash --help` lists the options)"
			if near := nearestOption(fs, name); near != "" && p[1] == "unknown option -" {
				hint = "; did you mean --" + near + "?" + hint
			}
			return p[1] + name + hint
		}
	}
	return strings.Replace(msg, " for flag -", " for --", 1)
}

// nearestOption is the option of fs most like name (as "-name"), or "".
func nearestOption(fs *flag.FlagSet, name string) string {
	var known []string
	fs.VisitAll(func(f *flag.Flag) {
		if len(f.Name) > 1 {
			known = append(known, f.Name)
		}
	})
	return editdist.Closest(strings.TrimLeft(name, "-"), known)
}

// parseFlags parses fs, mapping parsing errors to exit codes. It returns the
// exit code, whether parsing succeeded, and the positional arguments.
func parseFlags(fs *flag.FlagSet, args []string, stderr io.Writer) (int, bool, []string) {
	fs.SetOutput(io.Discard) // it would print every option after an error
	fs.Usage = func() {}
	if err := fs.Parse(args); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			return usageError(stderr, "%s", flagProblem(fs, err)), false, nil
		}
		fs.SetOutput(stderr)
		fmt.Fprintf(stderr, "usage: %s\n\n", fs.Name())
		fs.PrintDefaults()
		return exitOK, false, nil
	}
	return exitOK, true, fs.Args()
}

// usageError prints a usage message and returns exitUsage. Not inlined, as
// signalContext.
//
//go:noinline
func usageError(stderr io.Writer, format string, args ...any) int {
	say(stderr, "onlybash: "+format+"\n", args...)
	return exitUsage
}

// fail prints err and returns exitError. API errors already carry context.
// Not inlined, as signalContext.
//
//go:noinline
func fail(stderr io.Writer, err error) int {
	say(stderr, "onlybash: %v\n", err)
	return exitError
}

// emitJSON writes v as indented JSON.
func emitJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// printTable writes an aligned table. It is column-aligned for terminals but
// remains plain text when piped.
func printTable(w io.Writer, headers []string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(headers, "\t"))
	for _, row := range rows {
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	_ = tw.Flush()
}

// style controls minimal ANSI decoration for human-readable output.
type style struct {
	enabled bool
}

// newStyle enables colour only on a terminal and when NO_COLOR is unset.
func newStyle(w io.Writer) style {
	if os.Getenv("NO_COLOR") != "" {
		return style{}
	}
	f, ok := termtext.File(w)
	if !ok {
		return style{}
	}
	fi, err := f.Stat()
	if err != nil {
		return style{}
	}
	return style{enabled: fi.Mode()&os.ModeCharDevice != 0}
}

func (s style) dim(text string) string {
	if !s.enabled {
		return text
	}
	return "\x1b[2m" + text + "\x1b[0m"
}

func (s style) bold(text string) string {
	if !s.enabled {
		return text
	}
	return "\x1b[1m" + text + "\x1b[0m"
}

func (s style) accent(text string) string {
	if !s.enabled {
		return text
	}
	return "\x1b[38;5;205m" + text + "\x1b[0m"
}

// daemonManager is the per-user daemon for this OnlyBash home.
//
//go:noinline
func daemonManager() daemon.Manager {
	return daemon.Manager{Home: config.Home(), Version: version}
}

// daemonClient connects to the per-user daemon, starting it on demand. A
// daemon from another build is replaced (PRD-052): at once when nothing
// runs in it, else it is asked to make way once idle, and keeps serving
// until then. settings daemonAutoUpgrade "prompt" or "off" only says so.
func daemonClient(ctx context.Context) (*client.Client, error) {
	mgr := daemonManager()
	first := mgr
	if os.Getenv("ONLYBASH_QUIET") == "" {
		first.Notice = func(text string) { fmt.Fprintln(os.Stderr, "⚠ "+text) }
	}
	c, lock, err := first.Connect(ctx, "onlybash")
	if err != nil {
		return nil, err
	}
	tellRebuilt(filepath.Join(mgr.Home, "daemon"), first.Notice)
	c = upgradeDaemon(ctx, mgr, c, lock, os.Stderr)
	warnNetwork(ctx, os.Stderr)
	key, err := mgr.ControlKey()
	if err != nil {
		return c, nil
	}
	// Reconnecting finds the daemon again, starting the newer one after a
	// handover: refusals are retried and /restart-daemon rebinds (PRD-052).
	options := []client.Option{client.WithToken(key), client.WithReconnect(func(ctx context.Context) (string, error) {
		nc, _, err := mgr.Connect(ctx, "onlybash")
		if err != nil {
			return "", err
		}
		return nc.BaseURL(), nil
	}), client.WithRecover(func(ctx context.Context) (string, error) {
		nc, err := mgr.Recover(ctx, "onlybash")
		if err != nil {
			return "", err
		}
		return nc.BaseURL(), nil
	})}
	if inAgentsCommand() {
		options = append(options, client.InsideTurn())
	}
	return client.New(c.BaseURL(), options...), nil
}

// tellRebuilt tells once that a daemon had to rebuild the list of conversations.
func tellRebuilt(dir string, tell func(string)) {
	r := store.ReadRebuilt(dir)
	if r == nil || r.Told || tell == nil {
		return
	}
	tell(r.String())
	r.Told = true
	r.Write(dir)
}

// rebuiltSince is what tellRebuilt told since before, for the terminal's screen,
// which hides what went to stderr.
func rebuiltSince(dir string, before *store.Rebuilt) string {
	r := store.ReadRebuilt(dir)
	if r == nil || before != nil && before.Told && before.At.Equal(r.At) {
		return ""
	}
	tellRebuilt(dir, func(string) {}) // it is told now, also with ONLYBASH_QUIET
	return r.String()
}

// ownBuildID is this binary's build id, computed once.
var ownBuildID = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return daemon.BuildID(exe)
})

// upgradeDaemon replaces a daemon that runs another build, as daemonClient
// describes, and returns the client to use.
func upgradeDaemon(ctx context.Context, mgr daemon.Manager, c *client.Client, lock *daemon.Lock, w io.Writer) *client.Client {
	if !daemon.Stale(lock, version, ownBuildID) {
		return c
	}
	quiet := os.Getenv("ONLYBASH_QUIET") != ""
	mode := "idle"
	if cfg := loadedConfig(); cfg != nil && cfg.DaemonAutoUpgrade != "" {
		mode = cfg.DaemonAutoUpgrade
	}
	from := lock.Version
	if from == version && lock.BuildID != "" {
		from += " (" + lock.BuildID[:min(7, len(lock.BuildID))] + ")"
	}
	if inAgentsCommand() {
		// The daemon would wait for the turn that waits for this command, or
		// end below it. A later start switches.
		if !quiet && mode != "off" {
			say(w, "⚠ the daemon runs %s (this is %s); a command that OnlyBash runs does not switch it\n", from, version)
		}
		return c
	}
	info, err := c.RuntimeInfo(ctx)
	idle := err == nil && info.RunningTasks == 0 && info.BackgroundShells == 0
	if mode == "idle" && idle {
		if _, err := mgr.Restart(ctx, "onlybash"); err == nil {
			if nc, _, err := mgr.Connect(ctx, "onlybash"); err == nil {
				if !quiet {
					fmt.Fprintf(w, "↻ daemon upgraded %s → %s\n", from, version)
				}
				return nc
			}
		}
		// The restart failed: fall through to the notice; Connect will
		// start a daemon on the next call if this one went away.
		if nc, _, err := mgr.Connect(ctx, "onlybash"); err == nil {
			c = nc
		}
		return c
	}
	if mode == "idle" && err == nil && info.BackgroundShells == 0 {
		// Switches once idle; older daemons 404. Not while a background
		// shell runs: up to v0.8.156 a daemon then takes no prompt until
		// it ends (card #209). A later start finds the daemon idle.
		_ = c.Handover(ctx)
	}
	if quiet || mode == "off" {
		return c
	}
	busy := ""
	if err == nil {
		busy = fmt.Sprintf(" with %d %s and %d %s running", info.RunningTasks, plural(info.RunningTasks, "task", "tasks"), info.BackgroundShells, plural(info.BackgroundShells, "background shell", "background shells"))
	}
	switch mode {
	case "idle":
		say(w, "⚠ the daemon runs %s (this is %s)%s; it will switch when idle · `onlybash restart` switches now\n", from, version, busy)
	default:
		say(w, "⚠ the daemon runs %s (this is %s)%s; `onlybash restart` switches\n", from, version, busy)
	}
	return c
}

// warnDropped says which keys of the project's settings files are not used,
// because a repository could have set them.
func warnDropped(stderr io.Writer) {
	for _, d := range config.DroppedSettings() {
		say(stderr, "⚠ %s\n", d)
	}
}

// warnUnused says so when key, just written to the settings file at path, is
// not used there.
func warnUnused(stderr io.Writer, path, key string) {
	for _, d := range config.DroppedSettings() {
		if d.Path == path && d.Has(key) {
			say(stderr, "⚠ %s\n", d)
		}
	}
}

// loadedConfig is config.Load's result, read once per process. A broken
// settings file leaves it nil, and callers fall back to the environment.
var loadedConfig = sync.OnceValue(readConfig)

func readConfig() *config.Config {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	return cfg
}

// defaultModel resolves the model for ephemeral agents: environment,
// settings.json, then the provider's registry default.
func defaultModel() string {
	if cfg := loadedConfig(); cfg != nil {
		return cfg.Model // may be empty: the server then picks from the catalogue
	}
	return os.Getenv("ONLYBASH_MODEL")
}

// defaultProvider resolves the provider for ephemeral agents.
func defaultProvider() string {
	if cfg := loadedConfig(); cfg != nil {
		return cfg.Provider
	}
	return envOr("ONLYBASH_PROVIDER", "anthropic")
}

// ensureAgent returns agentID, or finds (preferring the oldest) an ephemeral
// CLI agent for the run's provider, model and runtime, creating one only when
// none exists. It is used by `onlybash run`, `chat` and `task submit` so they
// work without prior setup, and repeated launches do not pile up agent records
// (PRD-035).
func ensureAgent(ctx context.Context, c *client.Client, agentRef, model, provider, mode string) (string, error) {
	if agentRef != "" {
		return resolveAgent(ctx, c, agentRef)
	}
	if model == "" && (provider == "" || strings.EqualFold(provider, defaultProvider())) {
		model = defaultModel()
	}
	if provider == "" {
		provider = defaultProvider()
	}
	exec := coreDefaultExecution(mode)
	labels := map[string]string{"auto": "true", "auto_kind": "cli"}

	// oldestMatch is the first auto CLI agent this run can use: same
	// provider, model (when one was asked for; an empty model is resolved by
	// the server, so it matches any) and runtime. ListAgents is oldest-first.
	oldestMatch := func() (*core.Agent, error) {
		agents, err := c.ListAgents(ctx, client.AgentListFilter{Labels: labels})
		if err != nil {
			return nil, err
		}
		for _, a := range agents {
			if a.Provider != provider {
				continue
			}
			if model != "" && a.Model != model {
				continue
			}
			if a.Runtime != "" && a.Runtime != core.RuntimeFreehand {
				continue
			}
			return a, nil
		}
		return nil, nil
	}
	if a, err := oldestMatch(); err != nil {
		return "", errs.Errorf("list ephemeral agents: %w", err)
	} else if a != nil {
		return a.ID, nil
	}
	ag, err := c.CreateAgent(ctx, client.AgentCreate{
		Name:      "onlybash-cli",
		Model:     model,
		Provider:  provider,
		Runtime:   "freehand",
		Execution: exec,
		Labels:    labels,
	})
	if err != nil {
		var api *client.APIError
		if errors.As(err, &api) && api.Code == "no_model" {
			return "", errors.New(api.Message) // what to do, for the person
		}
		return "", errs.Errorf("create ephemeral agent: %w", err)
	}
	// Concurrent launches may each have created one: every launch reuses the
	// oldest, and a loser deletes its own record while nothing uses it yet.
	// The result converges to one agent per configuration without a lock,
	// and a failed re-list keeps the agent this run created (PRD-035).
	if a, lerr := oldestMatch(); lerr == nil && a != nil && a.ID != ag.ID {
		if agentUnreferenced(ctx, c, ag.ID) {
			_ = c.DeleteAgent(ctx, ag.ID)
		}
		return a.ID, nil
	}
	return ag.ID, nil
}

// agentUnreferenced reports whether no session or task references agentID
// yet (a just-created agent cannot have approvals). On a read error it
// reports false: keeping an agent for the reaper is better than deleting one
// under a run that is starting.
func agentUnreferenced(ctx context.Context, c *client.Client, agentID string) bool {
	sessions, err := c.ListSessions(ctx, map[string]string{"agent_id": agentID, "limit": "1"})
	if err != nil || len(sessions) > 0 {
		return false
	}
	tasks, err := c.ListTasks(ctx, map[string]string{"agent_id": agentID, "limit": "1"})
	if err != nil || len(tasks) > 0 {
		return false
	}
	return true
}

// resolveAgent accepts an agent id or a unique agent name and returns the id.
func resolveAgent(ctx context.Context, c *client.Client, ref string) (string, error) {
	if ag, err := c.GetAgent(ctx, ref); err == nil {
		return ag.ID, nil
	} else if !client.IsNotFound(err) {
		return "", err
	}
	agents, err := c.ListAgents(ctx, client.AgentListFilter{Name: ref})
	if err != nil {
		return "", err
	}
	switch len(agents) {
	case 0:
		return "", errs.Errorf("agent %q not found", ref)
	case 1:
		return agents[0].ID, nil
	default:
		return "", errs.Errorf("agent name %q is ambiguous (%d matches); use the id", ref, len(agents))
	}
}

// humanTokens formats a token count compactly ("950", "12.4k", "1.2M").
func humanTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// joinPrompt joins trailing positional arguments into one prompt string.
func joinPrompt(args []string) string {
	return strings.TrimSpace(strings.Join(args, " "))
}

// coreDefaultExecution builds an execution configuration for an ephemeral
// agent, applying the requested autonomy mode.
func coreDefaultExecution(mode string) core.ExecutionConfig {
	exec := core.DefaultExecutionConfig()
	if mode != "" {
		if m, err := core.ParseAutonomyMode(mode); err == nil {
			exec.Mode = m
		}
	}
	return exec
}

// formatTime renders a timestamp compactly, or "-" when zero.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

// sortedKeys returns map keys in sorted order for deterministic output.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// atoi parses a decimal flag value, returning 0 on error.
func atoi(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return n
}
