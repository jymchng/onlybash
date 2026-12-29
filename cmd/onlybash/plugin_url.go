package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/startedby"
)

// urlList is --plugin-url: several addresses may stand in one value.
type urlList []string

func (l *urlList) String() string { return "" } // an address can hold a key

func (l *urlList) Set(v string) error {
	*l = append(*l, strings.Fields(v)...)
	return nil
}

// fetchPlugins fetches the plugins of --plugin-url and returns their folders.
// One that nobody approved with this content is shown first, and the person
// asked; where nobody can answer nothing starts. One that cannot be fetched is
// left out, as in Claude Code.
func fetchPlugins(ctx context.Context, urls []string, print bool, stdout, stderr io.Writer) (dirs []string, ok bool) {
	in, w := io.Reader(nil), stderr
	if !onTerminal(stderr) {
		w = stdout // 2>file: the question is still to be seen
	}
	if !print && onTerminal(w) && terminalFile(os.Stdin) {
		in = personsInput(os.Stdin)
	} else {
		w = stderr
	}
	return addPluginURLs(ctx, config.PluginStore(), urls, personAt(in, "No"), w, stderr)
}

func addPluginURLs(ctx context.Context, store plugins.Store, urls []string, p *person, w, stderr io.Writer) (dirs []string, ok bool) {
	for _, u := range urls {
		g, err := store.FetchURL(ctx, u)
		if err != nil {
			say(stderr, "⚠ --plugin-url: %v; going on without this plugin.\n", err)
			continue
		}
		if !g.Approved {
			yes, err := approveURL(ctx, g, p, w)
			if err != nil {
				fail(stderr, err)
				return nil, false
			}
			if !yes {
				say(w, "Not approved: going on without this plugin.\n")
				continue
			}
		}
		dirs = append(dirs, g.Dirs...)
	}
	return dirs, true
}

// approveURL gets the yes for one plugin: from the digest in its address, or
// from the person. A digest that a command of the agent gives is no yes: the
// agent can work it out for any archive.
func approveURL(ctx context.Context, g *plugins.FromURL, p *person, w io.Writer) (bool, error) {
	agents := startedby.Agent()
	if g.Pinned && !agents {
		return true, g.Approve(ctx, true)
	}
	text, err := g.Text()
	if err != nil {
		return false, err
	}
	if p == nil || agents {
		if agents {
			hintRestart(w)
			return false, errs.Errorf("--plugin-url: nothing was started: only you can approve the plugin from %s, and not a command that OnlyBash runs. Start onlybash with it once, in a terminal of your own", g.Shown)
		}
		return false, errs.Errorf("--plugin-url: nothing was started: nobody has approved the plugin from %s with this content, and there is no terminal to ask on. Start onlybash with it once in a terminal, or put the archive's digest from its publisher after the address: #sha256=DIGEST", g.Shown)
	}
	for _, l := range text {
		fmt.Fprintln(w, l)
	}
	say(w, "\nUse this plugin? It works with your rights. You are asked again when its content changes. [y/N] ")
	if f, ok := p.tty.(term.File); ok { // what was typed during the download is no answer
		_, _ = p.Discard(p.Buffered())
		dropTyped(f.Fd())
	}
	line, _ := p.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, g.Approve(ctx, false)
	}
	return false, nil
}
