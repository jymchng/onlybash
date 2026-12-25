package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/plugins"
)

func init() {
	subcommands["plugin"] = runPlugin
	commandWords["plugin"] = []string{"list", "install", "uninstall", "enable", "disable", "update", "validate", "marketplace"}
}

const pluginUsage = `Usage (as Claude Code's "claude plugin"):
  onlybash plugin list [--json]              Installed plugins, and those this project suggests
  onlybash plugin install PLUGIN [-s SCOPE]  Show what a plugin adds and runs, ask, then install it
  onlybash plugin update [PLUGIN...]         Fetch new versions, show what changed, and ask again
  onlybash plugin enable PLUGIN [-s SCOPE]   Switch an installed plugin on
  onlybash plugin disable PLUGIN [-s SCOPE]  Switch it off
  onlybash plugin uninstall PLUGIN [-s SCOPE] [--keep-data]
  onlybash plugin validate [FOLDER]          Check a plugin or marketplace folder
  onlybash plugin marketplace list [NAME]    Registered marketplaces, or what one offers
  onlybash plugin marketplace add SOURCE     Register a marketplace (installs nothing)
  onlybash plugin marketplace update [NAME]  Fetch its list again
  onlybash plugin marketplace remove NAME

PLUGIN is name@marketplace, a name one marketplace offers, or a source.
SOURCE is a folder (./x), a repository (https://…, ssh://…, git@host:path) or
GitHub's owner/repo; add #branch or #tag to pick a version.

Scopes: user (default; every project), project (./.onlybash/settings.json,
committed: others are asked to install it) and local (./.onlybash/settings.local.json).

Install and update need a terminal: a person reads what the plugin would run
and answers. A plugin runs with your rights. See docs/plugins.md.`

// pluginCLI is one invocation.
type pluginCLI struct {
	wd          string
	in          io.Reader
	interactive bool // a person can answer
	out, err    io.Writer
}

func runPlugin(args []string, stdout, stderr io.Writer) int {
	wd, _ := os.Getwd()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	c := pluginCLI{wd: wd, in: os.Stdin, interactive: isTerminal(os.Stdin) && isTerminal(os.Stdout), out: stdout, err: stderr}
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
}

// parse reads flags before or after the names.
func (c pluginCLI) parse(cmd string, args []string) (names []string, f pluginFlags, code int) {
	fs := flag.NewFlagSet("plugin "+cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&f.scope, "s", "", "")
	fs.StringVar(&f.scope, "scope", "", "")
	fs.BoolVar(&f.json, "json", false, "")
	fs.BoolVar(&f.keepData, "keep-data", false, "")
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
	_ = loadedConfig() // the settings' "env" may name the proxy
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
	case "list", "install", "uninstall", "enable", "disable", "update", "validate":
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
	id, err := config.ResolvePluginID(names[0])
	if err != nil {
		return c.fail(err)
	}
	scope := f.scope
	if scope == "" {
		scope = config.PluginScope(c.wd, id)
	}
	switch cmd {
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
func (c pluginCLI) confirm(g *plugins.Staged, verb string) bool {
	for _, l := range g.Text() {
		fmt.Fprintln(c.out, l)
	}
	fmt.Fprintln(c.out)
	if !c.interactive {
		fmt.Fprintf(c.err, "onlybash plugin: nothing was changed: a person has to read this and answer. Run it in a terminal.\n")
		return false
	}
	fmt.Fprintf(c.out, "%s %s? It runs with your rights. [y/N] ", verb, g.ID)
	line, _ := bufio.NewReader(c.in).ReadString('\n')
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
	g, err := config.PluginStore().Prepare(ctx, arg, c.wd)
	if err != nil {
		return c.fail(err)
	}
	if !c.confirm(g, "Install") {
		g.Discard()
		return exitError
	}
	if err := config.InstallPlugin(ctx, g, scope, c.wd); err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.out, "Installed %s (scope: %s)\n", g.ID, scope)
	if g.DefaultOff {
		fmt.Fprintf(c.out, "It starts switched off; turn it on with: onlybash plugin enable %s\n", g.ID)
	}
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
		if !c.confirm(g, "Update") {
			g.Discard()
			code = exitError
			continue
		}
		if err := config.UpdatePlugin(ctx, g); err != nil {
			code = c.fail(err)
			continue
		}
		fmt.Fprintf(c.out, "Updated %s\n", id)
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
		}{{"skills and commands", p.Skills}, {"MCP servers", p.Servers}, {"agents", p.Agents}, {"language servers", p.Languages}} {
			if len(x.items) > 0 {
				fmt.Fprintf(c.out, "  %s: %s\n", x.label, strings.Join(x.items, ", "))
			}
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
