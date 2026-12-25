package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
)

func init() { subcommands["auth"] = runAuth }

const authUsage = `Usage:
  onlybash auth                          Show credentials for every provider
  onlybash auth login codex              Sign in with your ChatGPT account (OAuth): opens a
                                         browser, or prints a device code on a headless machine
      --device-auth                      always use the device code
      chatgpt                            accepted as a compatibility alias
  onlybash auth login PROVIDER           Store an API key: asks for it, or reads it from stdin
      --key KEY                          the key itself; other users and your shell's history
                                         can see it, so prefer the question or stdin
  onlybash auth logout PROVIDER          Remove a stored credential

Credentials are kept in ~/.onlybash/auth.json (mode 0600). An API key in the
environment (e.g. OPENAI_API_KEY) or in settings.json takes precedence.`

// runAuth is the controller for `onlybash auth`; the logic lives in
// internal/auth (credential store and ChatGPT OAuth).
func runAuth(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "status" || args[0] == "list" {
		if len(args) > 1 && !wantsHelp(args) {
			return usageError(stderr, "auth %s takes no name or option\n\n%s", args[0], authUsage)
		}
		return authStatus(stdout, stderr)
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, authUsage)
		return exitOK
	case "login":
		return authLogin(args[1:], stdout, stderr)
	case "logout":
		if len(args) != 2 {
			return usageError(stderr, "auth logout PROVIDER")
		}
		name := canonicalProvider(args[1])
		ok, err := auth.NewStore(config.Home()).Delete(name)
		if err != nil {
			return fail(stderr, err)
		}
		if !ok {
			if cfg := loadedConfig(); cfg != nil {
				if _, _, ok := cfg.LookupProvider(name); !ok {
					name = "that name (to see them: onlybash auth)" // it could be a key
				}
			}
			fmt.Fprintf(stdout, "no stored credential for %s\n", name)
			return exitOK
		}
		fmt.Fprintf(stdout, "logged out of %s\n", name)
		return exitOK
	default:
		return usageError(stderr, "auth: unknown subcommand%s\n\n%s", didYouMean("auth", args[0]), authUsage)
	}
}

func canonicalProvider(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	// OAuth credentials retain their historical storage key, independently
	// of provider aliases or overrides in the loaded settings.
	switch name {
	case "codex", auth.ChatGPTProvider, "chatgpt-oauth":
		return auth.ChatGPTProvider
	}
	if cfg := loadedConfig(); cfg != nil {
		if key, _, ok := cfg.LookupProvider(name); ok {
			return key
		}
	}
	return name
}

func authLogin(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash auth login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	device := fs.Bool("device-auth", false, "ChatGPT: sign in with a device code (no browser)")
	key := fs.String("key", "", "API key (otherwise prompted or read from stdin)")
	// Accept flags before or after the provider name. A word that is no
	// provider's name could be the key: no message has it.
	const how = "Write: onlybash auth login PROVIDER (such as codex, anthropic, openai or openrouter). It asks for the key, reads it from stdin, or takes it after --key"
	var names []string
	for {
		if err := fs.Parse(args); err != nil {
			return exitUsage
		}
		if args = fs.Args(); len(args) == 0 {
			break
		}
		names, args = append(names, args[0]), args[1:]
	}
	switch len(names) {
	case 0:
		return usageError(stderr, "the provider's name is missing. %s", how)
	case 1:
	default:
		return usageError(stderr, "auth login takes one name, the provider's. %s", how)
	}
	name := canonicalProvider(names[0])
	cfg := loadedConfig()
	if cfg != nil {
		if _, _, ok := cfg.LookupProvider(name); !ok {
			hint := ""
			if s := suggest(name, cfg.ProviderNames()); s != "" {
				hint = fmt.Sprintf(" · Did you mean: onlybash auth login %s", s)
			}
			return fail(stderr, errors.New("the provider's name is missing or not known. "+how+". To see the providers: onlybash config providers"+hint))
		}
	}
	store := auth.NewStore(config.Home())

	if name == auth.ChatGPTProvider {
		ctx, cancel := signalContext()
		defer cancel()
		cred, err := chatgptLogin(ctx, *device, stdout)
		if err != nil {
			return fail(stderr, err)
		}
		if err := store.Put(auth.ChatGPTProvider, cred); err != nil {
			return fail(stderr, err)
		}
		who := cred.Email
		if who == "" {
			who = "your ChatGPT account"
		}
		plan := ""
		if cred.Plan != "" {
			plan = " (" + cred.Plan + " plan)"
		}
		fmt.Fprintf(stdout, "✓ Signed in as %s%s.\n", who, plan)
		loginNext(name, stdout)
		return exitOK
	}

	secret := strings.TrimSpace(*key)
	if secret == "" {
		var err error
		secret, err = readSecret(fmt.Sprintf("API key for %s: ", name), stdout)
		if err != nil {
			return fail(stderr, err)
		}
	}
	if secret == "" {
		return usageError(stderr, "no key given. Run it again and paste the key: onlybash auth login %s", name)
	}
	if err := store.Put(name, auth.Credential{Type: "api_key", Key: secret}); err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "✓ Stored key %s for %s in %s\n", auth.Mask(secret), name, store.Path())
	loginNext(name, stdout)
	return exitOK
}

// loginNext says how to use the provider just signed in to: with nothing
// chosen in the settings it is used already.
func loginNext(name string, w io.Writer) {
	cfg, err := config.Load()
	switch {
	case err != nil:
		fmt.Fprintln(w, "The settings files have a mistake. To see it: onlybash config check")
	case cfg.Provider != name || !cfg.Configured(name):
		p := ""
		if cfg.Provider == name {
			p = cfg.ProviderProblem(name)
		}
		if p == "" {
			p = fmt.Sprintf("OnlyBash uses %s now. To use %s: onlybash config set provider %s", cfg.Provider, name, name)
			if cfg.NothingSetUp() {
				p = cfg.ProviderProblem(cfg.Provider)
			}
		}
		fmt.Fprintln(w, p)
	default:
		if _, ps, _ := cfg.LookupProvider(name); cfg.KeySource != "" && !strings.HasPrefix(cfg.KeySource, "auth.json") && ps.KeyRequired() {
			fmt.Fprintf(w, "! The key from %s comes first. Remove it there to use the stored one.\n", cfg.KeySource)
		}
		fmt.Fprintln(w, "Start with: onlybash")
	}
}

// chatgptLogin picks the flow: a browser where one can open, else (or with
// --device-auth) a device code the user enters on any device.
func chatgptLogin(ctx context.Context, device bool, stdout io.Writer) (auth.Credential, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if !device && canOpenBrowser() {
		fmt.Fprintln(stdout, "Opening your browser to sign in to ChatGPT…")
		cred, err := auth.BrowserLogin(ctx, func(u string) {
			if err := openBrowser(u); err != nil {
				fmt.Fprintf(stdout, "Could not open a browser. Visit this URL on this machine:\n\n  %s\n\n", u)
			} else {
				fmt.Fprintf(stdout, "If it did not open, visit:\n\n  %s\n\n", u)
			}
		})
		if err == nil || ctx.Err() != nil {
			return cred, err
		}
		fmt.Fprintf(stdout, "Browser sign-in failed (%v); falling back to a device code.\n\n", err)
	}
	dc, err := auth.StartDeviceLogin(ctx)
	if err != nil {
		return auth.Credential{}, err
	}
	fmt.Fprintf(stdout, "To sign in, open this page on any device:\n\n  %s\n\nand enter the code:\n\n  %s\n\nWaiting for approval… (ctrl+c to cancel)\n", dc.VerifyURL, dc.UserCode)
	return auth.PollDeviceLogin(ctx, dc)
}

// canOpenBrowser reports whether this looks like a desktop session rather
// than a headless or remote (SSH) one.
func canOpenBrowser() bool {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return false
	}
	switch runtime.GOOS {
	case "darwin", "windows":
		return true
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return false
		}
		_, err := exec.LookPath("xdg-open")
		return err == nil
	}
}

func openBrowser(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	return cmd.Start()
}

// readSecret asks on a terminal without showing what is typed, or reads one
// line from piped stdin.
func readSecret(prompt string, stdout io.Writer) (string, error) {
	if fd := os.Stdin.Fd(); term.IsTerminal(fd) {
		// Raw before the prompt: a key pasted at once is not shown either.
		old, err := term.MakeRaw(fd)
		if err != nil {
			return "", err // rather than show the key
		}
		fmt.Fprint(stdout, prompt)
		secret, err := readHidden(os.Stdin)
		_ = term.Restore(fd, old)
		fmt.Fprintln(stdout)
		return secret, err
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// readHidden reads one line from a terminal in raw mode, where the keys that
// edit or cancel arrive as characters.
func readHidden(r io.Reader) (string, error) {
	in := bufio.NewReader(r)
	var line []rune
	for {
		c, _, err := in.ReadRune()
		if err != nil && err != io.EOF {
			return "", err
		}
		switch {
		case err == io.EOF, c == '\r', c == '\n', c == 4: // ctrl+d
			return strings.TrimSpace(string(line)), nil
		case c == 3: // ctrl+c
			return "", errors.New("cancelled, nothing was stored")
		case c == 8, c == 127:
			line = line[:max(0, len(line)-1)]
		case c == 21: // ctrl+u
			line = nil
		case c >= ' ':
			line = append(line, c)
		}
	}
}

func authStatus(stdout, stderr io.Writer) int {
	store := auth.NewStore(config.Home())
	creds, names, err := store.List()
	if err != nil {
		return fail(stderr, err)
	}
	active := ""
	if cfg := loadedConfig(); cfg != nil {
		active = cfg.Provider
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "\tPROVIDER\tCREDENTIAL\tSOURCE")
	seen := map[string]bool{}
	mark := func(n string) string {
		if n == active {
			return "*"
		}
		return " "
	}
	for _, n := range names {
		c := creds[n]
		seen[n] = true
		switch c.Type {
		case "oauth":
			desc := "ChatGPT session"
			if c.Email != "" {
				desc += " · " + c.Email
			}
			if c.Plan != "" {
				desc += " · " + c.Plan
			}
			if time.Now().After(c.ExpiresAt) {
				desc += " · token expired (refreshes on use)"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", mark(n), n, desc, store.Path())
		default:
			fmt.Fprintf(tw, "%s\t%s\tkey %s\t%s\n", mark(n), n, auth.Mask(c.Key), store.Path())
		}
	}
	if cfg := loadedConfig(); cfg != nil {
		for _, name := range cfg.ProviderNames() {
			if seen[name] {
				continue
			}
			_, ps, _ := cfg.LookupProvider(name)
			for _, k := range ps.APIKeyEnv {
				if v := os.Getenv(k); v != "" {
					fmt.Fprintf(tw, "%s\t%s\tkey %s\t$%s\n", mark(name), name, auth.Mask(v), k)
					seen[name] = true
					break
				}
			}
			if !seen[name] && ps.APIKey != "" {
				fmt.Fprintf(tw, "%s\t%s\tkey %s\tsettings.json\n", mark(name), name, auth.Mask(ps.APIKey))
				seen[name] = true
			}
			if !seen[name] && ps.APIKeyHelper != "" {
				fmt.Fprintf(tw, "%s\t%s\tapiKeyHelper\tsettings.json\n", mark(name), name)
				seen[name] = true
			}
		}
	}
	_ = tw.Flush()
	if len(seen) == 0 {
		fmt.Fprintln(stdout, "\nNo credentials yet. Try: onlybash auth login codex   or   onlybash auth login anthropic")
	}
	return exitOK
}
