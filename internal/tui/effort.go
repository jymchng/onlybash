package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
	llm "github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/termtext"
)

// effortAbout is what each level of config.EffortLevels is for, in Claude
// Code's words.
var effortAbout = map[string]string{
	"low":    i18n.Mark("Quick, straightforward implementation with minimal overhead"),
	"medium": i18n.Mark("Balanced approach with standard implementation and testing"),
	"high":   i18n.Mark("Comprehensive implementation with extensive testing and documentation"),
	"xhigh":  i18n.Mark("Deeper reasoning than high, just below maximum (on supported models)"),
	"max":    i18n.Mark("Maximum capability with deepest reasoning. May use excessive tokens resulting in long response times or overthinking. Use sparingly for the hardest tasks."),
}

// effortInForce is a reasoning effort level, where it comes from, and what
// the model runs at.
type effortInForce struct {
	level, from, taken string
	limit              string // maxEffortLevel, when it keeps a level of one's own out
}

// ownLevel reports a level that is none of config.EffortLevels.
func ownLevel(level string) bool { return level != "" && !llm.KnownEffort(level) }

// aboutEffort is what a level is for.
func aboutEffort(level string) string {
	if about := effortAbout[level]; about != "" {
		return i18n.Look(about)
	}
	return i18n.T("A level of your own, sent as it is; only your provider knows what it does")
}

// effortFor is the level for a model, by the first of: the variable, /effort
// in this session, --effort, the settings.
func (o *Options) effortFor(id string) effortInForce {
	said := envvar.Get(envvar.EffortLevel)
	if v := strings.ToLower(said); v == "auto" || v == "unset" {
		return effortInForce{from: envvar.EffortLevel}
	}
	if level, _ := llm.ReadEffort(said); level != "" {
		return effortInForce{level: level, from: envvar.EffortLevel}
	}
	switch {
	case o.Effort != "" && o.EffortPicked:
		return effortInForce{level: o.Effort, from: i18n.T("chosen in this session")}
	case o.Effort != "":
		return effortInForce{level: o.Effort, from: "--effort"}
	}
	if s := o.SavedEffort.For(id); s.Level != "" {
		return effortInForce{level: s.Level, from: savedIn(s)}
	}
	return effortInForce{}
}

func isEffort(level string) bool {
	read, _ := llm.ReadEffort(level)
	return read != "" && read == level
}

// savedIn names the file first: a narrow /status cuts the end.
func savedIn(s config.SavedEffort) string {
	where := s.Path
	if where != "--settings" {
		name := settingsSourceName(where)
		where = strings.ToLower(name[:1]) + name[1:]
	}
	if s.Key == "modelSettings" {
		return where + i18n.T(", for this model")
	}
	return where + ", " + s.Key
}

// EffortLevel is the level this conversation's turns ask for, or "".
func (o *Options) EffortLevel() string { return o.effortFor(o.Model).level }

// PutEffort puts the level into a task's metadata.
func (o *Options) PutEffort(md map[string]string) {
	e := o.effortFor(o.Model)
	if e.level != "" {
		md["effort"] = e.level
	}
	if o.ultracodeOn() {
		md[runtime.UltracodeKey] = "true"
	}
	if e.from == envvar.EffortLevel {
		md[runtime.EffortFixedKey] = "true"
	}
}

// effortFor is Options.effortFor with what the model runs at.
func (m *model) effortFor(provider, id string) effortInForce {
	e := m.opts.effortFor(id)
	e.taken = m.opts.SavedEffort.Taken(provider, id, e.level)
	if ownLevel(e.level) && e.taken != e.level {
		e.limit = m.opts.SavedEffort.Cap(id)
	}
	return e
}

func (e effortInForce) String() string {
	switch {
	case e.level == "" && e.taken != "":
		return i18n.F("auto, which runs as %s (maxEffortLevel)", e.taken)
	case e.level == "" && e.from != "":
		return i18n.F("auto: no level is sent (%s)", e.from)
	case e.level == "":
		return i18n.T("auto (the provider's default)")
	case e.limit != "" && e.taken == "":
		return i18n.F("%s (%s), which is not sent: maxEffortLevel is %s, and no level of your own passes a limit", e.level, e.from, e.limit)
	case e.limit != "":
		return i18n.F("%s (%s), which runs as %s: maxEffortLevel is set, and no level of your own passes a limit", e.level, e.from, e.taken)
	case e.taken == "" && ownLevel(e.level):
		return i18n.F("%s (%s), but this model does not take it, so none is sent", e.level, e.from)
	case e.taken == "":
		return i18n.F("%s (%s), but this model takes no level, so none is sent", e.level, e.from)
	case e.taken != e.level:
		return i18n.F("%s (%s), which runs as %s on this model", e.level, e.from, e.taken)
	}
	return e.level + " (" + e.from + ")"
}

// effortReset reports a word for no level of one's own.
func effortReset(level string) bool {
	return level == "auto" || level == "default" || level == "reset"
}

// parseEffort reads the words after /effort. A level of one's own stays as it
// is written.
func parseEffort(args string) (level string, session bool) {
	for _, w := range strings.Fields(args) {
		if lower := strings.ToLower(w); lower == "--session" {
			session = true
			continue
		} else if read, _ := llm.ReadEffort(w); read == "" || level != "" {
			w = lower
		} else {
			w = read
		}
		if level != "" {
			level += " "
		}
		level += w
	}
	return level, session
}

// effortChange is what /effort or its slider is to do.
type effortChange struct {
	args  string // as typed after /effort
	shown string // the command the reply stands under
	ultra *bool  // the slider's switch, when it was moved too
}

// effortCommand runs /effort.
func (m *model) effortCommand(args string) {
	m.opts.SavedEffort = m.opts.SavedEffort.WithLimits()
	level, session := parseEffort(args)
	if level == "" && !session && m.openEffort() {
		return
	}
	if word, rest, _ := strings.Cut(level, " "); word == ultracode {
		m.setUltracode(strings.TrimSpace("/effort "+args), rest)
		return
	}
	m.changeEffort(effortChange{args: args, shown: strings.TrimSpace("/effort " + args)})
}

// changeEffort does c, after a question when the change makes the provider
// read a long conversation again.
func (m *model) changeEffort(c effortChange) {
	level, session := parseEffort(c.args)
	text := m.effortSwitchCost(level, session)
	if text == "" {
		m.setEffort(c)
		return
	}
	now := m.effortFor(m.provider, m.opts.Model)
	keep := firstNonEmptyStr(now.level, "auto")
	m.askSwitch(&switchAsk{title: i18n.F("Change the effort to %s?", level), text: text, keep: keep,
		yes: func(m *model) tea.Cmd { m.setEffort(c); return nil },
		no: func(m *model) tea.Cmd {
			m.sessionReply(c.shown, i18n.F("Not changed. Effort level: %s.", now.String()), false)
			return nil
		}})
}

// setEffort applies /effort: a level is for this session's next turns and,
// except max and with --session, kept in the settings for the model in use.
func (m *model) setEffort(c effortChange) {
	id, provider := m.currentModelName(), m.provider
	if e := m.viewedEntry(); e != nil && e.Provider != "" {
		provider = e.Provider
	}
	said, failed := m.effortText(provider, id, c.args)
	if c.ultra != nil {
		m.opts.Ultracode = c.ultra
		if *c.ultra {
			said += " · " + i18n.T("Ultracode on")
		} else {
			said += " · " + i18n.T("Ultracode off")
		}
	}
	m.sessionReply(c.shown, said, failed)
	if level, session := parseEffort(c.args); !failed && (level != "" && level != "status" || session) {
		m.showEffort()
	}
}

// effortText does what /effort says and tells it, in Claude Code's words where
// it has the same to say.
func (m *model) effortText(provider, id, args string) (text string, failed bool) {
	level, session := parseEffort(args)
	options := i18n.F("%s, or one word that your provider knows", strings.Join(config.EffortLevels, ", ")+", auto, status, ultracode [on|off]")
	var said []string
	say := sayTo(&said)
	switch {
	case (level == "" || level == "status") && !session:
		say("%s", m.effortStatus(provider, id))
		if m.opts.ultracodeOn() {
			say(i18n.Mark("Ultracode on"))
		}
		if low := m.opts.SavedEffort.Passed(id); low != "" && m.opts.effortFor(id).from == "" {
			say(i18n.Mark("effortLevel (%s) in user settings is not used for %s: choose a level here to save one for it"), low, id)
		}
		if level == "" {
			say(i18n.Mark("Options: %s"), options)
		}
	case isEffort(level):
		m.opts.Effort, m.opts.EffortPicked = level, true
		switch {
		case session || level == "max":
			say(i18n.Mark("Set effort level to %s (this session only): %s"), level, aboutEffort(level))
		default:
			next, err := m.opts.SavedEffort.Save(id, level)
			if err != nil {
				say(i18n.Mark("Set effort level to %s (this session only), as it could not be saved: %v"), level, err)
				failed = true
				break
			}
			m.opts.SavedEffort = next
			say(i18n.Mark("Set effort level to %s (saved as your default for %s in new sessions): %s"), level, id, aboutEffort(level))
			if s := next.For(id); s.Key != "modelSettings" || s.Path != config.SettingsPath() {
				say(i18n.Mark("In this folder new sessions still start with %s (%s)"), s.Level, savedIn(s))
			}
		}
		if e := m.effortFor(provider, id); e.from == envvar.EffortLevel || e.taken != level {
			say(i18n.Mark("In force now: %s"), e)
		}
	case effortReset(level):
		m.opts.Effort, m.opts.EffortPicked = "", false
		if session {
			say(i18n.Mark("Effort level set to auto (this session only)"))
		} else if next, err := m.opts.SavedEffort.Save(id, ""); err != nil {
			say(i18n.Mark("Effort level set to auto (this session only), as the saved one could not be removed: %v"), err)
			failed = true
		} else {
			m.opts.SavedEffort = next
			say(i18n.Mark("Effort level set to auto"))
		}
		if e := m.effortFor(provider, id); e.level != "" || e.from != "" || e.taken != "" { // another file, the variable or the limit
			say(i18n.Mark("In force now: %s"), e)
		}
	default:
		if _, meant := llm.ReadEffort(level); meant != "" {
			say(i18n.Mark("Unknown option: %s. Did you mean %s? Options: %s"), termtext.Printable(level), meant, options)
		} else {
			say(i18n.Mark("Unknown option: %s. Options: %s"), termtext.Printable(level), options)
		}
		failed = true
	}
	return strings.Join(said, " · "), failed
}

// effortStatus is the level in force, what it is for and where it comes from.
func (m *model) effortStatus(provider, id string) string {
	e := m.effortFor(provider, id)
	switch usual := defaultEffort(id); {
	case e.level != "" && e.taken == e.level:
		return i18n.F("Current effort level: %s (%s) · from: %s", e.level, aboutEffort(e.level), e.from)
	case e.level != "":
		return i18n.F("Current effort level: %s", e)
	case e.taken == "" && e.from == "" && usual != "":
		return i18n.F("Effort level: auto (currently %s)", usual)
	}
	return i18n.F("Effort level: %s", e)
}

// readLimits takes a maxEffortLevel that was set or lifted since, as the next
// turn does, for the places that show the level.
func (m *model) readLimits() {
	now := m.opts.SavedEffort.WithLimits()
	if id := m.opts.Model; now.Cap(id) != m.opts.SavedEffort.Cap(id) {
		m.opts.SavedEffort = now
	}
}

// runningEffort is the level the model runs at, "" when that is not known.
func (m *model) runningEffort(provider, id string) string {
	if e := m.effortFor(provider, id); e.level != "" || e.taken != "" {
		return e.taken
	}
	return defaultEffort(id)
}

// sayTo adds sentences to said: marked ones, which it translates.
//
//go:noinline
func sayTo(said *[]string) func(format string, a ...any) {
	return func(format string, a ...any) { *said = append(*said, fmt.Sprintf(i18n.Look(format), a...)) }
}

// withEffort is the model as the start of a conversation names it: with the
// level it runs at, once one is chosen.
func withEffort(o *Options) string {
	if level := o.SavedEffort.Taken(o.Provider, o.Model, o.EffortLevel()); level != "" && o.EffortLevel() != "" {
		return i18n.F("%s with %s effort", o.Model, level)
	}
	return o.Model
}

// effortSigns stand before a level in the hint of a new conversation.
var effortSigns = map[string]string{"low": "○ ", "medium": "◐ ", "high": "● ", "xhigh": "◉ ", "max": "◈ "}

// sayEffortAtStart shows the level above the prompt for a few seconds after a
// new conversation has begun, as Claude Code does.
func (m *model) sayEffortAtStart() {
	if len(m.opts.History) == 0 && m.opts.InitialPrompt == "" {
		m.showEffort()
	}
}

// effortShown ends the notice of showEffort.
const effortShown = " · /effort"

// showEffort shows the level above the prompt for a few seconds, at the start
// and after each change. Another notice stays.
func (m *model) showEffort() {
	o := &m.opts
	if o.Model == "" || o.ScreenReader != "" || m.toast != "" && !strings.HasSuffix(m.toast, effortShown) || o.SavedEffort.Taken(m.provider, o.Model, "low") == "" {
		return
	}
	level := firstNonEmptyStr(m.runningEffort(m.provider, o.Model), "auto")
	text := effortSigns[level] + level
	if o.ultracodeOn() {
		text += " · " + ultracode
	}
	m.toast, m.toastUntil = text+effortShown, time.Now().Add(6*time.Second)
}

// effortShownEnds draws the screen again when the time of showEffort's notice
// is over: with nobody typing nothing else would take it away.
func (m *model) effortShownEnds() tea.Cmd {
	left := time.Until(m.toastUntil)
	if left <= 0 || !strings.HasSuffix(m.toast, effortShown) {
		return nil
	}
	return tea.Tick(left, func(time.Time) tea.Msg { return exitDisarmMsg{} })
}
