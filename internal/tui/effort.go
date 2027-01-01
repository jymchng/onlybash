package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
	llm "github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// effortAbout is what each level of config.EffortLevels is for.
var effortAbout = map[string]string{
	"low":    i18n.Mark("quick answers and simple edits; fewest tokens"),
	"medium": i18n.Mark("most everyday tasks"),
	"high":   i18n.Mark("careful work on harder problems"),
	"xhigh":  i18n.Mark("long, difficult coding and agent work"),
	"max":    i18n.Mark("the hardest problems, when cost matters least"),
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
	return i18n.T("a level of your own, sent as it is; only your provider knows what it does")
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

// effortCommand runs /effort, after a question when the change makes the
// provider read a long conversation again.
func (m *model) effortCommand(args string) {
	m.opts.SavedEffort = m.opts.SavedEffort.WithLimits()
	level, session := parseEffort(args)
	if level == "" && !session && m.openEffort() {
		return
	}
	if word, rest, _ := strings.Cut(level, " "); word == ultracode {
		m.setUltracode(rest)
		return
	}
	text := m.effortSwitchCost(level, session)
	if text == "" {
		m.setEffort(args)
		return
	}
	now := m.effortFor(m.provider, m.opts.Model)
	keep := firstNonEmptyStr(now.level, "auto")
	m.askSwitch(&switchAsk{title: i18n.F("Change the effort to %s?", level), text: text, keep: keep,
		yes: func(m *model) tea.Cmd { m.setEffort(args); return nil },
		no: func(m *model) tea.Cmd {
			m.sessionReply(strings.TrimSpace("/effort "+args), i18n.F("Not changed. Effort level: %s.", now.String()), false)
			return nil
		}})
}

// setEffort applies /effort: a level is for this session's next turns and,
// except max and with --session, kept in the settings for the model in use.
func (m *model) setEffort(args string) {
	id, provider := m.currentModelName(), m.provider
	if e := m.viewedEntry(); e != nil && e.Provider != "" {
		provider = e.Provider
	}
	said, failed := m.effortText(provider, id, args)
	m.sessionReply(strings.TrimSpace("/effort "+args), said, failed)
}

// effortText does what /effort says and tells it.
func (m *model) effortText(provider, id, args string) (text string, failed bool) {
	level, session := parseEffort(args)
	usage := i18n.F("/effort LEVEL [--session]. LEVEL is %s, auto, ultracode [on|off], or a level of your provider's own, one word.", strings.Join(config.EffortLevels, ", "))
	var said []string
	say := sayTo(&said)
	switch {
	case (level == "" || level == "status") && !session:
		say(i18n.Mark("Effort level: %s."), m.effortFor(provider, id))
		if m.opts.ultracodeOn() {
			say(i18n.Mark("Ultracode is on: the model plans workflows without being asked."))
		}
		if low := m.opts.SavedEffort.Passed(id); low != "" && m.opts.effortFor(id).from == "" {
			say(i18n.Mark("effortLevel (%s) in user settings is not used for %s: choose a level here to save one for it."), low, id)
		}
		if level == "" {
			say(i18n.Mark("Usage: %s"), usage)
		}
	case isEffort(level):
		m.opts.Effort, m.opts.EffortPicked = level, true
		switch {
		case level == "max":
			say(i18n.Mark("Set effort level to max for this session only (max is never saved): %s."), aboutEffort(level))
		case session:
			say(i18n.Mark("Set effort level to %s for this session only: %s."), level, aboutEffort(level))
		default:
			next, err := m.opts.SavedEffort.Save(id, level)
			if err != nil {
				say(i18n.Mark("Set effort level to %s for this session only: it could not be saved: %v"), level, err)
				failed = true
				break
			}
			m.opts.SavedEffort = next
			say(i18n.Mark("Set effort level to %s, saved for %s in new sessions: %s."), level, id, aboutEffort(level))
			if s := next.For(id); s.Key != "modelSettings" || s.Path != config.SettingsPath() {
				say(i18n.Mark("In this folder new sessions still start with %s (%s)."), s.Level, savedIn(s))
			}
		}
		if e := m.effortFor(provider, id); e.from == envvar.EffortLevel || e.taken != level {
			say(i18n.Mark("In force now: %s."), e)
		}
	case effortReset(level):
		m.opts.Effort, m.opts.EffortPicked = "", false
		if session {
			say(i18n.Mark("Cleared this session's effort level."))
		} else if next, err := m.opts.SavedEffort.Save(id, ""); err != nil {
			say(i18n.Mark("Cleared this session's effort level, but not the saved one: %v"), err)
			failed = true
		} else {
			m.opts.SavedEffort = next
			say(i18n.Mark("Cleared the effort level of this session and the one saved for %s."), id)
		}
		say(i18n.Mark("Effort level: %s."), m.effortFor(provider, id))
	default:
		if _, meant := llm.ReadEffort(level); meant != "" {
			say(i18n.Mark("Unknown effort level %q. Did you mean %s? Nothing was changed."), level, meant)
		} else {
			say(i18n.Mark("Unknown effort level %q. Usage: %s"), level, usage)
		}
		failed = true
	}
	return strings.Join(said, " "), failed
}

// sayTo adds sentences to said: marked ones, which it translates.
//
//go:noinline
func sayTo(said *[]string) func(format string, a ...any) {
	return func(format string, a ...any) { *said = append(*said, fmt.Sprintf(i18n.Look(format), a...)) }
}
