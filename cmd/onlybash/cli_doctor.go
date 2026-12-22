package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/sandbox"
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

	fmt.Fprintln(stdout, "\nSettings")
	for _, p := range append([]string{config.ManagedSettingsPath()}, config.SettingsPaths()...) {
		data, err := os.ReadFile(p)
		switch {
		case os.IsNotExist(err):
			continue
		case err != nil:
			issues = append(issues, fmt.Sprintf("%s can't be read: %v", p, err))
			fmt.Fprintf(stdout, "- %s: unreadable\n", p)
		default:
			if perr := config.CheckSettings(data); perr != nil {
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
		home, _ := os.UserHomeDir()
		wd, _ := os.Getwd()
		pluginsOn, _ := config.Plugins(wd)
		set := agentdefs.Discover(append(agentdefs.Roots(config.Home(), home, wd), agentdefs.PluginRoots(pluginsOn)...))
		if len(set.Definitions)+len(set.Problems) > 0 {
			fmt.Fprintln(stdout, "\nAgent files")
			fmt.Fprintf(stdout, "- %d usable, %d not\n", len(set.Definitions), len(set.Problems))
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
	if p := hookProblems(); len(p) > 0 {
		// Not issues: hooks waiting for a decision are as they should be.
		fmt.Fprintln(stdout, "\nHooks that do not run (onlybash hooks list)")
		for _, l := range p {
			fmt.Fprintf(stdout, "- %s\n", l)
		}
	}

	fmt.Fprintln(stdout, "\nDaemon")
	ds := daemonManager().Status(context.Background())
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

	executor := firstNonEmptyStr(os.Getenv("ONLYBASH_EXECUTOR"), st.Executor)
	confined, network := sandbox.Describe(strings.ToLower(executor), st.Sandbox.ModeName(), st.SandboxNetworkOn())
	fmt.Fprintf(stdout, "\nCommands\n- Sandbox: %s\n- Network: %s\n", confined, network)
	if confined == st.Sandbox.ModeName() && st.Sandbox.On() {
		backend := firstNonEmptyStr(st.Sandbox.Backend, sandbox.BackendAuto)
		abi := sandbox.LandlockABI()
		fmt.Fprintf(stdout, "- Backend: %s · Landlock ABI %d\n", backend, abi)
		if err := trySandbox(context.Background(), st); err != nil {
			fmt.Fprintln(stdout, "- Test: failed, so no command can run")
			issues = append(issues, err.Error())
		} else {
			fmt.Fprintln(stdout, "- Test: commands are confined")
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

	fmt.Fprintln(stdout, "\nProvider")
	name := firstNonEmptyStr(os.Getenv("ONLYBASH_PROVIDER"), st.Provider)
	key, p, ok := st.LookupProvider(name)
	switch {
	case name == "":
		fmt.Fprintln(stdout, "- none chosen")
		issues = append(issues, "no provider is chosen: run `onlybash` and pick one with /model, or set \"provider\" in settings")
	case !ok:
		fmt.Fprintf(stdout, "- %s: not defined\n", name)
		issues = append(issues, fmt.Sprintf("provider %q is not defined in settings", name))
	default:
		model := firstNonEmptyStr(os.Getenv("ONLYBASH_MODEL"), st.Model, p.Model)
		fmt.Fprintf(stdout, "- %s (%s API) · model %s\n", key, firstNonEmptyStr(p.API, "openai"), firstNonEmptyStr(model, "(the provider's default)"))
		if cred := credentialSource(key, p); cred != "" {
			fmt.Fprintf(stdout, "- credentials: %s\n", cred)
		} else {
			fmt.Fprintln(stdout, "- credentials: none found")
			issues = append(issues, fmt.Sprintf("no credentials for %s: `onlybash auth login %s`, or set one of %s", key, key, strings.Join(firstNonEmptyList(p.APIKeyEnv, []string{"ONLYBASH_API_KEY"}), ", ")))
		}
		if base := firstNonEmptyStr(os.Getenv("ONLYBASH_BASE_URL"), p.BaseURL); base != "" {
			line, bad := probe(base)
			fmt.Fprintf(stdout, "- %s: %s\n", base, line)
			if bad {
				issues = append(issues, fmt.Sprintf("%s: %s", base, line))
			}
		}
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

// credentialSource says where the provider's key would come from, or "".
func credentialSource(key string, p config.ProviderSettings) string {
	switch p.Auth {
	case "none", "optional":
		return "not required"
	}
	if os.Getenv("ONLYBASH_API_KEY") != "" {
		return "ONLYBASH_API_KEY"
	}
	for _, env := range p.APIKeyEnv {
		if os.Getenv(env) != "" {
			return env
		}
	}
	if p.APIKeyHelper != "" {
		return "apiKeyHelper"
	}
	if p.APIKey != "" {
		return "apiKey in settings"
	}
	if _, ok, _ := auth.NewStore(config.Home()).Get(key); ok {
		return "onlybash auth login"
	}
	return ""
}

// probe times one GET of the API root, as Claude Code's doctor does for
// api.anthropic.com. Any HTTP answer means the server is reachable.
func probe(base string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base, nil)
	if err != nil {
		return err.Error(), true
	}
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "no answer (" + err.Error() + ")", true
	}
	_ = resp.Body.Close()
	return fmt.Sprintf("answered HTTP %d in %d ms", resp.StatusCode, time.Since(start).Milliseconds()), false
}

func firstNonEmptyList(a, b []string) []string {
	if len(a) > 0 {
		return a
	}
	return b
}
