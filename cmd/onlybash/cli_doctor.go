package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/netenv"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/shell"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/tui"
)

func init() {
	subcommands["doctor"] = runDoctor
}

// runDoctor is `onlybash doctor`, after Claude Code's: what is installed,
// whether every settings file parses, whether the daemon answers, and
// whether the default provider is configured and reachable.
func runDoctor(args []string, stdout, stderr io.Writer) int {
	var issues []string
	fmt.Fprintln(stdout, "OnlyBash doctor")
	fmt.Fprintln(stdout)
	fmt.Fprintf(stdout, "Running: %s\nCommit: %s\nPlatform: %s-%s\n", version, commit, goruntime.GOOS, goruntime.GOARCH)
	if exe, err := os.Executable(); err == nil {
		fmt.Fprintf(stdout, "Path: %s\n", exe)
	}
	fmt.Fprintf(stdout, "Home: %s\n", config.Home())

	fmt.Fprintln(stdout, "\nAccount")
	if a, err := account.Current(config.Home()); errors.Is(err, account.ErrSignedOut) {
		fmt.Fprintln(stdout, "- Not signed in, which is optional (onlybash login)")
	} else if err != nil {
		fmt.Fprintf(stdout, "- %v (onlybash login)\n", err)
	} else {
		fmt.Fprintf(stdout, "- Signed in as %s, %s, %s\n", a, a.Method(), a.Until())
		if soon := a.EndsSoon(time.Now()); soon != "" {
			issues = append(issues, soon)
		}
		if err := account.EnvProblem(); err != nil {
			issues = append(issues, err.Error()) // the stored login is used
		}
	}

	fmt.Fprintln(stdout, "\nSettings")
	for _, p := range append([]string{config.ManagedSettingsPath()}, config.SettingsPaths()...) {
		data, err := config.ReadSettingsFile(p)
		switch {
		case os.IsNotExist(err):
			continue
		case err != nil:
			issues = append(issues, fmt.Sprintf("%s can't be read: %v", p, err))
			fmt.Fprintf(stdout, "- %s: unreadable\n", p)
		default:
			if perr := config.CheckSettingsFile(p, data); perr != nil {
				issues = append(issues, fmt.Sprintf("%s: %v", p, perr))
				fmt.Fprintf(stdout, "- %s: invalid (%v)\n", p, perr)
			} else {
				fmt.Fprintf(stdout, "- %s: OK\n", p)
			}
		}
	}
	fileIssues := len(issues)
	st, err := config.LoadSettings()
	if err != nil {
		if len(issues) == fileIssues && fileIssues == 0 {
			issues = append(issues, "settings: "+err.Error())
		}
		st = config.BuiltinSettings()
	}

	if st.AgentDefinitions == nil || *st.AgentDefinitions {
		wd, _ := os.Getwd()
		pluginsOn, _ := config.Plugins(wd)
		set := agentdefs.Discover(append(config.AgentRoots(wd), agentdefs.PluginRoots(pluginsOn)...))
		if len(set.Definitions)+len(set.Problems) > 0 {
			fmt.Fprintln(stdout, "\nAgent files")
			fmt.Fprintf(stdout, "- %d usable, %d not\n", len(set.Definitions), len(set.Problems))
			if n := agentdefs.ListTokens(set.Definitions); n > agentdefs.AdviceTokens {
				issues = append(issues, fmt.Sprintf("the descriptions of the agents take about %d tokens of every request, more than %d: the last ones are sent by name only. Shorten them, and move details below the header, which is read only when the agent runs", n, agentdefs.AdviceTokens))
			}
		}
		for _, d := range set.Definitions {
			for _, w := range d.Warnings {
				fmt.Fprintf(stdout, "- %s: %s\n", d.Path, w)
			}
		}
		for _, p := range set.Problems {
			issues = append(issues, p.String())
		}
	}
	wd, _ := os.Getwd()
	issues = append(issues, printSkills(stdout, wd)...)
	if dead := tui.DeadRules(tui.RuleSources{Dir: wd}); len(dead) > 0 {
		fmt.Fprintln(stdout, "\nWithout effect")
		for _, d := range dead {
			fmt.Fprintf(stdout, "- %s\n", d.Text)
		}
	}
	if p := tui.KeybindingProblems(); len(p) > 0 {
		fmt.Fprintln(stdout, "\nIn keybindings.json without effect")
		for _, l := range p {
			fmt.Fprintf(stdout, "- %s\n", l)
		}
	}
	if p := hookProblems(); len(p) > 0 {
		// Not issues: hooks waiting for a decision are as they should be.
		fmt.Fprintln(stdout, "\nHooks that do not run (onlybash hooks list)")
		for _, l := range p {
			fmt.Fprintf(stdout, "- %s\n", l)
		}
	}

	fmt.Fprintln(stdout, "\nDaemon")
	mgr := daemonManager()
	ds := mgr.Status(context.Background())
	switch {
	case ds.Lock == nil:
		fmt.Fprintln(stdout, "- not running (it starts with the next `onlybash`)")
	case !ds.Running:
		fmt.Fprintf(stdout, "- pid %d alive but not answering at %s\n", ds.Lock.PID, ds.Lock.URL)
		issues = append(issues, "the daemon does not answer: `onlybash restart` starts a fresh one")
	default:
		fmt.Fprintf(stdout, "- running: pid %d, %s, %s\n", ds.Lock.PID, ds.Lock.Version, ds.Lock.URL)
		if ds.Lock.Version != version {
			issues = append(issues, fmt.Sprintf("the daemon runs %s, this binary is %s: `onlybash restart` switches it", ds.Lock.Version, version))
		}
	}
	if e := mgr.LastEnding(); e != nil {
		fmt.Fprintf(stdout, "- The last daemon to end unexpectedly: %s, version %s\n  %s\n", e.At.Local().Format("2006-01-02 15:04:05"), e.Version, e)
		if e.Reason != "" {
			fmt.Fprintf(stdout, "  Reason: %s\n", e.Reason)
		}
	}

	issues = append(issues, printWeb(context.Background(), stdout)...)
	issues = append(issues, printHosts(context.Background(), stdout)...)
	for _, kept := range store.KeptJournals(filepath.Join(mgr.Home, "daemon", "state.json")) {
		issues = append(issues, "a journal that belonged to another list of conversations is kept as "+kept+": the last changes before that may be missing. When you miss nothing, delete it")
	}

	for _, kept := range store.KeptDamaged(filepath.Join(mgr.Home, "daemon", "state.json")) {
		issues = append(issues, "a damaged list of conversations is kept as "+kept+". It can hold what you deleted since: when you miss nothing in --resume, delete it")
	}

	executor := firstNonEmptyStr(os.Getenv("ONLYBASH_EXECUTOR"), st.Executor)
	confined, network := sandbox.Describe(strings.ToLower(executor), st.Sandbox.ModeName(), st.SandboxNetworkOn())
	fmt.Fprintf(stdout, "\nCommands\n- Sandbox: %s\n- Network: %s\n", confined, network)
	if goruntime.GOOS == "windows" && !strings.EqualFold(executor, "docker") {
		fmt.Fprintf(stdout, "- Shell: %s\n", shell.Path())
		issues = append(issues, shellWarning()...)
	}
	if confined == st.Sandbox.ModeName() && st.Sandbox.On() {
		backend := firstNonEmptyStr(st.Sandbox.Backend, sandbox.BackendAuto)
		abi := sandbox.LandlockABI()
		fmt.Fprintf(stdout, "- Backend: %s · Landlock ABI %d\n", backend, abi)
		result, issue := sandboxTest(st, trySandbox(context.Background(), st))
		fmt.Fprintln(stdout, "- Test: "+result)
		if issue != "" {
			issues = append(issues, issue)
		}
		if st.Sandbox.AutoAllowed() && backend == sandbox.BackendLandlock {
			fmt.Fprintln(stdout, "- Limit: sandbox.autoAllow is ignored with the landlock backend, which does not protect .onlybash and .git/hooks")
		}
		if abi < 6 {
			fmt.Fprintln(stdout, "- Limit: commands can signal your other processes (needs Landlock ABI 6, Linux 6.12)")
		}
		if st.SandboxNetworkOn() {
			fmt.Fprintln(stdout, "- Limit: Unix sockets made after a command starts are not hidden from it")
		}
	}

	cfg, err := config.Load() // sets the variables of the settings' "env" too
	for _, name := range config.UnreadNumbers() {
		issues = append(issues, name+" is not a number that can be read, so it counts as not set (write it as 64000, 64_000 or 64e3)")
	}
	issues = append(issues, printNetwork(stdout, ds.Lock)...)
	issues = append(issues, printTelemetry(stdout, ds.Lock)...)
	printUnsetMCP(stdout, wd)

	home := config.Home()
	data := home
	if err == nil {
		if abs, aerr := filepath.Abs(cfg.DataDir); aerr == nil {
			data = abs
		}
	}
	issues = append(issues, printDisk(stdout, home, data, diskMuch)...)

	fmt.Fprintln(stdout, "\nProvider")
	if err != nil {
		fmt.Fprintln(stdout, "- not tested: correct the settings first")
		if len(issues) == 0 {
			issues = append(issues, err.Error())
		}
	} else {
		issues = append(issues, checkProvider(cfg, ds.Running, stdout)...)
	}

	fmt.Fprintln(stdout)
	if len(issues) == 0 {
		fmt.Fprintln(stdout, "No installation issues found.")
		return exitOK
	}
	fmt.Fprintf(stdout, "%d issue(s) found:\n", len(issues))
	for _, i := range issues {
		fmt.Fprintf(stdout, "- %s\n", i)
	}
	return exitError
}

// checkProvider tests the provider in use the way a turn uses it, without
// asking a model anything, and returns its problems in the words a turn uses.
func checkProvider(cfg *config.Config, daemonRuns bool, stdout io.Writer) []string {
	if p := cfg.ProviderProblem(cfg.Provider); p != "" {
		fmt.Fprintf(stdout, "- %s: not ready\n", cfg.Provider)
		return []string{p}
	}
	_, ps, _ := cfg.LookupProvider(cfg.Provider)
	fmt.Fprintf(stdout, "- %s (%s API) · model %s\n", cfg.Provider, cfg.Wire, firstNonEmptyStr(cfg.Model, "(the first one it lists)"))
	source := firstNonEmptyStr(strings.TrimPrefix(cfg.KeySource, "$"), "not required")
	if strings.EqualFold(ps.Auth, "chatgpt-oauth") {
		source = "onlybash auth login"
	} else if place := cfg.CloudPlace(cfg.Provider); place != "" {
		source = place
	}
	fmt.Fprintf(stdout, "- credentials: %s\n", source)
	fmt.Fprintf(stdout, "- a refused request: %s\n", model.RetryLimits())
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	var issues []string
	if daemonRuns {
		// The daemon has the keys it started with, not this shell's.
		if cat := daemonCatalog(ctx); cat != nil {
			for _, e := range cat.Providers {
				if e.Name == cfg.Provider && !e.Configured && !e.Local {
					issues = append(issues, "The running daemon has no key for "+cfg.Provider+". Give it this one: onlybash restart")
				}
			}
		}
	}
	if !ps.Discover() {
		if cfg.BaseURL != "" {
			line, bad := probe(cfg.Provider, cfg.BaseURL)
			fmt.Fprintf(stdout, "- %s: %s\n", cfg.BaseURL, line)
			if bad {
				issues = append(issues, line)
			}
		}
		return issues
	}
	start := time.Now()
	list, err := model.ListModelInfo(ctx, cfg.ProviderConfig())
	ids := make([]string, len(list))
	for i, m := range list {
		if ids[i] = m.ID; m.NoTools && m.ID == cfg.Model {
			issues = append(issues, cfg.Provider+" says that the model "+m.ID+" takes no tools, and OnlyBash needs them. Pick another with /model, or start with onlybash --model ID.")
		}
	}
	var p *model.Problem
	switch {
	case errors.As(err, &p) && p.NoAPI():
		// Some gateways answer turns but list no models.
		fmt.Fprintf(stdout, "- model list: none. If turns fail too: %v\n", err)
	case err != nil:
		fmt.Fprintln(stdout, "- model list: failed")
		return append(issues, err.Error())
	default:
		fmt.Fprintf(stdout, "- model list: %d models in %d ms\n", len(ids), max(0, time.Since(start).Milliseconds()))
		if len(ids) > 0 && cfg.Model != "" && !slices.Contains(ids, cfg.Model) {
			fmt.Fprintf(stdout, "- model %s is not in that list. If turns fail: pick another with /model, or start with onlybash --model ID.\n", cfg.Model)
		}
	}
	if len(ids) == 0 && cfg.Model == "" && len(ps.Models) == 0 {
		issues = append(issues, cfg.Provider+" lists no models. Name one: onlybash --model ID · or for every start: onlybash config set model ID")
	}
	fmt.Fprintln(stdout, "- not tested: credit and limits. Only a real request shows them: onlybash -p hi")
	return issues
}

// daemonCatalog asks the running daemon for its providers; nil when it does
// not answer. It neither starts nor replaces a daemon.
func daemonCatalog(ctx context.Context) *client.ModelCatalog {
	m := daemonManager()
	st := m.Status(ctx)
	key, err := m.ControlKey()
	if err != nil || !st.Running {
		return nil
	}
	cat, _ := client.New(st.Lock.URL, client.WithToken(key)).ListModels(ctx)
	return cat
}

// probe times one GET of the API root, as Claude Code's doctor does for
// api.anthropic.com. Any HTTP answer means the server is reachable.
func probe(name, base string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base, nil)
	if err != nil {
		return err.Error(), true
	}
	start := time.Now()
	resp, err := (&http.Client{Transport: netenv.Default()}).Do(req)
	if err != nil {
		return model.ExplainConnection(model.ProviderConfig{Name: name}, err).Error(), true
	}
	_ = resp.Body.Close()
	return fmt.Sprintf("answered HTTP %d in %d ms", resp.StatusCode, time.Since(start).Milliseconds()), false
}
