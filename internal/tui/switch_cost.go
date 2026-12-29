package tui

// The question before /model or /effort when the provider still has a long
// conversation in its cache (card #281), after Claude Code's documentation:
// each model has a cache of its own, and on many models each effort level
// too, so the next request reads everything again at the full price.

import (
	"path"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	llm "github.com/jymchng/onlybash/internal/model"
)

// askFromTokens is the shortest conversation worth a question: at $5 per
// million tokens it costs $0.25 to read again.
const askFromTokens = 50_000

// lastAnswer is what the provider reported about its last answer in the main
// conversation, and what was asked for: nil for one not answered here.
type lastAnswer struct {
	_                       [0]func()
	provider, model, effort string
	refused                 bool  // the provider takes no effort for the model
	cached                  int64 // tokens read from its cache or written to it
	written                 bool
	at                      time.Time
}

func (m *model) noteAnswer(ev *core.Event) {
	text := func(k string) string { s, _ := ev.Data[k].(string); return s }
	read, _ := ev.Data["cache_read_tokens"].(float64)
	write, _ := ev.Data["cache_write_tokens"].(float64)
	refused, _ := ev.Data["effort_refused"].(bool)
	m.answered = &lastAnswer{provider: text("provider"), model: text("model"), effort: text("effort"),
		refused: refused, cached: int64(read + write), written: write > 0, at: time.Now()}
	if !ev.At.IsZero() && ev.At.Before(m.answered.at) {
		m.answered.at = ev.At // read again after a lost connection
	}
}

// switchAsk is the open question.
type switchAsk struct {
	title, text, keep string
	yes, no           func(*model) tea.Cmd
	pauseEnds         time.Time // Enter counts from here on, see questionPause
}

func (m *model) askSwitch(a *switchAsk) {
	a.pauseEnds = time.Now().Add(questionPause)
	m.switchAsk, m.panelFocus = a, false
}

func (m *model) handleSwitchKey(msg tea.KeyMsg) tea.Cmd {
	a := m.switchAsk
	switch msg.Type {
	case tea.KeyEsc:
		m.switchAsk = nil
		return a.no(m)
	case tea.KeyEnter:
		if time.Now().After(a.pauseEnds) {
			m.switchAsk = nil
			return a.yes(m)
		}
		a.pauseEnds = time.Now().Add(questionPause)
	case tea.KeyRunes, tea.KeySpace: // typing on: the Enter after it is no answer
		a.pauseEnds = time.Now().Add(questionPause)
	}
	return nil
}

func (m *model) renderSwitchAsk(width int) string {
	a, st := m.switchAsk, m.styles
	if width <= 0 {
		width = 80
	}
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", width)) + "\n")
	for i, part := range []string{a.title, a.text, i18n.F("enter to change · esc to keep %s", a.keep)} {
		if i > 0 {
			b.WriteString("\n")
		}
		for _, l := range wrapText(part, max(10, min(width, flowWidth)-4)) {
			switch i {
			case 0:
				l = st.bold.Render(l)
			case 2:
				l = st.dim.Render(l)
			}
			b.WriteString("  " + l + "\n")
		}
	}
	return b.String()
}

// modelSwitchCost is the text to confirm before the conversation goes on with
// provider's model id, "" when there is nothing to say.
func (m *model) modelSwitchCost(provider, id string) string {
	st := switchSettings()
	if l := m.answered; l == nil || l.model == id && sameProvider(st, l.provider, provider) {
		return ""
	}
	return m.rereads(st, provider, id, i18n.T("Each model has a cache of its own"))
}

// effortSwitchCost is the same for /effort level. A change that does not
// reach the provider costs nothing.
func (m *model) effortSwitchCost(level string, session bool) string {
	l, id, st := m.answered, m.opts.Model, switchSettings()
	if l == nil || l.refused || l.model != id || !sameProvider(st, l.provider, m.provider) || !effortInCache(st, m.provider, id) {
		return ""
	}
	next := m.opts
	switch {
	case effortAbout[level] != "":
		next.Effort, next.EffortPicked = level, true
	case effortReset(level):
		next.Effort, next.EffortPicked = "", false
		if !session {
			next.SavedEffort = next.SavedEffort.Without(m.currentModelName())
		}
	default:
		return ""
	}
	runs := func(level string) string {
		if level = next.SavedEffort.Taken(m.provider, id, level); level == "" {
			return defaultEffort(id)
		}
		return level
	}
	if runs(l.effort) == runs(next.effortFor(id).level) {
		return ""
	}
	return m.rereads(st, m.provider, id, i18n.T("With this model each effort level has a cache of its own"))
}

// rereads says what of the cache a change to provider's model id gives up, ""
// for a short conversation or a cache that has expired.
func (m *model) rereads(st *config.Settings, provider, id, why string) string {
	l := m.answered
	if l.model == "" || l.cached < askFromTokens || time.Since(l.at) >= cacheLife(st, l.provider) {
		return ""
	}
	text := i18n.F("The provider has %s tokens of this conversation in its cache. %s, so the next request reads them again without it", humanTokens(l.cached), why)
	now := time.Now()
	if p, ok := st.PricingFor(provider, id); ok && p.InputPerMTok > 0 {
		p = p.At(now)
		rate := p.InputPerMTok
		if _, ps, _ := st.LookupProvider(provider); ps.API == string(llm.WireAnthropic) || l.written && sameProvider(st, l.provider, provider) {
			rate = p.CacheWriteRate() // these charge for keeping them, too
			if cacheLife(st, provider) >= time.Hour {
				rate = p.CacheWriteHourRate()
			}
		}
		text += i18n.T(": about ") + aboutUSD(l.cached, rate)
		if p, ok := st.PricingFor(l.provider, l.model); ok && p.CacheReadPerMTok > 0 {
			text += i18n.T(" instead of ") + aboutUSD(l.cached, p.At(now).CacheReadRate())
		}
	}
	return text + "."
}

func aboutUSD(tokens int64, perMTok float64) string {
	usd := float64(tokens) / 1e6 * perMTok
	if usd < 0.01 {
		return i18n.T("less than $0.01")
	}
	return i18n.Dollars(usd, 2)
}

func switchSettings() *config.Settings {
	st, err := config.LoadSettings()
	if err != nil {
		return config.BuiltinSettings()
	}
	return st
}

// sameProvider compares names and aliases; "" is the server's default.
func sameProvider(st *config.Settings, a, b string) bool {
	x, _, _ := st.LookupProvider(a)
	y, _, _ := st.LookupProvider(b)
	return x == y || a == "" || b == ""
}

// openAICache: OpenAI's own cache, whose rules OpenAI documents.
func openAICache(st *config.Settings, provider string) bool {
	key, _, _ := st.LookupProvider(provider)
	return key == "openai" || key == "chatgpt" || key == "azure"
}

// cacheLife is promptCacheTTL as the provider keeps it: a day is OpenAI's
// only, the others stop at an hour.
func cacheLife(st *config.Settings, provider string) time.Duration {
	switch _, ttl := config.PromptCachePolicy(); {
	case ttl == "24h" && openAICache(st, provider):
		return 24 * time.Hour
	case ttl == "1h" || ttl == "24h":
		return time.Hour
	}
	return 5 * time.Minute
}

// effortInCache reports whether another effort level loses the cache. Known
// from the vendors' prompt-caching pages for Claude (output_config.effort is
// rendered into the prompt) and OpenAI's models (reasoning.effort can rewrite
// the hidden instructions); see docs/configuration.md. Nobody says so of others.
func effortInCache(st *config.Settings, provider, id string) bool {
	family, _ := llm.ClaudeVersion(id)
	return family != "" || openAICache(st, provider) || strings.HasPrefix(strings.ToLower(path.Base(id)), "gpt-")
}

// defaultEffort is the level a Claude model runs at when none is sent: asking
// for that one keeps the cache. "" for other models.
func defaultEffort(id string) string {
	switch family, _ := llm.ClaudeVersion(id); llm.CanonicalName(id) {
	case "claude-opus-5-6", "claude-opus-5-5", "claude-sonnet-5-6", "claude-haiku-5-5":
		return "medium"
	default:
		if family != "" {
			return "high"
		}
	}
	return ""
}
