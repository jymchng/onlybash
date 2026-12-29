package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/tui"
)

func init() { subcommands["config"] = runConfig }

const configUsage = `Usage:
  onlybash config                    Show the effective configuration and where it comes from
  onlybash config init [--print]     Write an annotated starter ~/.onlybash/settings.json; if one exists,
                                     write the annotated example to ~/.onlybash/settings.example.json instead
  onlybash config providers          List known providers and whether a key is available
  onlybash config add-provider NAME --api openai|responses|anthropic --base-url URL [--auth none]
                                     [--key-env VAR | --key-helper CMD] [--model ID] [--local] [--use]
                                     Define a provider in one step, check it and list its /models
  onlybash config get KEY            The value in effect and every settings file that sets it
  onlybash config set [--user|--project|--local] KEY VALUE
                                     Set a value (default --user: ~/.onlybash/settings.json; --project:
                                     ./.onlybash/settings.json; --local: ./.onlybash/settings.local.json).
                                     Unknown keys and invalid values are refused, nothing is written
  onlybash config unset [--user|--project|--local] KEY
                                     Remove a value
  onlybash config check              Check every settings file and the configuration they make
  onlybash config env [--all]        Environment variables OnlyBash reads (Claude Code's included)
                                     and which are set; --all maps every Claude Code variable
  onlybash config path               Print the user settings file path
A running daemon uses a change from the next turn on; for the few settings it reads only at its
start, config set says so: onlybash restart.

Keys (camelCase, as in Claude Code's settings.json):
  provider, model, mode, server, apiToken, apiAddr, dataDir, executor, sandboxImage,
  sandboxNetwork, sandbox.mode (off|read-only|workspace-write; user and managed files only), transport, natsUrl, dbUrl, logLevel, logFormat, daemonIdleMinutes,
  autoCompact (autoCompactEnabled), autoCompactTokens, promptCaching, promptCacheTTL,
  compactMethod (text|warm), compactKeepTokens, webSearch (default|provider),
  effortLevel (low|medium|high|xhigh), modelSettings.MODEL.effortLevel (what /effort saves)
  fileSnapshots, repeatCallNotice ([3,5,8]: mark identical tool calls in a row; off by default)
  preferredNotifChannel (auto|terminal_bell|iterm2|iterm2_with_bell|ghostty|kitty|notifications_disabled)
  maxOutputTokens, apiKeyHelper, awsAuthRefresh, awsCredentialExport, gcpAuthRefresh,
  availableModels (["prefix*", "id"]: what /model offers)
  permissions.allow|ask|deny     rules: Bash(npm run *), Read(./.env), Edit(src/**),
                                 WebFetch(domain:x.com), mcp__server__tool
  permissions.defaultMode        auto|default|acceptEdits|plan|dontAsk|bypassPermissions
  permissions.disableBypassPermissionsMode, permissions.disableAutoMode   "disable"
  permissions.denyInsteadOfPrompting   true: refuse what would ask (user and managed files only)
  modelPricing.MODEL             {"input":3,"output":15,"cacheRead":0.3,"cacheWrite":3.75}
                                 USD per million tokens (also providers.NAME.modelPricing);
                                 "peak" adds rates by hour (docs/configuration.md)
  env.NAME                       environment variable for OnlyBash and its agents
  mcpServers.NAME                an MCP server entry (JSON); see "onlybash mcp help"
  enableAllProjectMcpServers, enabledMcpjsonServers, disabledMcpjsonServers
                                 approve project (.mcp.json) MCP servers
  disabledMcpServers             other MCP servers that are off
  providers.NAME.FIELD           define or override a provider. FIELD: title, api
                                 (openai|responses|anthropic|codex), baseUrl, auth (apiKey|optional|
                                 none|chatgpt-oauth|aws-sigv4|google-oauth|azure), apiVersion, apiKey, apiKeyEnv, apiKeyHelper,
                                 authHeader, headers.NAME, model, models, discoverModels,
                                 modelPricing, aliases, local, hidden, disabled
                                 discoverModels true: /model lists <baseUrl>/models.
                                 OnlyBash builds in no model names: with no "model" set,
                                 the first model /models returns is the default.
Every other Claude Code settings.json key is accepted and ignored (` + "`onlybash config`" + ` lists them).
VALUE is JSON when it parses as a JSON literal (true, 5, ["a","b"]), else a string.

Settings files (highest precedence first; environment variables beat them all):
  managed-settings.json (/etc/onlybash, /Library/Application Support/OnlyBash, C:\ProgramData\OnlyBash)
  ./.onlybash/settings.local.json   ./.onlybash/settings.json   ~/.onlybash/settings.json
  built-in provider definitions

Examples:
  onlybash config add-provider gw --api anthropic --base-url http://localhost:4000 --auth none --use
  onlybash config set provider openrouter
  onlybash config set env.HTTPS_PROXY http://proxy:3128
  onlybash config set providers.gw.api openai
  onlybash config set providers.gw.baseUrl http://localhost:4000/v1
  onlybash config set providers.gw.discoverModels true
  onlybash config set provider gw
  onlybash config set model MODEL-ID-FROM-/model
  onlybash config set permissions.deny '["Read(./.env)"]'`

// runConfig implements `onlybash config`.
func runConfig(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "show" {
		return configShow(stdout, stderr)
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, configUsage)
		return exitOK
	case "path":
		fmt.Fprintln(stdout, config.SettingsPath())
		return exitOK
	case "providers":
		return configProviders(stdout, stderr)
	case "init":
		return configInit(args[1:], stdout, stderr)
	case "env":
		return configEnv(args[1:], stdout, stderr)
	case "set", "unset", "get":
		return configEdit(args[0], args[1:], stdout, stderr)
	case "check":
		return configCheck(stdout, stderr)
	case "add-provider":
		return configAddProvider(args[1:], stdout, stderr)
	default:
		return usageError(stderr, "config: unknown subcommand %s%s\n\n%s", auth.Shown(args[0]), didYouMean("config", args[0]), configUsage)
	}
}

func configShow(stdout, stderr io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		return configCheck(stdout, stderr) // which file, and what is wrong
	}
	r := cfg.Redacted()
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	row := configRows(tw)
	files := "none (built-in defaults; `onlybash config init` writes a starter file)"
	if len(cfg.SettingsFiles) > 0 {
		files = strings.Join(cfg.SettingsFiles, ", ")
	}
	row("settings", files)
	row("provider", r.Provider+"  (api "+r.Wire+")")
	row("model", r.Model)
	row("baseUrl", r.BaseURL)
	key := "missing"
	switch {
	case cfg.APIKey != "":
		key = "set (from " + cfg.KeySource + ")"
	case cfg.Configured(cfg.Provider):
		key = "not required"
	}
	row("apiKey", key)
	row("server", firstNonEmptyStr(r.Server, "per-user daemon (onlybash status)"))
	row("mode", r.Mode)
	row("dataDir", r.DataDir)
	row("executor", r.Executor)
	confined, network := sandbox.Describe(r.Executor, cfg.Sandbox.ModeName(), r.SandboxNet)
	row("sandbox", confined)
	row("sandboxNetwork", fmt.Sprintf("%t · network: %s", r.SandboxNet, network))
	row("transport", r.Transport)
	row("log", r.LogLevel+" / "+r.LogFormat)
	if len(cfg.EnvApplied) > 0 {
		row("env (from settings)", strings.Join(cfg.EnvApplied, ", "))
	}
	_ = tw.Flush()
	for _, f := range config.ProjectSandboxFiles() {
		fmt.Fprintf(stdout, "\n\"sandbox\" in %s is not used: only the user and managed settings can set it.\n", f)
	}
	ignored := config.IgnoredKeys()
	ignoredIn := make([]string, 0, len(ignored))
	for f := range ignored {
		ignoredIn = append(ignoredIn, f)
	}
	sort.Strings(ignoredIn)
	for _, f := range ignoredIn {
		fmt.Fprintf(stdout, "\nIgnored Claude Code keys in %s (OnlyBash has no such feature):\n  %s\n", f, strings.Join(ignored[f], ", "))
	}
	if p := hookProblems(); len(p) > 0 {
		fmt.Fprintf(stdout, "\nHooks that do not run (onlybash hooks list):\n  %s\n", strings.Join(p, "\n  "))
	}
	return exitOK
}

// configInit writes the starter settings file, never over an existing one.
func configInit(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "--print" {
		_, _ = stdout.Write(config.InitTemplate())
		return exitOK
	}
	if len(args) > 0 {
		return usageError(stderr, "config init [--print]")
	}
	path, err := config.InitSettings()
	if errors.Is(err, config.ErrSettingsExist) {
		// Keep the user's file; put the annotated template beside it.
		ex, werr := config.WriteExample()
		if werr != nil {
			return fail(stderr, werr)
		}
		fmt.Fprintf(stdout, "%s already exists (left unchanged).\nWrote the annotated example to %s:\ncopy the parts you need, then `onlybash config check`.\n", path, ex)
		return exitOK
	}
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "wrote %s\n\nNext:\n"+
		"  onlybash config providers       see which providers are ready\n"+
		"  $EDITOR %s\n"+
		"                                  add your own under \"providers\": fill in an example, delete its\n"+
		"                                  \"disabled\" line; discoverModels lists <baseUrl>/models in /model\n"+
		"  onlybash config set provider NAME\n", path, path)
	return exitOK
}

// configEnv lists the environment variables OnlyBash reads.
func configEnv(args []string, stdout, stderr io.Writer) int {
	all := len(args) == 1 && args[0] == "--all"
	if len(args) > 0 && !all {
		return usageError(stderr, "config env [--all]")
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	if all {
		fmt.Fprintln(tw, "CLAUDE CODE\tONLYBASH")
		byCC := envvar.ByClaudeCode()
		for _, name := range envvar.ClaudeCodeNames() {
			if v, ok := byCC[name]; ok {
				fmt.Fprintf(tw, "%s\t%s\n", name, v.Name)
			} else {
				fmt.Fprintf(tw, "%s\t- (%s)\n", name, envvar.WhyNot(name))
			}
		}
		_ = tw.Flush()
		return exitOK
	}
	fmt.Fprintln(tw, "VARIABLE\tCLAUDE CODE\tSET\tMEANING")
	for _, v := range envvar.Vars {
		cc := v.ClaudeCode
		switch cc {
		case "":
			cc = "-"
		case v.Name:
			cc = "same"
		}
		set := ""
		if v.Name == account.TokenVar && len(account.Env()) > 0 { // taken out at the start
			set = "yes (hidden)"
		} else if val, ok := os.LookupEnv(v.Name); ok {
			set = "yes"
			if secretVar(v.Name) || len(val) > 24 {
				set = "yes (hidden)"
			} else {
				set = val
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", v.Name, cc, dash(set), v.Meaning)
	}
	_ = tw.Flush()
	fmt.Fprintln(stdout, "\nClaude Code's CLAUDE_CODE_X and CLAUDE_X are read as ONLYBASH_X; other names are the same.\n`onlybash config env --all` maps every Claude Code variable; docs/env-vars.md explains them.")
	return exitOK
}

func secretVar(name string) bool {
	for _, w := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "URL", "ENDPOINT", "RESOURCE_ATTRIBUTES", "HEADERS", "BODY"} {
		if strings.Contains(name, w) {
			return true
		}
	}
	return false
}

func configProviders(stdout, stderr io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		return fail(stderr, err)
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "\tPROVIDER\tAPI\tREADY\tDEFAULT MODEL\tTITLE")
	for _, name := range cfg.ProviderNames() {
		_, ps, _ := cfg.LookupProvider(name)
		mark := " "
		if cfg.Provider == name {
			mark = "*"
		}
		def := ps.Model
		if def == "" && ps.Discover() {
			def = "first of /models"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", mark, name, ps.API, readiness(cfg, name, ps), dash(def), ps.Title)
	}
	_ = tw.Flush()
	fmt.Fprintln(stdout, "\nREADY: yes = usable now; otherwise what is missing. Add or override providers under \"providers\" in settings.json\n(`onlybash config init` writes one with examples). /model lists each discovering provider's <baseUrl>/models.")
	return exitOK
}

func readiness(cfg *config.Config, name string, ps config.ProviderSettings) string {
	if cfg.Configured(name) {
		if ps.Local {
			return "local server"
		}
		return "yes"
	}
	needs, _ := config.CloudNeeds(ps.Auth)
	switch {
	case needs != "":
		return needs
	case strings.EqualFold(ps.Auth, "chatgpt-oauth"):
		return "onlybash auth login " + name
	case ps.BaseURL == "":
		return "needs baseUrl"
	case len(ps.APIKeyEnv) > 0:
		return "$" + strings.Join(ps.APIKeyEnv, "|$")
	}
	return "onlybash auth login " + name
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

//go:noinline
func firstNonEmptyStr(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// scopeFlag reads --user, --project or --local from args (anywhere) and
// returns the rest.
func scopeFlag(args []string) (scope string, rest []string, err error) {
	for _, a := range args {
		switch a {
		case "--user", "--project", "--local":
			if scope != "" && scope != a[2:] {
				return "", nil, errs.Errorf("give one of --user, --project, --local")
			}
			scope = a[2:]
		default:
			rest = append(rest, a)
		}
	}
	return scope, rest, nil
}

// configEdit runs config get, set and unset.
func configEdit(verb string, args []string, stdout, stderr io.Writer) int {
	scope, args, err := scopeFlag(args)
	if err != nil {
		return usageError(stderr, "%v", err)
	}
	if verb == "get" {
		if len(args) != 1 {
			return usageError(stderr, "config get KEY")
		}
		return configGet(args[0], stdout, stderr)
	}
	want := 2
	if verb == "unset" {
		want = 1
	}
	if len(args) != want {
		if verb == "set" {
			return usageError(stderr, "config set [--user|--project|--local] KEY VALUE")
		}
		return usageError(stderr, "config unset [--user|--project|--local] KEY")
	}
	path, err := config.ScopePath(scope)
	if err != nil {
		return fail(stderr, err)
	}
	value := ""
	if verb == "set" {
		value = args[1]
	}
	if err := config.SetSettingAt(path, args[0], value); err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "%s %s in %s\n", verb, args[0], path)
	if verb == "set" {
		warnUnused(stderr, path, args[0])
	}
	if config.NeedsRestart(args[0]) {
		restartHint(stdout, args[0])
	}
	return exitOK
}

// restartHint tells that a running daemon keeps the key it started with.
func restartHint(w io.Writer, key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if st := daemonManager().Status(ctx); st.Running && st.Lock != nil {
		fmt.Fprintf(w, "The daemon (pid %d) still uses the %s it started with. Apply it: onlybash restart\n", st.Lock.PID, key)
	}
}

// configGet prints a key's value in effect and every file that sets it.
func configGet(key string, stdout, stderr io.Writer) int {
	srcs, err := config.GetSetting(key)
	if err != nil {
		return fail(stderr, err)
	}
	if len(srcs) == 0 {
		fmt.Fprintf(stderr, "%s is not set in any settings file (`onlybash config` shows the effective configuration)\n", strings.Trim(auth.Shown(key), `"`))
		return exitError
	}
	show := func(v any) string {
		if s, ok := v.(string); ok {
			return s
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		return string(b)
	}
	used := srcs[:0:0]
	for _, s := range srcs {
		if s.Unused {
			fmt.Fprintf(stderr, "⚠ %s in %s is not used: a repository cannot set it\n", key, s.Path)
		} else {
			used = append(used, s)
		}
	}
	if srcs = used; len(srcs) == 0 {
		return exitError
	}
	in := srcs[len(srcs)-1]
	fmt.Fprintln(stdout, show(redactSetting(key, in.Value)))
	fmt.Fprintf(stdout, "  from %s\n", in.Path)
	for i := len(srcs) - 2; i >= 0; i-- {
		fmt.Fprintf(stdout, "  overrides %s: %s\n", srcs[i].Path, strings.ReplaceAll(show(redactSetting(key, srcs[i].Value)), "\n", " "))
	}
	return exitOK
}

// redactSetting hides secrets (apiKey, apiToken) in config get output.
func redactSetting(key string, v any) any {
	k := strings.ToLower(key)
	if s, ok := v.(string); ok && s != "" && (strings.HasSuffix(k, "apikey") || strings.HasSuffix(k, "apitoken")) {
		return "*** (set)"
	}
	if m, ok := v.(map[string]any); ok {
		out := make(map[string]any, len(m))
		for mk, mv := range m {
			out[mk] = redactSetting(key+"."+mk, mv)
		}
		return out
	}
	return v
}

// configCheck checks every settings file and the configuration they make.
func configCheck(stdout, stderr io.Writer) int {
	read, problems := config.CheckFiles()
	if len(read) == 0 {
		fmt.Fprintln(stdout, "No settings files (built-in defaults). `onlybash config init` writes an annotated one.")
	}
	bad := map[string]bool{}
	for _, p := range problems {
		bad[p.Path] = true
		fmt.Fprintf(stdout, "✗ %s\n", p.Path)
		for _, e := range p.Errors {
			fmt.Fprintf(stdout, "    %v\n", e)
		}
	}
	if len(problems) > 0 {
		fmt.Fprintln(stdout, "Correct the file. For an example with every key: onlybash config init")
	}
	for _, p := range read {
		if !bad[p] {
			fmt.Fprintf(stdout, "✓ %s\n", p)
		}
	}
	wd, _ := os.Getwd()
	for _, d := range tui.DeadRules(tui.RuleSources{Dir: wd}) {
		fmt.Fprintf(stdout, "⚠ %s\n", d.Text)
	}
	_, unread := skills.Discover(config.SkillRoots(wd))
	for _, p := range agentdefs.Discover(config.AgentRoots(wd)).Problems {
		unread = append(unread, errors.New(p.String()))
	}
	for _, p := range unread {
		fmt.Fprintf(stdout, "⚠ %s\n", termtext.Printable(p.Error())) // it has file names of the project
	}
	cfg, err := config.Load()
	if err == nil {
		for _, d := range cfg.EnvOverShell {
			name, file := termtext.Printable(d.Name), termtext.Printable(d.File)
			if d.Ignored {
				say(stdout, "! %s: your shell's value counts, not the one in env of %s\n", name, file)
			} else {
				say(stdout, "! %s: the value in env of %s counts, not your shell's\n", name, file)
			}
		}
		err = cfg.Validate()
	}
	if err != nil {
		fmt.Fprintf(stdout, "✗ effective configuration: %v\n", err)
		return exitError
	}
	if p := cfg.ProviderProblem(cfg.Provider); p != "" {
		fmt.Fprintf(stdout, "! %s\n", p)
	} else {
		fmt.Fprintf(stdout, "✓ provider %s (api %s, %s) ready\n", cfg.Provider, cfg.Wire, dash(cfg.BaseURL))
	}
	if len(problems) > 0 {
		return exitError
	}
	fmt.Fprintln(stdout, "To test the provider itself: onlybash doctor")
	return exitOK
}

// configAddProvider defines a provider in one command, checks it, and asks
// its /models (with --use it becomes the active provider).
func configAddProvider(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("config add-provider", flag.ContinueOnError)
	fs.SetOutput(stderr)
	api := fs.String("api", "", "wire API: openai (Chat Completions, most gateways), responses (OpenAI's Responses API), anthropic (Messages) or codex")
	base := fs.String("base-url", "", "API root: OpenAI-style includes /v1 (http://host:4000/v1), Anthropic-style does not (http://host:4000)")
	auth := fs.String("auth", "", "apiKey (default), optional or none (a keyless local server or gateway)")
	keyEnv := fs.String("key-env", "", "environment variable holding the key (keeps it out of the file)")
	keyHelper := fs.String("key-helper", "", "command that prints the key")
	modelID := fs.String("model", "", "default model (else the first one <base-url>/models lists)")
	local := fs.Bool("local", false, "a server on this machine")
	use := fs.Bool("use", false, "make it the active provider")
	scopeName := fs.String("scope", "user", "settings file: user, project or local")
	name := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if name == "" && fs.NArg() == 1 {
		name = fs.Arg(0)
	}
	if name == "" || *api == "" || *base == "" {
		return usageError(stderr, "config add-provider NAME --api openai|responses|anthropic --base-url URL [--auth none] [--key-env VAR | --key-helper CMD] [--model ID] [--local] [--use] [--scope user|project|local]")
	}
	entry, err := config.ProviderEntry(*api, *base, *auth, *keyEnv, *keyHelper, *modelID, *local)
	if err != nil {
		return fail(stderr, err)
	}
	path, err := config.ScopePath(*scopeName)
	if err != nil {
		return fail(stderr, err)
	}
	data, _ := json.Marshal(entry)
	if err := config.SetSettingAt(path, "providers."+name, string(data)); err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "added provider %s to %s\n", name, path)
	warnUnused(stderr, path, "providers."+name)
	if *use {
		if err := config.SetSettingAt(path, "provider", name); err != nil {
			return fail(stderr, err)
		}
		if *modelID != "" {
			if err := config.SetSettingAt(path, "model", *modelID); err != nil {
				return fail(stderr, err)
			}
		}
		fmt.Fprintf(stdout, "%s is now the active provider\n", name)
	}
	// Ask its /models, so a wrong URL or key shows now, not at the first prompt.
	if cfg, err := config.Load(); err == nil {
		if pc, err := cfg.ProviderConfigFor(name, ""); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			ids, err := model.ListModels(ctx, pc)
			cancel()
			switch {
			case err != nil:
				fmt.Fprintf(stdout, "! %v\n  onlybash doctor tests it again.\n", err)
			case len(ids) == 0:
				fmt.Fprintln(stdout, "! the provider listed no models; set one with --model or `onlybash config set model ID`")
			default:
				shown := ids
				if len(shown) > 8 {
					shown = append(shown[:8:8], fmt.Sprintf("… +%d more", len(ids)-8))
				}
				fmt.Fprintf(stdout, "✓ models: %s\n", strings.Join(shown, ", "))
			}
		}
	}
	return exitOK
}

// configRows writes the rows of `onlybash config show`.
//
//go:noinline
func configRows(tw io.Writer) func(k, v string) {
	return func(k, v string) {
		if v == "" {
			v = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\n", k, v)
	}
}
