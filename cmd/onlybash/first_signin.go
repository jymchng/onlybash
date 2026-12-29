package main

// The first start with no provider set up asks how to sign in, as Claude
// Code's first start does (card #486). It offers what is there already: a
// model server that runs on this computer, and keys in the environment when
// there are several. Without a terminal to ask on, and after esc, the
// sentence with the commands stays.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

type signInChoice struct {
	provider, label, about string
	ready                  bool // nothing to sign in to: it only has to be chosen
}

// signInWays are the ways in for somebody who has nothing yet. The last row
// of the question, without a provider, leads to all of them.
var signInWays = []signInChoice{
	{provider: "codex", label: "ChatGPT account", about: "uses your plan, signs in with the browser"},
	{provider: "anthropic", label: "Anthropic API key"},
	{provider: "openai", label: "OpenAI API key"},
	{provider: "openrouter", label: "OpenRouter API key", about: "models of many companies"},
}

var otherProvider = signInChoice{label: "Another provider", about: "lists them all, local ones too"}

// lookLocal is what answers at a local server's address.
var lookLocal = model.LookLocal

// signInChoices are the rows of the question and of its list of all
// providers.
func signInChoices(cfg *config.Config) (first, all []signInChoice) {
	w := wordsFor(signInTexts)
	title := func(name string) string {
		if _, ps, ok := cfg.LookupProvider(name); ok && ps.Title != "" {
			return ps.Title
		}
		return name
	}
	for _, k := range cfg.WithKey() {
		about := w.f("you stored a key")
		if k.Env != "" {
			about = w.f("key in %s", k.Env)
		}
		first = append(first, signInChoice{provider: k.Provider, label: title(k.Provider), about: about, ready: true})
	}
	runs := localServers(cfg)
	for _, name := range cfg.ProviderNames() {
		if n, ok := runs[name]; ok {
			about := w.f("runs on this computer, 1 model")
			if n != 1 {
				about = w.f("runs on this computer, %d models", n)
			}
			first = append(first, signInChoice{provider: name, label: title(name), about: about, ready: true})
		}
	}
	for _, c := range signInWays {
		if _, ps, ok := cfg.LookupProvider(c.provider); ok && !ps.Disabled && !slices.ContainsFunc(first, func(f signInChoice) bool { return f.provider == c.provider }) {
			c.label, c.about = w.f(c.label), w.f(c.about)
			first = append(first, c)
		}
	}
	for _, name := range cfg.ProviderNames() {
		_, ps, _ := cfg.LookupProvider(name)
		if ps.Hidden || ps.Disabled {
			continue
		}
		c := signInChoice{provider: name, label: title(name), about: w.f("API key")}
		switch _, running := runs[name]; {
		case running:
			c.about, c.ready = w.f("runs on this computer"), true
		case ps.Local:
			c.about = w.f("a server on this computer; does not run now")
		case strings.EqualFold(ps.Auth, "chatgpt-oauth"):
			c.about = w.f("signs in with the browser")
		case ps.InCloud():
			c.about = w.f("uses your account there")
		case ps.BaseURL == "":
			c.about = w.f("needs an address in the settings")
		}
		all = append(all, c)
	}
	sort.Slice(all, func(i, j int) bool { return strings.ToLower(all[i].label) < strings.ToLower(all[j].label) })
	return append(first, signInChoice{label: w.f(otherProvider.label), about: w.f(otherProvider.about)}), all
}

// localServers looks for the model servers that need no setting up, and says
// how many models each has.
func localServers(cfg *config.Config) map[string]int {
	var mu sync.Mutex
	var asked sync.WaitGroup
	runs := map[string]int{}
	if on := cfg.Settings().LocalModelDetection; on != nil && !*on {
		return runs
	}
	for _, name := range cfg.ProviderNames() {
		if _, ps, _ := cfg.LookupProvider(name); ps.LooksFor() && !ps.Hidden && !ps.Disabled {
			asked.Go(func() {
				if l := lookLocal(context.Background(), ps.BaseURL); l.Detected && !l.NeedsKey {
					mu.Lock()
					runs[name] = len(l.Models)
					mu.Unlock()
				}
			})
		}
	}
	asked.Wait()
	return runs
}

type signInDialog struct {
	title         string
	words         words
	first, all    []signInChoice
	listing       bool   // the list of all providers is open
	filter        string // what was typed to find one there
	width, height int
	at            int
	chosen        *signInChoice
	bold, dim, on lipgloss.Style
}

func newSignInDialog(title string, first, all []signInChoice, r *lipgloss.Renderer) *signInDialog {
	w := wordsFor(signInTexts)
	return &signInDialog{title: w.f(title), words: w, first: first, all: all,
		bold: r.NewStyle().Bold(true), dim: r.NewStyle().Faint(true), on: r.NewStyle().Foreground(lipgloss.Color("6"))}
}

func (d *signInDialog) Init() tea.Cmd { return nil }

// rows are the choices that can be seen now.
func (d *signInDialog) rows() []signInChoice {
	if !d.listing {
		return d.first
	}
	var out []signInChoice
	for _, c := range d.all {
		if strings.Contains(strings.ToLower(c.label+" "+c.provider), strings.ToLower(d.filter)) {
			out = append(out, c)
		}
	}
	return out
}

func (d *signInDialog) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		d.width, d.height = msg.Width, msg.Height
	case tea.KeyMsg:
		return d, d.key(msg)
	}
	return d, nil
}

func (d *signInDialog) key(msg tea.KeyMsg) tea.Cmd {
	rows := d.rows()
	switch key := msg.String(); key {
	case "up", "ctrl+p":
		d.at = (d.at + len(rows) - 1) % max(1, len(rows))
	case "down", "ctrl+n", "tab":
		d.at = (d.at + 1) % max(1, len(rows))
	case "enter":
		if d.at < len(rows) {
			return d.choose(rows[d.at])
		}
	case "ctrl+c", "ctrl+d":
		return tea.Quit
	case "esc":
		if !d.listing {
			return tea.Quit
		}
		d.listing, d.filter, d.at = false, "", len(d.first)-1
	case "backspace":
		if r := []rune(d.filter); len(r) > 0 {
			d.filter, d.at = string(r[:len(r)-1]), 0
		}
	default:
		if d.listing {
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
				d.filter, d.at = d.filter+string(msg.Runes), 0
			}
		} else if i, err := strconv.Atoi(key); err == nil && i >= 1 && i <= len(rows) { // a digit, typed or pasted alone
			d.at = i - 1
			return d.choose(rows[d.at])
		}
	}
	return nil
}

func (d *signInDialog) choose(c signInChoice) tea.Cmd {
	if c.provider == "" {
		d.listing, d.filter, d.at = true, "", 0
		return nil
	}
	d.chosen = &c
	return tea.Quit
}

func (d *signInDialog) View() string {
	if d.width == 0 {
		return ""
	}
	out := []string{"", "  " + d.bold.Render(d.title), ""}
	keys := d.words.f("↑/↓ to choose · enter to confirm · esc to leave")
	if d.listing {
		out = append(out, ansi.Truncate("  "+d.words.f("Find: %s", d.filter)+"▏", d.width, "…"), "")
		keys = d.words.f("type to find · ↑/↓ to choose · enter to confirm · esc to go back")
	} else {
		out = append(append(out, wrapped(d.words.f("OnlyBash works with a model of your choice. You can change it at any time."), d.width)...), "")
	}
	head := len(out)
	foot := []string{""}
	for _, l := range wrapped(keys, d.width) {
		foot = append(foot, d.dim.Render(l))
	}
	rows, wide := d.rows(), 0
	for _, c := range rows {
		wide = max(wide, ansi.StringWidth(c.label))
	}
	from, to := 0, len(rows)
	if room := max(1, d.height-head-len(foot)); d.listing && len(rows) > room { // the one chosen stays in view
		from = min(max(0, d.at-room/2), len(rows)-room)
		to = from + room
	}
	for i := from; i < to; i++ {
		c := rows[i]
		mark, label := "    ", c.label
		if !d.listing {
			label = strconv.Itoa(i+1) + ". " + label
		}
		if i == d.at {
			mark, label = "  "+d.on.Render("❯")+" ", d.on.Render(label)
		}
		line := mark + label
		if about := strings.Repeat(" ", wide-ansi.StringWidth(c.label)+2) + c.about; c.about != "" && ansi.StringWidth(line+about) < d.width {
			line += d.dim.Render(about)
		}
		out = append(out, ansi.Truncate(line, d.width, "…"))
	}
	if len(rows) == 0 {
		out = append(out, "    "+d.words.f("No provider has this in its name."))
	}
	out = append(out, foot...)
	if over := len(out) - d.height; over > 0 { // the choices are what counts
		out = out[min(over, head):]
		out = out[:min(len(out), d.height)]
	}
	return strings.Join(out, "\n")
}

// askSignIn shows the question on the terminal; nil when the person left.
var askSignIn = func(d *signInDialog, in io.Reader, out *os.File) (*signInChoice, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	_, err := tea.NewProgram(d, tea.WithContext(ctx), tea.WithoutSignalHandler(), tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen()).Run()
	if ctx.Err() != nil {
		return nil, nil
	}
	return d.chosen, err
}

// firstSignIn asks and signs in. done says that a turn can run now;
// otherwise code is how the program ends, or -1 when the person chose nothing.
func firstSignIn(cfg *config.Config, in io.Reader, out *os.File, stdout, stderr io.Writer) (code int, done bool) {
	title := "How do you want to sign in?"
	if !cfg.NoSignIn() {
		title = "Which provider should OnlyBash use?"
	}
	first, all := signInChoices(cfg)
	c, err := askSignIn(newSignInDialog(title, first, all, lipgloss.NewRenderer(out)), in, out)
	if err != nil || c == nil {
		return -1, false
	}
	name := c.provider
	if !c.ready {
		key, ps, _ := cfg.LookupProvider(name)
		if ps.Local || ps.InCloud() || ps.BaseURL == "" { // no key makes it work
			fmt.Fprintln(stdout, howToStart(cfg, key, ps))
			return exitOK, false
		}
		if name, code = providerLogin([]string{name}, stdout, stderr); code != exitOK {
			return code, false
		}
	}
	loadedConfig = sync.OnceValue(readConfig) // what was read before knows no sign-in
	// With another key about, the new one alone does not say which provider
	// counts; a local server is never taken unasked.
	if now := loadedConfig(); now == nil || now.Provider != name || !now.Configured(name) || c.ready {
		if err := config.SetSetting("provider", name); err != nil {
			return fail(stderr, err), false
		}
		loadedConfig = sync.OnceValue(readConfig)
	}
	return exitOK, true
}

// howToStart says what a provider needs that the terminal cannot ask for.
func howToStart(cfg *config.Config, name string, ps config.ProviderSettings) string {
	if ps.Local && ps.Start != "" {
		return firstNonEmptyStr(ps.Title, name) + " does not run on this computer. Start it: " + ps.Start + " · then start onlybash again, which finds it"
	}
	if p := cfg.ProviderProblem(name); p != "" {
		return p + "\nThen use it: onlybash config set provider " + name + " · and start onlybash again"
	}
	return "Use it: onlybash config set provider " + name + " · then start onlybash again"
}

// keyTries is how often a refused key is asked for again.
const keyTries = 3

// askKey asks for a provider's key until the provider takes it. Only a refusal
// counts: without a network the key is taken as it is.
func askKey(name string, ask func() (string, error), check func(key string) error, stdout io.Writer) (string, error) {
	for try := 1; ; try++ {
		key, err := ask()
		if err != nil || key == "" {
			return key, err
		}
		fmt.Fprintln(stdout, "Checking the key…")
		err = check(key)
		if kind, _ := model.FailureKind(err); err == nil || kind != "authentication_failed" {
			return key, nil
		}
		if try == keyTries {
			return "", errors.New(name + " refused this key too. Nothing was stored. A new key: see your account at " + name + " · then: onlybash auth login " + name)
		}
		fmt.Fprintf(stdout, "✗ %s refused this key. Paste it again (ctrl+c to leave).\n", name)
	}
}

// checkKey asks the provider for its models with key.
func checkKey(name string) func(key string) error {
	return func(key string) error {
		cfg := loadedConfig()
		if cfg == nil {
			return nil
		}
		_, ps, ok := cfg.LookupProvider(name)
		if !ok || ps.InCloud() || !ps.Discover() {
			return nil
		}
		pc, err := cfg.ProviderConfigFor(name, "")
		if err != nil {
			return nil
		}
		pc.APIKey, pc.KeySource = key, auth.Mask(key)
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_, err = model.ListModelInfo(ctx, pc)
		return err
	}
}
