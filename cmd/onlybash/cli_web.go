package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/tui"
	"github.com/jymchng/onlybash/internal/web"
	"github.com/jymchng/onlybash/internal/webui"
)

func init() { subcommands["web"] = runWeb }

const minutes = "2006-01-02 15:04"

const webUsage = `onlybash web [--addr HOST:PORT] [--cert FILE --key FILE | --behind-proxy https://NAME]
       onlybash web link
       onlybash web devices
       onlybash web devices revoke ID|all`

// runWeb is `onlybash web`: the browser UI (docs/web.md). It lets others in,
// so only a person starts it.
func runWeb(args []string, stdout, stderr io.Writer) int {
	word := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		word = args[0]
	}
	devices := web.OpenDevices(config.Home())
	switch word {
	case "":
		return webServe(args, devices, stdout, stderr)
	case "link":
		if len(args) > 1 {
			return usageError(stderr, "web link takes no arguments")
		}
		if notForAgent(stderr, "web", "link") {
			return exitError
		}
		return webLink(devices, stdout, stderr)
	case "devices":
		return webDevices(args[1:], devices, stdout, stderr)
	}
	return usageError(stderr, "web: unknown command %q\nusage: %s", word, webUsage)
}

func webServe(args []string, devices *web.Devices, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(webUsage, flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8081", "where to listen, HOST:PORT; any other computer needs one of the next two")
	cert := fs.String("cert", "", "certificate `file` (PEM) for TLS")
	key := fs.String("key", "", "key `file` (PEM) of the certificate")
	proxy := fs.String("behind-proxy", "", "a proxy in front does the TLS: the `address` that people open, https://NAME")
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) > 0 {
		return usageError(stderr, "web: unexpected arguments: %v", rest)
	}
	if notForAgent(stderr, append([]string{"web"}, args...)...) {
		return exitError
	}
	if err := config.WebAllowed(); err != nil {
		return fail(stderr, err)
	}
	reach := web.Reach{Addr: *addr, Proxy: *proxy}
	conf, err := webCertificate(*cert, *key, &reach)
	if err == nil {
		err = reach.Check()
	}
	if err != nil {
		return fail(stderr, err)
	}
	ctx, cancel := signalContext()
	defer cancel()
	c, err := daemonClient(ctx)
	if err != nil {
		return fail(stderr, err)
	}
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		return fail(stderr, errs.Errorf("the browser UI cannot listen there: %w. Choose another port: onlybash web --addr 127.0.0.1:8082", err))
	}
	host, _, _ := net.SplitHostPort(*addr)
	_, port, _ := net.SplitHostPort(l.Addr().String())
	reach.Addr = net.JoinHostPort(host, port) // the port that :0 became
	if err := serveWeb(ctx, l, reach, conf, c, devices, stdout); err != nil {
		return fail(stderr, err)
	}
	return exitOK
}

func webCertificate(cert, key string, reach *web.Reach) (*tls.Config, error) {
	if cert == "" && key == "" {
		return nil, nil
	}
	if cert == "" || key == "" {
		return nil, errors.New("--cert and --key go together")
	}
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return nil, errs.Errorf("the certificate: %w", err)
	}
	if reach.Cert, err = x509.ParseCertificate(pair.Certificate[0]); err != nil {
		return nil, errs.Errorf("the certificate: %w", err)
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}, nil
}

func serveWeb(ctx context.Context, l net.Listener, reach web.Reach, conf *tls.Config, c *client.Client, devices *web.Devices, stdout io.Writer) error {
	defer l.Close()
	open := webAddress(&reach)
	served := web.Served{Address: open, Listen: reach.Addr, TLS: conf != nil, Proxy: reach.Proxy != ""}
	if err := devices.Serving(served); err != nil {
		return err
	}
	defer func() { _ = devices.Ended(served) }()
	var commands []web.Command
	for _, c := range tui.Commands() {
		commands = append(commands, web.Command(c))
	}
	s := web.New(web.Options{Commands: commands, Reach: reach, TLS: conf, API: c, Devices: devices, Page: webui.Handler(), Version: version, Allowed: config.WebAllowed, MayStart: config.WebMayStart})
	fmt.Fprintf(stdout, "The browser UI runs at %s until you press ctrl+c.\n", open)
	if err := printLink(devices, open, stdout); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "For another device: onlybash web link. Who is signed in: onlybash web devices.")
	return s.Serve(ctx, l)
}

// webAddress is what a person opens. A server for every address of this
// computer is reached by the first name in its certificate; one for *.NAME says
// nothing of the first part, and then it is what this computer is called.
func webAddress(r *web.Reach) string {
	switch {
	case r.Proxy != "":
		return "https://" + r.Proxy
	case r.Cert == nil:
		return "http://" + r.Addr
	}
	host, port, _ := net.SplitHostPort(r.Addr)
	if r.Cert.VerifyHostname(host) != nil {
		if len(r.Cert.DNSNames) > 0 {
			host = r.Cert.DNSNames[0]
			if i := slices.IndexFunc(r.Cert.DNSNames, func(n string) bool { return !strings.HasPrefix(n, "*.") }); i >= 0 {
				host = r.Cert.DNSNames[i]
			} else if name, err := os.Hostname(); err == nil && name != "" {
				first, _, _ := strings.Cut(strings.ToLower(name), ".")
				host = first + host[1:]
			}
		} else if len(r.Cert.IPAddresses) > 0 {
			host = r.Cert.IPAddresses[0].String()
		}
	}
	return "https://" + net.JoinHostPort(host, port)
}

func printLink(devices *web.Devices, open string, stdout io.Writer) error {
	code, err := devices.NewCode()
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Sign in with this address. It works once, for five minutes:\n\n  %s/#code=%s\n\n", open, code)
	return nil
}

func webLink(devices *web.Devices, stdout, stderr io.Writer) int {
	running, err := devices.Running(context.Background())
	if err == nil && len(running) == 0 {
		err = errors.New("the browser UI is not running. Start it with: onlybash web")
	}
	if err == nil {
		err = printLink(devices, running[0].Address, stdout)
	}
	if err != nil {
		return fail(stderr, err)
	}
	return exitOK
}

func webDevices(args []string, devices *web.Devices, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		list, err := devices.List()
		if err != nil {
			return fail(stderr, err)
		}
		if len(list) == 0 {
			fmt.Fprintln(stdout, "No browser is signed in.")
		}
		for _, d := range list {
			fmt.Fprintf(stdout, "%s  %-24s signed in %s, last used %s\n", d.ID, d.Name, d.Created.Local().Format(minutes), d.Seen.Local().Format(minutes))
		}
		return exitOK
	}
	if args[0] != "revoke" || len(args) != 2 {
		return usageError(stderr, "usage: onlybash web devices [revoke ID|all]")
	}
	if notForAgent(stderr, "web", "devices", "revoke", args[1]) {
		return exitError
	}
	n, err := devices.Revoke(args[1])
	if err == nil && n == 0 && args[1] != "all" {
		err = errs.Errorf("no device is called %q. To see them: onlybash web devices", args[1])
	}
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "Signed out: %d. Addresses that nobody used yet do not work any more.\n", n)
	return exitOK
}
