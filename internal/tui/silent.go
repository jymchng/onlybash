package tui

import (
	"fmt"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// silentWait is a provider that sends nothing (model.waiting), shown where a
// retry is: "Waiting for the provider · will retry in 4m 40s · check your
// network".
type silentWait struct {
	again bool // the request is sent again at the end
	other bool // or to another model; with neither, the turn fails
	local bool // the provider is on this computer
}

func newSilentWait(ev *core.Event, now time.Time) *retryWait {
	left, _ := ev.Data["left_ms"].(float64)
	return &retryWait{
		until:  now.Add(time.Duration(left) * time.Millisecond),
		silent: &silentWait{again: ev.Data["again"] == true, other: ev.Data["another_model"] == true, local: ev.Data["local"] == true},
	}
}

func (s *silentWait) hint() string {
	if s.local {
		return i18n.T("the model may still be loading")
	}
	return i18n.T("check your network")
}

func (r *retryWait) silentLine(now time.Time) string {
	what, after := i18n.T("will give up in %s"), i18n.T("giving up now")
	switch {
	case r.silent.again:
		what, after = i18n.T("will retry in %s"), i18n.T("retrying now")
	case r.silent.other:
		what, after = i18n.T("will ask another model in %s"), i18n.T("asking another model")
	}
	left := r.until.Sub(now).Round(time.Second)
	if left > 24*time.Hour { // API_TIMEOUT_MS=0
		return i18n.T("Waiting for the provider")
	}
	if left > 0 {
		after = fmt.Sprintf(what, shortDuration(left))
	}
	return i18n.T("Waiting for the provider") + " · " + after
}

// silentFits reports whether the hint has room behind the line; else it has
// a line of its own. The room is measured with the longest time.
func (m *model) silentFits(r *retryWait) bool {
	return m.width == 0 || m.width >= ansi.StringWidth("  -  "+i18n.T("Waiting for the provider")+" - "+i18n.F("will ask another model in %s", "59m 59s")+" - "+r.silent.hint())
}

// SilentProvider is a model.waiting event in one line, "" for its end.
func SilentProvider(data map[string]any) string {
	if data["over"] == true {
		return ""
	}
	now := time.Now()
	r := newSilentWait(&core.Event{Data: data}, now)
	return r.line(now) + " · " + r.silent.hint()
}
