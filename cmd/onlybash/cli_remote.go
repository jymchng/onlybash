package main

// onlybash remote (PRD-011): name, check and log in to other OnlyBash
// servers that runs may start sessions on, and the <host>:<name|id> form
// the session commands accept (PRD-015).

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/remote"
	"github.com/jymchng/onlybash/internal/termtext"
)

func init() {
	subcommands["remote"] = runRemote
}

const remoteUsage = `usage: onlybash remote <command>

  list                 the hosts in settings remoteHosts, with status, version and machine
  test <name>          check that a host answers and speaks a compatible API
  login <name>         save a host's API token in ~/.onlybash/auth.json (0600); reads it from the terminal or stdin
  add <name> --url URL [--token-env VAR | --token-helper CMD] [--ca-file PEM]
         [--default-project-dir DIR] [--allow-spawn] [--max-sessions N] [--description TEXT]
                       define a host in user settings
  add <name> --ssh user@host [--ssh-option Port=2222 …] [--install] [--binary PATH] [--allow-spawn] …
                       a host reached over SSH: OnlyBash starts its daemon there and tunnels the API
                       (no port opened there, no token to type); not from Windows

Session commands take <host>:<name|id> for a session on a host:
  onlybash attach box:demo · onlybash logs box:demo · onlybash stop box:demo
  onlybash rm box:demo (forgets it here) · onlybash rm --on-host box:demo (deletes it there too)`

// remoteGOOS is the system SSH hosts are judged for; tests replace it.
var remoteGOOS = goruntime.GOOS

var hostNameRE = lazyregexp.New(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func runRemote(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(stdout, remoteUsage)
		return exitOK
	}
	switch args[0] {
	case "list", "ls":
		return remoteList(args[1:], stdout, stderr)
	case "test":
		return remoteTest(args[1:], stdout, stderr)
	case "login":
		return remoteLogin(args[1:], stdout, stderr)
	case "add":
		return remoteAdd(args[1:], stdout, stderr)
	}
	return usageError(stderr, "unknown remote command %s%s\n\n%s", auth.Shown(args[0]), didYouMean("remote", args[0]), remoteUsage)
}

func remoteList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash remote list", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) > 0 {
		return usageError(stderr, "remote list takes no arguments")
	}
	ctx, cancel := signalContext()
	defer cancel()
	hosts, err := newAPIClient(cf).RemoteHosts(ctx)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, map[string]any{"hosts": hosts}); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	if len(hosts) == 0 {
		fmt.Fprintln(stdout, "no remote hosts (add one with: onlybash remote add <name> --url https://…)")
		return exitOK
	}
	printRemoteHosts(stdout, hosts)
	return exitOK
}

func printRemoteHosts(stdout io.Writer, hosts []client.RemoteHost) {
	rows := make([][]string, 0, len(hosts))
	var notes []string
	for _, h := range hosts {
		where := firstNonEmptyStr(h.URL, "ssh "+h.SSH)
		spawn := "no"
		if h.AllowSpawn {
			spawn = "yes"
			if h.MaxSessions > 0 {
				spawn = fmt.Sprintf("yes (max %d)", h.MaxSessions)
			}
		}
		rows = append(rows, []string{h.Name, where, h.Status, dash(h.Version), dash(h.MachineID), spawn, fmt.Sprint(h.Sessions)})
		if h.Reason != "" {
			notes = append(notes, fmt.Sprintf("  %s: %s", h.Name, h.Reason))
		}
	}
	printTable(stdout, []string{"NAME", "URL", "STATUS", "VERSION", "MACHINE", "SPAWN", "RUNNING"}, rows)
	for _, n := range notes {
		fmt.Fprintln(stdout, n)
	}
}

// remoteTest runs a host's handshake from this shell (its settings and
// token sources), with no cache.
func remoteTest(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash remote test <name>", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "emit machine-readable JSON")
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "usage: onlybash remote test <name>")
	}
	reg := remote.FromSettings()
	reg.Version, reg.GOOS = version, remoteGOOS
	defer reg.Close()
	name := rest[0]
	cfg, ok := reg.Config(name)
	if !ok {
		return fail(stderr, errs.Errorf("no remote host %q in settings remoteHosts (hosts: %s)", name, strings.Join(reg.Names(), ", ")))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var steps []remote.Step
	var chk remote.Check
	if cfg.URL == "" && cfg.SSH != "" {
		steps, chk = reg.Diagnose(ctx, name)
	} else {
		chk = reg.Check(ctx, name, true)
	}
	if !*asJSON {
		for _, s := range steps {
			mark := "ok"
			if !s.OK {
				mark = "FAILED"
			}
			fmt.Fprintf(stdout, "  %-9s %-6s %s\n", s.Name, mark, s.Detail)
		}
	}
	_, source, _ := reg.Token(name)
	provider, notReady := "", ""
	if chk.Usable() {
		if c, err := reg.Client(name); err == nil {
			if cat, err := c.ListModels(ctx); err == nil {
				provider, notReady = hostProvider(cat, cfg.SSH)
			}
		}
	}
	if *asJSON {
		_ = emitJSON(stdout, map[string]any{"name": name, "steps": steps, "status": chk.Status, "reason": chk.Reason, "version": chk.Version,
			"machine_id": chk.MachineID, "api_version": chk.APIVersion, "capabilities": chk.Capabilities, "token_source": source,
			"provider": provider, "provider_ready": provider != "" && notReady == ""})
	} else {
		mark := "✓"
		if !chk.Usable() {
			mark = "✗"
		}
		fmt.Fprintf(stdout, "%s %s: %s", mark, name, chk.Status)
		if chk.Reason != "" {
			fmt.Fprintf(stdout, " (%s)", chk.Reason)
		}
		fmt.Fprintln(stdout)
		if chk.Usable() {
			fmt.Fprintf(stdout, "  version %s · machine %s · api %d · %s\n", chk.Version, chk.MachineID, chk.APIVersion, strings.Join(chk.Capabilities, ", "))
		}
		fmt.Fprintf(stdout, "  token: %s\n", firstNonEmptyStr(source, "none"))
		switch {
		case notReady != "":
			fmt.Fprint(stdout, notReady)
		case provider != "":
			fmt.Fprintf(stdout, "  provider: %s, ready\n", provider)
		}
	}
	if !chk.Usable() {
		return exitError
	}
	return exitOK
}

// hostProvider is the provider sessions on a host run on, and, when it is not
// ready, what to do there. "" when the host does not say.
func hostProvider(cat *client.ModelCatalog, ssh string) (name, notReady string) {
	var active *client.ProviderModels
	var others []string
	for i, p := range cat.Providers {
		switch {
		case p.Active:
			active = &cat.Providers[i]
		case p.Configured:
			others = append(others, p.Name)
		}
	}
	if active != nil && active.Configured {
		return active.Name, ""
	}
	name = cat.Provider
	where := "on that host"
	if ssh != "" {
		where = "there (ssh " + ssh + ")"
	}
	if len(others) > 0 {
		return name, fmt.Sprintf("  ! its default provider %s is not ready, so sessions started there fail. Ready there: %s\n"+
			"    Choose one %s: onlybash config set provider %s\n", name, strings.Join(others, ", "), where, others[0])
	}
	return name, "  ! no provider is ready there, so sessions started there fail. Set one up " + where + ":\n" +
		"    ChatGPT:      onlybash auth login codex\n" +
		"    an API key:   onlybash auth login anthropic   (all names: onlybash config providers)\n" +
		"    a gateway:    onlybash config add-provider NAME --api openai|responses|anthropic --base-url URL --use\n" +
		"    Then check it there: onlybash config check\n"
}

func remoteLogin(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash remote login <name>", flag.ContinueOnError)
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "usage: onlybash remote login <name>")
	}
	name := rest[0]
	reg := remote.FromSettings()
	if _, ok := reg.Config(name); !ok {
		return fail(stderr, errs.Errorf("no remote host %s in settings remoteHosts: add it first with onlybash remote add NAME --url …", auth.Shown(name)))
	}
	tok, err := readSecret(fmt.Sprintf("API token for %s: ", name), stdout)
	if err != nil {
		return fail(stderr, err)
	}
	if tok == "" {
		return usageError(stderr, "no token given")
	}
	store := auth.NewStore(config.Home())
	if err := store.Put(remote.AuthKey(name), auth.Credential{Type: "remote", Key: tok, UpdatedAt: time.Now()}); err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "✓ token for %s saved in %s (%s)\n", name, store.Path(), auth.Mask(tok))
	reg.Forget(name)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, src, _ := reg.Token(name); src != "auth.json" {
		fmt.Fprintf(stdout, "  note: %s's %s takes precedence over the saved token\n", name, src)
	}
	chk := reg.Check(ctx, name, true)
	fmt.Fprintf(stdout, "  %s: %s %s\n", name, chk.Status, chk.Reason)
	fmt.Fprintln(stdout, "  The daemon reads it on its next check (within a minute); onlybash restart applies it at once.")
	return exitOK
}

func remoteAdd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash remote add <name>", flag.ContinueOnError)
	u := fs.String("url", "", "the host's API URL (https://…, or http:// to this machine)")
	sshTarget := fs.String("ssh", "", "reach the host over SSH instead: user@host or a Host from ~/.ssh/config")
	var sshOpts stringList
	fs.Var(&sshOpts, "ssh-option", "extra ssh -o option for an SSH host, e.g. Port=2222 (repeatable)")
	install := fs.Bool("install", false, "SSH host: install onlybash there (this version) when it is missing or too old")
	binary := fs.String("binary", "", "SSH host: path of onlybash there, when not on PATH or in ~/.local/bin")
	tokenEnv := fs.String("token-env", "", "environment variable holding the host's token")
	tokenHelper := fs.String("token-helper", "", "command that prints the host's token")
	caFile := fs.String("ca-file", "", "PEM bundle that signs the host's certificate")
	defDir := fs.String("default-project-dir", "", "folder on the host sessions work in when none is named")
	allow := fs.Bool("allow-spawn", false, "let runs start sessions on this host")
	maxSessions := fs.Int("max-sessions", 0, "most sessions started from here that may run there at once (0: no limit)")
	desc := fs.String("description", "", "what the host is, shown to the model")
	// flags may follow the name
	var name string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if name == "" && len(rest) == 1 {
		name = rest[0]
	} else if len(rest) > 0 {
		return usageError(stderr, "unexpected arguments: %v", rest)
	}
	if !hostNameRE.MatchString(name) {
		return usageError(stderr, "host name %q: use letters, digits, - and _", name)
	}
	if (*u == "") == (*sshTarget == "") {
		return usageError(stderr, "give either --url or --ssh")
	}
	if *sshTarget != "" {
		if err := remote.ValidateSSH(*sshTarget, sshOpts); err != nil {
			return usageError(stderr, "%v", err)
		}
	} else {
		if _, err := remote.ValidateURL(*u); err != nil {
			return usageError(stderr, "%v", err)
		}
		if pu, _ := url.Parse(*u); pu != nil && pu.User != nil {
			return usageError(stderr, "put the token in --token-env, --token-helper or onlybash remote login, not in the URL")
		}
	}
	entry := config.RemoteHost{URL: strings.TrimRight(*u, "/"), TokenEnv: *tokenEnv, TokenHelper: *tokenHelper, CAFile: *caFile,
		DefaultProjectDir: *defDir, AllowSpawn: *allow, MaxSessions: *maxSessions, Description: *desc,
		SSH: *sshTarget, SSHOptions: sshOpts, Install: *install, Binary: *binary}
	data, err := json.Marshal(entry)
	if err != nil {
		return fail(stderr, err)
	}
	if err := config.SetSettingAt(config.SettingsPath(), "remoteHosts."+name, string(data)); err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "Added remote host %s to %s\n", name, config.SettingsPath())
	if *sshTarget != "" {
		if err := remote.SSHSupported(remoteGOOS); err != nil {
			fmt.Fprintf(stderr, "warning: %v\n", err)
			return exitOK
		}
	}
	if *tokenEnv == "" && *tokenHelper == "" && *sshTarget == "" {
		fmt.Fprintf(stdout, "  next: onlybash remote login %s\n", name)
	}
	fmt.Fprintf(stdout, "  check it: onlybash remote test %s\n", name)
	return exitOK
}

// remoteTarget recognises <host>:<ref> for a host the daemon knows and
// returns a client that reaches that host through the daemon's proxy, and
// the ref on the host.
func remoteTarget(ctx context.Context, c *client.Client, ref string) (*client.Client, string, string, bool) {
	i := strings.Index(ref, ":")
	if i <= 0 || i == len(ref)-1 {
		return nil, "", "", false
	}
	host := ref[:i]
	if !hostNameRE.MatchString(host) {
		return nil, "", "", false
	}
	hosts, err := c.RemoteHostNames(ctx)
	if err != nil {
		return nil, "", "", false
	}
	for _, name := range hosts {
		if name == host {
			return c.Rebase("/v1/remote/hosts/" + url.PathEscape(host)), host, ref[i+1:], true
		}
	}
	return nil, "", "", false
}

// elsewhere reports that c's conversations run on another computer: with
// --server, or on <host>:… of the settings' hosts. The folders that they name
// are there. The same path here is another folder.
func elsewhere(cf commonFlags, c *client.Client) bool {
	return cf.server != "" || c.RemoteHost() != ""
}

// sayConnecting says on a terminal that ref's host is being reached, before
// anything is asked: that can take seconds. done takes the line away again.
func sayConnecting(out *os.File, ref string) (done func()) {
	host, _, ok := strings.Cut(ref, ":")
	if !ok || !hostNameRE.MatchString(host) {
		return func() {}
	}
	fmt.Fprintf(out, "Connecting to %s… (ctrl+c to cancel)", host)
	return sync.OnceFunc(func() { fmt.Fprint(out, "\r\x1b[K") })
}

// findMirror is the local mirror of <host>:<ref>.
func findMirror(ctx context.Context, c *client.Client, host, ref string) (*core.Session, error) {
	sessions, err := c.ListSessions(ctx, nil)
	if err != nil {
		return nil, err
	}
	var hits []*core.Session
	var ids strings.Builder
	for _, s := range sessions {
		if s.Remote == nil || s.Remote.Host != host {
			continue
		}
		if s.Remote.SessionID == ref || s.ID == host+":"+ref {
			return s, nil
		}
		if s.Title != "" && strings.Contains(strings.ToLower(s.Title), strings.ToLower(ref)) {
			hits = append(hits, s)
			ids.WriteString("  " + s.ID + "  " + termtext.Printable(s.Title) + "\n")
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return nil, errs.Errorf("no session %q on %s started from here", ref, host)
	}
	return nil, errs.Errorf("%d sessions on %s match %q:\n%sUse the id.", len(hits), host, ref, ids.String())
}
