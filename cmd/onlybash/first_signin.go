package main

// The first start with no provider set up asks how to sign in, as Claude
// Code's first start does (card #486). Without a terminal to ask on, and
// after esc, the sentence with the commands stays.

import (
	"context"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type signInChoice struct{ provider, label, about string }

// signInChoices are the ways in; the last one shows all providers.
var signInChoices = []signInChoice{
	{"codex", "ChatGPT account", "uses your plan, signs in with the browser"},
	{"anthropic", "Anthropic API key", ""},
	{"openai", "OpenAI API key", ""},
	{"openrouter", "OpenRouter API key", "models of many companies"},
	{"", "Another provider", "lists them all, local ones too"},
}

type signInDialog struct {
	width, height int
	at            int
	chosen        *signInChoice
	bold, dim, on lipgloss.Style
}

func newSignInDialog(r *lipgloss.Renderer) *signInDialog {
	return &signInDialog{bold: r.NewStyle().Bold(true), dim: r.NewStyle().Faint(true), on: r.NewStyle().Foreground(lipgloss.Color("6"))}
}

func (d *signInDialog) Init() tea.Cmd { return nil }

func (d *signInDialog) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		d.width, d.height = msg.Width, msg.Height
	case tea.KeyMsg:
		n := len(signInChoices)
		switch key := msg.String(); key {
		case "up", "ctrl+p":
			d.at = (d.at + n - 1) % n
		case "down", "ctrl+n", "tab":
			d.at = (d.at + 1) % n
		case "enter":
			d.chosen = &signInChoices[d.at]
			return d, tea.Quit
		case "esc", "ctrl+c", "ctrl+d":
			return d, tea.Quit
		default: // a digit, typed or pasted alone
			if i, err := strconv.Atoi(key); err == nil && i >= 1 && i <= n {
				d.at, d.chosen = i-1, &signInChoices[i-1]
				return d, tea.Quit
			}
		}
	}
	return d, nil
}

func (d *signInDialog) View() string {
	if d.width == 0 {
		return ""
	}
	out := []string{"", "  " + d.bold.Render("How do you want to sign in?"), ""}
	out = append(append(out, wrapped("OnlyBash works with a model of your choice. You can change it at any time.", d.width)...), "")
	head, wide := len(out), 0
	for _, c := range signInChoices {
		wide = max(wide, len(c.label))
	}
	for i, c := range signInChoices {
		mark, label := "    ", strconv.Itoa(i+1)+". "+c.label
		if i == d.at {
			mark, label = "  "+d.on.Render("❯")+" ", d.on.Render(label)
		}
		line := mark + label
		if about := strings.Repeat(" ", wide-len(c.label)+2) + c.about; c.about != "" && ansi.StringWidth(line+about) < d.width {
			line += d.dim.Render(about)
		}
		out = append(out, ansi.Truncate(line, d.width, "…"))
	}
	out = append(out, "")
	for _, l := range wrapped("↑/↓ to choose · enter to confirm · esc to leave", d.width) {
		out = append(out, d.dim.Render(l))
	}
	if over := len(out) - d.height; over > 0 { // the choices are what counts
		out = out[min(over, head):]
		out = out[:min(len(out), d.height)]
	}
	return strings.Join(out, "\n")
}

// askSignIn shows the question on the terminal; nil when the person left.
var askSignIn = func(in io.Reader, out *os.File) (*signInChoice, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	d := newSignInDialog(lipgloss.NewRenderer(out))
	_, err := tea.NewProgram(d, tea.WithContext(ctx), tea.WithoutSignalHandler(), tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen()).Run()
	if ctx.Err() != nil {
		return nil, nil
	}
	return d.chosen, err
}

// firstSignIn asks and signs in. done says that a turn can run now;
// otherwise code is how the program ends, or -1 when the person chose nothing.
func firstSignIn(in io.Reader, out *os.File, stdout, stderr io.Writer) (code int, done bool) {
	c, err := askSignIn(in, out)
	if err != nil || c == nil {
		return -1, false
	}
	if c.provider == "" {
		code := runConfig([]string{"providers"}, stdout, stderr)
		io.WriteString(stdout, "\nSign in to one: onlybash auth login NAME · then start onlybash again\n")
		return code, false
	}
	if _, code = providerLogin([]string{c.provider}, stdout, stderr); code != exitOK {
		return code, false
	}
	loadedConfig = sync.OnceValue(readConfig) // what was read before knows no sign-in
	return exitOK, true
}
