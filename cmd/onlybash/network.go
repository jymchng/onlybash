package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/daemon"
	"github.com/jymchng/onlybash/internal/netenv"
)

// networkDiffers is the message when this terminal sets proxy or certificate
// variables that the running daemon, which makes the requests, does not have.
func networkDiffers(l *daemon.Lock) string {
	if l == nil || l.Network == nil {
		return ""
	}
	names := netenv.Missing(l.Network)
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf("The running daemon does not have this terminal's %s, and it is the daemon that makes the requests. To give it these: onlybash restart. To have them at every start, put them under \"env\" in %s",
		strings.Join(names, ", "), config.SettingsPath())
}

// daemonNetwork is networkDiffers for the daemon that runs now.
func daemonNetwork() string {
	l, err := daemonManager().ReadLock()
	if err != nil {
		return ""
	}
	return networkDiffers(l)
}

// printNetwork is doctor's section on proxies and certificates.
func printNetwork(w io.Writer, l *daemon.Lock) (issues []string) {
	fmt.Fprintln(w, "\nProxy and certificates")
	here := netenv.InUse()
	if l != nil && l.Network != nil {
		fmt.Fprintln(w, "- the running daemon makes the requests, with:")
		names := []string{"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "NODE_EXTRA_CA_CERTS", "ONLYBASH_CLIENT_CERT", "ONLYBASH_CLIENT_KEY", "ONLYBASH_CLIENT_KEY_PASSPHRASE"}
		none := true
		for _, n := range names {
			if v := l.Network[n]; v != "" {
				none = false
				fmt.Fprintf(w, "  %s: %s\n", n, v)
			}
		}
		if none {
			fmt.Fprintln(w, "  no proxy, the system's certificate authorities")
		}
		if len(netenv.Missing(l.Network)) == 0 {
			return netenv.Problems()
		}
		issues = append(issues, networkDiffers(l))
		fmt.Fprintln(w, "- this terminal has:")
	}
	for _, s := range here {
		fmt.Fprintf(w, "  %s: %s\n", s.Name, s.Shown)
	}
	if len(here) == 0 {
		fmt.Fprintln(w, "- no proxy, the system's certificate authorities")
	}
	return append(issues, netenv.Problems()...)
}

// warnNetwork says what is wrong with the network variables, for a command
// that is about to use the daemon.
func warnNetwork(ctx context.Context, w io.Writer) {
	if os.Getenv("ONLYBASH_QUIET") != "" || ctx.Err() != nil {
		return
	}
	for _, m := range networkWarnings() {
		fmt.Fprintln(w, "onlybash:", m)
	}
}

func networkWarnings() []string {
	out := netenv.Problems()
	if m := daemonNetwork(); m != "" {
		out = append(out, m)
	}
	return out
}
