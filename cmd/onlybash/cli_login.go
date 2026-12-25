package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/config"
)

func init() {
	subcommands["login"] = runLogin
	subcommands["logout"] = runLogout
	subcommands["setup-token"] = runSetupToken
}

const loginUsage = `Usage:
  onlybash login                Sign in to your OnlyBash account with Google or GitHub, in the browser
      --no-browser              only print the address: open it on any computer and paste the code it shows
  onlybash logout               Sign out on this computer
  onlybash setup-token          Make a token for scripts and CI, valid for a year. It is printed once and
                                not stored; set it as ` + account.TokenVar + `

The login is kept in ~/.onlybash/auth.json (mode 0600). For the key of a model provider:
onlybash auth login PROVIDER`

func loginArgs(name string, args []string, stdout, stderr io.Writer) (noBrowser bool, code int, stop bool) {
	if wantsHelp(args) {
		fmt.Fprintln(stdout, loginUsage)
		return false, exitOK, true
	}
	fs := flag.NewFlagSet("onlybash "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	if name != "logout" {
		fs.BoolVar(&noBrowser, "no-browser", false, "only print the address")
	}
	if fs.Parse(args) != nil {
		return false, exitUsage, true
	}
	if fs.NArg() > 0 {
		// The word could be a key: it is not repeated.
		hint := ""
		if name == "login" {
			hint = " For the key of a model provider: onlybash auth login PROVIDER"
		}
		return false, usageError(stderr, "%s takes no name or key.%s\n\n%s", name, hint, loginUsage), true
	}
	if notForAgent(stderr, append([]string{name}, args...)...) {
		return false, exitError, true
	}
	return noBrowser, exitOK, false
}

func runLogin(args []string, stdout, stderr io.Writer) int {
	noBrowser, code, stop := loginArgs("login", args, stdout, stderr)
	if stop {
		return code
	}
	token, _, err := signIn(account.Person, noBrowser, os.Stdin, terminalFile(os.Stdin), stdout)
	if err != nil {
		return fail(stderr, err)
	}
	a, err := account.Save(config.Home(), token)
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "Login successful. Signed in as %s with your %s.\n", a, a.Method())
	if a.Note != "" {
		fmt.Fprintln(stdout, a.Note)
	}
	if len(account.Env()) > 0 {
		fmt.Fprintf(stdout, "! %s is set and comes first. Unset it to use this login.\n", account.TokenVar)
	}
	return exitOK
}

func runLogout(args []string, stdout, stderr io.Writer) int {
	if _, code, stop := loginArgs("logout", args, stdout, stderr); stop {
		return code
	}
	was, err := account.SignOut(config.Home())
	switch {
	case err != nil:
		return fail(stderr, err)
	case was:
		fmt.Fprintln(stdout, "Successfully logged out from your OnlyBash account.")
	default:
		fmt.Fprintln(stdout, "You were not signed in on this computer.")
	}
	if len(account.Env()) > 0 {
		fmt.Fprintf(stdout, "! %s is still set. Unset it, then: onlybash restart\n", account.TokenVar)
	}
	return exitOK
}

// runSetupToken prints the token alone to stdout, so that it can go straight
// into another program; everything for the person goes to stderr.
func runSetupToken(args []string, stdout, stderr io.Writer) int {
	noBrowser, code, stop := loginArgs("setup-token", args, stdout, stderr)
	if stop {
		return code
	}
	token, a, err := signIn(account.Automation, noBrowser, os.Stdin, terminalFile(os.Stdin), stderr)
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stderr, "\nYour token for automation, for %s, valid %s:\n\n", a, a.Until())
	fmt.Fprintln(stdout, token)
	fmt.Fprintf(stderr, "\nKeep it like a password: it is not shown again. Use it with: export %s=<token>\n", account.TokenVar)
	return exitOK
}

// signIn runs a sign-in in the browser. in is where a code can be pasted.
func signIn(kind string, noBrowser bool, in io.Reader, canPaste bool, w io.Writer) (string, *account.Account, error) {
	ctx, cancel := signalContext()
	defer cancel()
	ctx, stop := context.WithTimeout(ctx, 15*time.Minute)
	defer stop()
	l := account.Start(kind)
	defer l.Close()
	if err := l.Ready(ctx); err != nil {
		return "", nil, err
	}
	if !noBrowser && account.CanOpenBrowser() && openBrowser(l.BrowserURL) == nil {
		fmt.Fprintf(w, "Opening browser to sign in…\n\nIf it did not open, visit:\n\n%s\n\n", l.PasteURL)
	} else {
		fmt.Fprintf(w, "To sign in, open this address in a browser, on any computer:\n\n%s\n\n", l.PasteURL)
	}
	type result struct {
		token string
		a     *account.Account
		err   error
	}
	done := make(chan result, 1)
	go func() {
		token, a, err := l.Wait(ctx)
		done <- result{token, a, err}
	}()
	pasted := make(chan string)
	if canPaste {
		go func() {
			lines := bufio.NewReader(in)
			for {
				line, err := lines.ReadString('\n')
				if err != nil {
					return
				}
				select {
				case pasted <- line:
				case <-ctx.Done():
					return
				}
			}
		}()
		fmt.Fprint(w, "Paste code here if prompted > ")
	}
	for {
		select {
		case r := <-done:
			if canPaste {
				fmt.Fprintln(w)
			}
			switch {
			case errors.Is(r.err, context.DeadlineExceeded):
				r.err = errors.New("nobody finished the sign-in within 15 minutes")
			case errors.Is(r.err, context.Canceled):
				r.err = errors.New("cancelled, nothing was changed")
			}
			return r.token, r.a, r.err
		case line := <-pasted:
			token, a, err := l.Paste(ctx, line)
			if err == nil {
				return token, a, nil
			}
			if ctx.Err() == nil {
				fmt.Fprintf(w, "%v\nPaste code here if prompted > ", err)
			}
		}
	}
}

// loginNotice is what a start says about the login: that it ends soon, or in
// a script that one will be needed.
func loginNotice(script bool) string {
	a, err := account.Current(config.Home())
	if err == nil {
		return a.EndsSoon(time.Now())
	}
	if script {
		return "a coming version needs an OnlyBash login. For scripts and CI, run `onlybash setup-token` on your own computer and set " + account.TokenVar + " to what it prints (docs/account.md)."
	}
	return ""
}

// firstToday reports whether 24 hours have passed since it last said so for
// name, a file in the OnlyBash home.
func firstToday(name string) bool {
	path := filepath.Join(config.Home(), name)
	if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()).Abs() < 24*time.Hour {
		return false
	}
	_ = os.MkdirAll(config.Home(), 0o700)
	return os.WriteFile(path, nil, 0o600) == nil && os.Chtimes(path, time.Time{}, time.Now()) == nil
}
