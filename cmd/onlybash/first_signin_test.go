package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

func signInKeys(t *testing.T, w, h int, keys ...tea.KeyMsg) *signInDialog {
	t.Helper()
	freshHome(t)
	old := lookLocal
	lookLocal = func(context.Context, string) model.Local { return model.Local{} }
	t.Cleanup(func() { lookLocal = old })
	first, all := signInChoices(loadedConfig())
	d := newSignInDialog("How do you want to sign in?", first, all, lipgloss.NewRenderer(io.Discard))
	d.Update(tea.WindowSizeMsg{Width: w, Height: h})
	for _, k := range keys {
		d.Update(k)
	}
	return d
}

func signInText(text string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)} }

// The first start asks how to sign in: arrows and enter, or a digit.
func TestSignInDialog(t *testing.T) {
	down, enter, esc := tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyEsc}
	for want, keys := range map[string][]tea.KeyMsg{
		"codex":     {enter},
		"anthropic": {down, enter},
		"openai":    {signInText("3")},
		"":          {signInText("explain 1"), esc},
		"gemini":    {signInText("5"), signInText("g"), signInText("e"), signInText("m"), enter},
		"groq":      {signInText("5"), signInText("x"), {Type: tea.KeyBackspace}, signInText("groq"), enter},
	} {
		d := signInKeys(t, 80, 24, keys...)
		got := ""
		if d.chosen != nil {
			got = d.chosen.provider
		}
		if got != want {
			t.Errorf("%v took %q, want %q", keys, got, want)
		}
	}
	if d := signInKeys(t, 80, 24, signInText("5"), signInText("zzz"), enter); d.chosen != nil || !strings.Contains(d.View(), "No provider has this") {
		t.Errorf("nothing found: %+v\n%s", d.chosen, d.View())
	}
	if d := signInKeys(t, 80, 24, signInText("5"), esc); d.listing || d.at != len(d.first)-1 {
		t.Errorf("esc in the list leads to %+v", d)
	}
	for _, size := range [][2]int{{160, 50}, {60, 20}, {40, 8}, {24, 6}} {
		for _, listing := range []bool{false, true} {
			want := "❯ 1. ChatGPT account"
			var keys []tea.KeyMsg
			if listing {
				keys, want = []tea.KeyMsg{signInText("5"), {Type: tea.KeyUp}}, "❯ xAI" // the last one
			}
			lines := strings.Split(signInKeys(t, size[0], size[1], keys...).View(), "\n")
			if len(lines) > size[1] || !strings.Contains(strings.Join(lines, "\n"), want) {
				t.Errorf("%v: %d lines:\n%s", size, len(lines), strings.Join(lines, "\n"))
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > size[0] {
					t.Errorf("%v: too wide: %q", size, l)
				}
			}
		}
	}
	for _, c := range signInWays {
		if _, _, ok := loadedConfig().LookupProvider(c.provider); !ok {
			t.Errorf("no provider %s", c.provider)
		}
	}
}

// What is there already comes first: a server that runs here, and keys of the
// environment (card #510).
func TestSignInOffersWhatIsThere(t *testing.T) {
	freshHome(t)
	old := lookLocal
	t.Cleanup(func() { lookLocal = old })
	lookLocal = func(_ context.Context, url string) model.Local {
		if strings.Contains(url, "11434") {
			return model.Local{Reachable: true, Detected: true, Models: []string{"a", "b"}}
		}
		return model.Local{}
	}
	first, _ := signInChoices(loadedConfig())
	if c := first[0]; c.provider != "ollama" || !c.ready || !strings.Contains(c.about, "2 models") {
		t.Errorf("first is %+v", c)
	}
	t.Setenv("GROQ_API_KEY", "a")
	t.Setenv("MISTRAL_API_KEY", "b")
	first, _ = signInChoices(loadedConfig())
	if first[0].provider != "groq" || first[0].about != "key in GROQ_API_KEY" || first[1].provider != "mistral" || first[2].provider != "ollama" {
		t.Errorf("with keys: %+v", first[:3])
	}

	var out, errOut strings.Builder
	oldAsk := askSignIn
	t.Cleanup(func() { askSignIn = oldAsk })
	askSignIn = func(d *signInDialog, _ io.Reader, _ *os.File) (*signInChoice, error) {
		if d.title != "Which provider should OnlyBash use?" {
			t.Errorf("asks: %s", d.title)
		}
		return &d.first[1], nil
	}
	if code, done := firstSignIn(loadedConfig(), nil, nil, &out, &errOut); code != exitOK || !done || defaultProvider() != "mistral" {
		t.Errorf("%d %v %s: %s", code, done, defaultProvider(), errOut.String())
	}
	if cfg, err := config.Load(); err != nil || cfg.NothingSetUp() || cfg.Provider != "mistral" {
		t.Errorf("the next start: %+v %v", cfg, err)
	}
}

func TestFirstSignIn(t *testing.T) {
	freshHome(t)
	oldLook, old := lookLocal, askSignIn
	t.Cleanup(func() { lookLocal, askSignIn = oldLook, old })
	lookLocal = func(context.Context, string) model.Local { return model.Local{} }
	answer := func(c *signInChoice, err error) {
		askSignIn = func(*signInDialog, io.Reader, *os.File) (*signInChoice, error) { return c, err }
	}
	var out, errOut strings.Builder
	answer(nil, nil)
	if code, done := firstSignIn(loadedConfig(), nil, nil, &out, &errOut); code >= 0 || done {
		t.Errorf("esc: %d %v", code, done)
	}
	answer(nil, errors.New("no screen"))
	if code, done := firstSignIn(loadedConfig(), nil, nil, &out, &errOut); code >= 0 || done {
		t.Errorf("no screen: %d %v", code, done)
	}
	for provider, want := range map[string]string{"ollama": "ollama serve", "vertex": "ANTHROPIC_VERTEX_PROJECT_ID", "openai-compatible": "baseUrl"} {
		out.Reset()
		answer(&signInChoice{provider: provider}, nil)
		if code, done := firstSignIn(loadedConfig(), nil, nil, &out, &errOut); code != exitOK || done || !strings.Contains(out.String(), want) {
			t.Errorf("%s: %d %v %s", provider, code, done, out.String())
		}
	}
}

// A key that the provider refuses is asked for again and not stored; one that
// cannot be checked is taken.
func TestRefusedKeyIsAskedForAgain(t *testing.T) {
	refused := func(key string) error {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()
		if key == "right" {
			return nil
		}
		_, err := model.ListModelInfo(context.Background(), model.ProviderConfig{Name: "p", Wire: model.WireOpenAI, APIKey: key, BaseURL: srv.URL, ExactBaseURL: true})
		return err
	}
	for _, c := range []struct {
		keys  []string
		check func(string) error
		want  string
		asked int
		fails bool
	}{
		{[]string{"right"}, refused, "right", 1, false},
		{[]string{"wrong", "right"}, refused, "right", 2, false},
		{[]string{"a", "b", "c", "right"}, refused, "", 3, true},
		{[]string{"a"}, func(string) error { return errors.New("no network") }, "a", 1, false},
	} {
		asked := 0
		var out strings.Builder
		got, err := askKey("p", func() (string, error) { asked++; return c.keys[asked-1], nil }, c.check, &out)
		if got != c.want || asked != c.asked || (err != nil) != c.fails {
			t.Errorf("%v: %q after %d, %v\n%s", c.keys, got, asked, err, out.String())
		}
	}
}

// The conversation that opens after the question uses what the person chose,
// although the settings were read before (card #510).
func TestFirstSignInCountsAtOnce(t *testing.T) {
	freshHome(t)
	loadedConfig = sync.OnceValue(readConfig) // as in the program; freshHome's reads anew each time
	old := askSignIn
	t.Cleanup(func() { askSignIn = old })
	stdin := os.Stdin
	t.Cleanup(func() { os.Stdin = stdin })
	if got := defaultProvider(); got != "anthropic" {
		t.Fatalf("before: %s", got)
	}
	askSignIn = func(*signInDialog, io.Reader, *os.File) (*signInChoice, error) {
		return &signInChoice{provider: "openai"}, nil
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	_, _ = w.WriteString("sk-one\n")
	_ = w.Close()
	os.Stdin = r
	var out, errOut strings.Builder
	if code, done := firstSignIn(loadedConfig(), nil, nil, &out, &errOut); code != exitOK || !done {
		t.Fatalf("%d %v %s", code, done, errOut.String())
	}
	if got := defaultProvider(); got != "openai" {
		t.Errorf("signed in to openai, and the conversation opens with %s", got)
	}
}

// With several keys the question is which one counts, not how to sign in.
func TestNoSignInQuestionWithKeys(t *testing.T) {
	freshHome(t)
	load := func() *config.Config {
		t.Helper()
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	if c := load(); !c.NoSignIn() {
		t.Error("nothing is set up, and it does not ask")
	}
	for _, name := range []string{"groq", "mistral"} {
		if code, _, errOut := run("auth", "login", name, "--key", "k-"+name); code != exitOK {
			t.Fatal(errOut)
		}
	}
	if c := load(); !c.NothingSetUp() || c.NoSignIn() {
		t.Errorf("two keys: nothing set up %v, asks %v", c.NothingSetUp(), c.NoSignIn())
	}
}
