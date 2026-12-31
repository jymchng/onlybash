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
	"slices"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/startedby"
)

func init() {
	subcommands["plugin"] = runPlugin
	commandWords["plugin"] = []string{"list", "install", "uninstall", "enable", "disable", "update", "configure", "validate", "marketplace"}
}

const pluginUsage = `Usage (as Claude Code's "claude plugin"):
  onlybash plugin list [--json]              Installed plugins, and those this project suggests
  onlybash plugin install PLUGIN [-s SCOPE]  Show what a plugin adds and runs, ask, then install it
  onlybash plugin update [PLUGIN...]         Fetch new versions, show what changed, and ask again
  onlybash plugin configure PLUGIN [--values-stdin]
                                             Give the values a plugin asks for (a JSON object on stdin)
  onlybash plugin enable PLUGIN [-s SCOPE]   Switch an installed plugin on
  onlybash plugin disable PLUGIN [-s SCOPE]  Switch it off
  onlybash plugin uninstall PLUGIN [-s SCOPE] [--keep-data]
  onlybash plugin validate [FOLDER]          Check a plugin or marketplace folder; anything found fails, with or without --strict
  onlybash plugin marketplace list [NAME]    Registered marketplaces, or what one offers
  onlybash plugin marketplace add SOURCE     Register a marketplace (installs nothing)
  onlybash plugin marketplace update [NAME]  Fetch its list again
  onlybash plugin marketplace remove NAME

PLUGIN is name@marketplace, a name one marketplace offers, or a source.
SOURCE is a folder (./x), a repository (https://…, ssh://…, git@host:path) or
GitHub's owner/repo; add #branch or #tag to pick a version.

Scopes: user (default; every project), project (./.onlybash/settings.json,
committed: others are asked to install it) and local (./.onlybash/settings.local.json).

A plugin's dependencies are shown and installed with it, after one question.
Install and update need a terminal: a person reads what the plugin would run
and answers. A plugin runs with your rights. See docs/plugins.md.`

// pluginCLI is one invocation.
type pluginCLI struct {
	wd          string
	in          io.Reader
	interactive bool // a person can answer
	out, err    io.Writer
	// secret asks for a value without showing it; nil reads a line.
	secret func(prompt string) (string, error)
}

func runPlugin(args []string, stdout, stderr io.Writer) int {
	wd, _ := os.Getwd()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	c := pluginCLI{wd: wd, in: os.Stdin, interactive: isTerminal(os.Stdin) && isTerminal(os.Stdout), out: stdout, err: stderr}
	c.secret = func(prompt string) (string, error) { return readSecret(prompt, stdout) }
	return c.run(ctx, args)
}

//go:noinline
func (c pluginCLI) fail(err error) int {
	fmt.Fprintln(c.err, "onlybash plugin:", err)
	return exitError
}

//go:noinline
func (c pluginCLI) usage(format string, a ...any) int {
	fmt.Fprintf(c.err, "onlybash plugin: "+format+"\n\n%s\n", append(a, pluginUsage)...)
	return exitUsage
}

type pluginFlags struct {
	scope    string
	json     bool
	keepData bool
	values   bool
}

// parse reads flags before or after the names.
func (c pluginCLI) parse(cmd string, args []string) (names []string, f pluginFlags, code int) {
	fs := flag.NewFlagSet("plugin "+cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&f.scope, "s", "", "")
	fs.StringVar(&f.scope, "scope", "", "")
	fs.BoolVar(&f.json, "json", false, "")
	fs.BoolVar(&f.keepData, "keep-data", false, "")
	fs.BoolVar(&f.values, "values-stdin", false, "")
	if cmd == "validate" {
		fs.Bool("strict", false, "") // as in Claude Code; here every finding fails without it
	}
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprintln(c.out, pluginUsage)
				return nil, f, exitOK
			}
			return nil, f, c.usage("%v", err)
		}
		if fs.NArg() == 0 {
			break
		}
		names, args = append(names, fs.Arg(0)), fs.Args()[1:]
	}
	switch f.scope {
	case "", config.PluginScopeUser, config.PluginScopeProject, config.PluginScopeLocal:
		return names, f, -1
	}
	return nil, f, c.usage("unknown scope %q", f.scope)
}

func (c pluginCLI) run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		args = []string{"list"}
	}
	c.in = answersFrom(c.in) // one for all questions
	_ = loadedConfig()       // the settings' "env" may name the proxy
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprintln(c.out, pluginUsage)
		return exitOK
	case "marketplace":
		return c.marketplace(ctx, rest)
	case "ls":
		cmd = "list"
	case "rm", "remove":
		cmd = "uninstall"
	case "list", "install", "uninstall", "enable", "disable", "update", "configure", "validate":
	default:
		return c.usage("unknown command %q%s", cmd, didYouMean("plugin", cmd))
	}
	names, f, code := c.parse(cmd, rest)
	if code >= 0 {
		return code
	}
	one := func() bool { return len(names) == 1 }
	switch cmd {
	case "list":
		return c.list(f.json)
	case "validate":
		dir := c.wd
		if one() {
			if dir = names[0]; !filepath.IsAbs(dir) {
				dir = filepath.Join(c.wd, dir)
			}
		} else if len(names) > 1 {
			return c.usage("validate takes one folder")
		}
		return c.validate(ctx, dir)
	case "update":
		return c.update(ctx, names)
	}
	if !one() {
		return c.usage("%s takes one plugin", cmd)
	}
	if cmd == "install" {
		return c.install(ctx, names[0], f.scope)
	}
	if cmd == "configure" && (f.values || c.interactive) && notForAgent(c.err, "plugin", "configure", names[0]) {
		return exitError
	}
	id, err := config.ResolvePluginID(names[0])
	if err != nil {
		return c.fail(err)
	}
	scope := f.scope
	if scope == "" {
		scope = config.PluginScope(c.wd, id)
	}
	switch cmd {
	case "configure":
		return c.configure(ctx, id, f)
	case "enable", "disable":
		if err := config.SetPluginEnabled(ctx, c.wd, scope, id, cmd == "enable"); err != nil {
			return c.fail(err)
		}
		fmt.Fprintf(c.out, "%s %s (scope: %s)\n", map[string]string{"enable": "Enabled", "disable": "Disabled"}[cmd], id, scope)
		if cmd == "disable" {
			list, _, _ := config.PluginList(c.wd)
			for _, p := range list {
				if p.ID == id && p.HooksOn {
					fmt.Fprintf(c.out, "Its hooks still run here: %s\n", p.Reason)
				}
			}
		}
	case "uninstall":
		gone, err := config.UninstallPlugin(ctx, c.wd, scope, id, f.keepData)
		if err != nil {
			return c.fail(err)
		}
		fmt.Fprintf(c.out, "Uninstalled %s (scope: %s)\n", id, scope)
		if !gone {
			fmt.Fprintln(c.out, "It is still installed in another scope.")
		}
	}
	return exitOK
}

// confirm shows a staged plugin and asks. Without a person to answer it
// refuses: there is no flag to accept in advance.
func (c pluginCLI) confirm(text []string, names, verb string) bool {
	for _, l := range text {
		fmt.Fprintln(c.out, l)
	}
	fmt.Fprintln(c.out)
	agents := startedby.Agent()
	if !c.interactive || agents {
		fmt.Fprintf(c.err, "onlybash plugin: nothing was changed: a person has to read this and answer. Run it in a terminal.\n")
		if agents {
			hintRestart(c.err)
		}
		return false
	}
	line, _ := c.in.(*answers).ask(c.out, fmt.Sprintf("%s %s? It runs with your rights. [y/N] ", verb, names))
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	fmt.Fprintln(c.out, "Nothing was changed.")
	return false
}

func (c pluginCLI) install(ctx context.Context, arg, scope string) int {
	if scope == "" {
		scope = config.PluginScopeUser
	}
	b, err := config.PreparePlugins(ctx, arg, c.wd)
	if err != nil {
		return c.fail(err)
	}
	if !c.confirm(b.Text(), b.Names(), "Install") {
		b.Discard()
		return exitError
	}
	values := map[string]map[string]any{}
	for _, g := range b.Plugins {
		values[g.ID] = c.ask(g.ID, config.OpenOptions(g))
	}
	if err := config.InstallPlugins(ctx, b, scope, c.wd, values); err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.out, "Installed %s (scope: %s)\n", b.Names(), scope)
	g := b.Plugins[0]
	if g.DefaultOff {
		fmt.Fprintf(c.out, "It starts switched off; turn it on with: onlybash plugin enable %s\n", g.ID)
	}
	return exitOK
}

// line asks one question.
func (c pluginCLI) line(prompt string) (string, error) {
	fmt.Fprint(c.out, prompt)
	line, err := c.in.(*answers).ReadString('\n')
	return strings.TrimSpace(line), err
}

// ask goes through options. An empty answer leaves one as it is, and so does
// the end of the input for the rest.
func (c pluginCLI) ask(id string, options []plugins.Option) map[string]any {
	values := map[string]any{}
	if len(options) > 0 {
		fmt.Fprintf(c.out, "\n%s asks for:\n", id)
	}
	for i := 0; i < len(options); {
		o := &options[i]
		fmt.Fprintf(c.out, "\n%s\n", o.Title)
		if o.Description != "" {
			fmt.Fprintf(c.out, "  %s\n", o.Description)
		}
		read := c.line
		if o.Sensitive && c.secret != nil {
			read = c.secret
		}
		text, err := read("  " + o.Hint() + ": ")
		if text == "" {
			if err != nil {
				fmt.Fprintln(c.out)
				break
			}
			if o.Missing() {
				fmt.Fprintf(c.out, "  Left open; give it later with: onlybash plugin configure %s\n", id)
			}
			i++
			continue
		}
		v, err := o.Parse(text)
		if err != nil {
			fmt.Fprintf(c.out, "  That does not work: %v\n", err)
			continue
		}
		values[o.Key] = v
		i++
	}
	return values
}

func (c pluginCLI) configure(ctx context.Context, id string, f pluginFlags) int {
	options, err := config.PluginOptions(id)
	if err != nil {
		return c.fail(err)
	}
	if len(options) == 0 {
		fmt.Fprintf(c.out, "%s asks for nothing\n", id)
		return exitOK
	}
	values := map[string]any{}
	switch {
	case f.values:
		var in map[string]any
		if json.NewDecoder(io.LimitReader(c.in, 1<<20)).Decode(&in) != nil { // the error could quote a value
			return c.fail(errors.New("want a JSON object of option names and values on stdin"))
		}
		for k, v := range in {
			i := slices.IndexFunc(options, func(o plugins.Option) bool { return o.Key == k })
			if i < 0 {
				return c.fail(errs.Errorf("%s has no option %q", id, k))
			}
			if values[k] = nil; v != nil {
				if values[k], err = options[i].Check(v); err != nil {
					return c.fail(errs.Errorf("option %s: %w", k, err))
				}
			}
		}
	case c.interactive:
		values = c.ask(id, options)
	default:
		tw := tabwriter.NewWriter(c.out, 0, 2, 2, ' ', 0)
		for i := range options {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", options[i].Key, options[i].Shown(), options[i].Title)
		}
		_ = tw.Flush()
		return exitOK
	}
	if err := config.SetPluginOptions(ctx, id, options, values); err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.out, "Saved %d of %d options of %s\n", len(values), len(options), id)
	return exitOK
}

func (c pluginCLI) update(ctx context.Context, names []string) int {
	var ids []string
	for _, n := range names {
		id, err := config.ResolvePluginID(n)
		if err != nil {
			return c.fail(err)
		}
		ids = append(ids, id)
	}
	if len(names) == 0 {
		st, err := config.PluginStore().State()
		if err != nil {
			return c.fail(err)
		}
		for id := range st.Plugins {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		if len(ids) == 0 {
			fmt.Fprintln(c.out, "No plugins installed.")
			return exitOK
		}
	}
	code := exitOK
	for _, id := range ids {
		g, err := config.PluginStore().PrepareUpdate(ctx, id)
		if err != nil {
			code = c.fail(errs.Errorf("%s: %w", id, err))
			continue
		}
		if g.Unchanged {
			g.Discard()
			fmt.Fprintf(c.out, "%s is up to date\n", id)
			continue
		}
		if !c.confirm(g.Text(), g.ID, "Update") {
			g.Discard()
			code = exitError
			continue
		}
		if err := config.UpdatePlugin(ctx, g); err != nil {
			code = c.fail(err)
			continue
		}
		fmt.Fprintf(c.out, "Updated %s\n", id)
		if slices.ContainsFunc(config.OpenOptions(g), func(o plugins.Option) bool { return o.Required && o.Default == nil }) {
			fmt.Fprintf(c.out, "It asks for values; give them with: onlybash plugin configure %s\n", id)
		}
	}
	return code
}

func (c pluginCLI) validate(ctx context.Context, dir string) int {
	summary, problems, err := plugins.Validate(ctx, dir)
	if err != nil {
		return c.fail(err)
	}
	for _, l := range summary {
		fmt.Fprintln(c.out, l)
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(c.err, "problem:", p)
		}
		fmt.Fprintln(c.err, "Validation failed")
		return exitError
	}
	fmt.Fprintln(c.out, "Validation passed")
	return exitOK
}

func (c pluginCLI) list(asJSON bool) int {
	list, markets, err := config.PluginList(c.wd)
	if err != nil {
		return c.fail(err)
	}
	if asJSON {
		if list == nil {
			list = []config.PluginStatus{}
		}
		if err := emitJSON(c.out, map[string]any{"plugins": list, "suggested_marketplaces": markets}); err != nil {
			return c.fail(err)
		}
		return exitOK
	}
	if len(list) == 0 {
		fmt.Fprintln(c.out, "No plugins installed. See: onlybash plugin help")
	}
	for _, p := range list {
		state := "disabled"
		if p.Enabled {
			state = "enabled"
		} else if !p.Installed {
			state = "not installed"
		}
		fmt.Fprintf(c.out, "%s", p.ID)
		if p.Version != "" {
			fmt.Fprintf(c.out, " %s", p.Version)
		}
		fmt.Fprintf(c.out, "  %s (%s)\n", state, p.Reason)
		if p.Source != "" {
			fmt.Fprintf(c.out, "  from %s", p.Source)
			if p.Commit != "" {
				fmt.Fprintf(c.out, ", commit %.12s", p.Commit)
			}
			fmt.Fprintln(c.out)
		}
		for _, x := range []struct {
			label string
			items []string
		}{{"skills and commands", p.Skills}, {"MCP servers", p.Servers}, {"agents", p.Agents}, {"output styles", p.Styles}, {"themes", p.Themes}, {"workflows", p.Workflows}, {"language servers", p.Languages}, {"monitors", p.Monitors}, {"programs for the agent's commands", p.Programs}} {
			if len(x.items) > 0 {
				fmt.Fprintf(c.out, "  %s: %s\n", x.label, strings.Join(x.items, ", "))
			}
		}
		for _, o := range p.Options {
			fmt.Fprintf(c.out, "  option %s: %s\n", o.Name, o.Value)
		}
		if p.HooksOn {
			fmt.Fprintln(c.out, "  hooks: on, see onlybash hooks list")
		}
		for _, x := range p.Problems {
			fmt.Fprintln(c.out, "  problem:", x)
		}
	}
	names := make([]string, 0, len(markets))
	for n := range markets {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(c.out, "This project suggests the marketplace %s: onlybash plugin marketplace add %s\n", n, markets[n])
	}
	return exitOK
}

func (c pluginCLI) marketplace(ctx context.Context, args []string) int {
	store := config.PluginStore()
	cmd := "list"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	if wantsHelp(append([]string{cmd}, args...)) {
		fmt.Fprintln(c.out, pluginUsage)
		return exitOK
	}
	need := func(n int) bool { return len(args) == n }
	switch cmd {
	case "list", "ls":
		if need(1) {
			return c.offers(args[0])
		}
		st, err := store.State()
		if err != nil {
			return c.fail(err)
		}
		if len(st.Marketplaces) == 0 {
			fmt.Fprintln(c.out, "No marketplaces. Add one with: onlybash plugin marketplace add SOURCE")
			return exitOK
		}
		names := make([]string, 0, len(st.Marketplaces))
		for n := range st.Marketplaces {
			names = append(names, n)
		}
		sort.Strings(names)
		tw := tabwriter.NewWriter(c.out, 0, 2, 2, ' ', 0)
		for _, n := range names {
			r := st.Marketplaces[n]
			fmt.Fprintf(tw, "%s\t%s\t%.12s\t%s\n", n, r.Source, r.Commit, r.UpdatedAt.Format("2006-01-02"))
		}
		_ = tw.Flush()
		return exitOK
	case "add":
		if !need(1) {
			return c.usage("marketplace add takes one source")
		}
		m, err := store.AddMarketplace(ctx, args[0], c.wd)
		if err != nil {
			return c.fail(err)
		}
		fmt.Fprintf(c.out, "Added the marketplace %s\n", m.Name)
		return c.offers(m.Name)
	case "remove", "rm":
		if !need(1) {
			return c.usage("marketplace remove takes one name")
		}
		if err := store.RemoveMarketplace(ctx, args[0]); err != nil {
			return c.fail(err)
		}
		fmt.Fprintf(c.out, "Removed the marketplace %s\n", args[0])
		return exitOK
	case "update":
		if len(args) == 0 {
			st, err := store.State()
			if err != nil {
				return c.fail(err)
			}
			for n := range st.Marketplaces {
				args = append(args, n)
			}
			sort.Strings(args)
		}
		code := exitOK
		for _, n := range args {
			if err := store.UpdateMarketplace(ctx, n); err != nil {
				code = c.fail(err)
				continue
			}
			fmt.Fprintf(c.out, "Updated the marketplace %s\n", n)
		}
		return code
	}
	return c.usage("unknown marketplace command %q", cmd)
}

// offers lists what a marketplace has.
func (c pluginCLI) offers(name string) int {
	m, err := config.PluginStore().Marketplace(name)
	if err != nil {
		return c.fail(err)
	}
	entries, problems := m.Entries()
	tw := tabwriter.NewWriter(c.out, 0, 2, 2, ' ', 0)
	for _, e := range entries {
		desc := []rune(plugins.Clean(strings.Join(strings.Fields(e.Description), " ")))
		if len(desc) > 90 {
			desc = append(desc[:89:89], '…')
		}
		fmt.Fprintf(tw, "  %s\t%s\n", plugins.ID(e.Name, name), string(desc))
	}
	_ = tw.Flush()
	for _, p := range problems {
		fmt.Fprintln(c.err, "warning:", p)
	}
	return exitOK
}
