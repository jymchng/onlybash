package tui

import (
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// pauseWords is a goal-max run's pause reason for a person.
func pauseWords(reason string) string {
	switch reason {
	case "rate_limited":
		return i18n.T("the provider's rate limit is reached")
	case "provider_away":
		return i18n.T("the provider does not answer")
	case "provider_refused":
		return i18n.T("the provider refuses it")
	}
	return strings.ReplaceAll(reason, "_", " ")
}

// flowPaused keeps why the run is paused, and until when, in step with its
// events.
func (m *model) flowPaused(ev *core.Event) {
	r := m.flow.run
	switch ev.Type {
	case "workflow.paused":
		r.PauseReason, _ = ev.Data["reason"].(string)
		r.PauseDetail, _ = ev.Data["detail"].(string)
		r.ResumeAt = nil
		at, _ := ev.Data["resume_at"].(string)
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			r.ResumeAt = &t
		}
	case "workflow.resumed", "workflow.phase", "workflow.cancelled", "workflow.completed", "workflow.failed":
		r.PauseReason, r.PauseDetail, r.ResumeAt = "", "", nil
	}
}
