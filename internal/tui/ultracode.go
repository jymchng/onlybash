package tui

// Ultracode (PRD-081): as in Claude Code the word in a typed prompt asks for a
// workflow, and /effort ultracode has the model plan one for each larger task.

import (
	"strings"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
)

const ultracode = "ultracode"

var (
	inBackticks = lazyregexp.New("(?s)```.*?```|`[^`\n]*`")
	theKeyword  = lazyregexp.New(`(?i)\bultracode\b`)
)

// hasKeyword reports whether text has the word outside of backticks.
func hasKeyword(text string) bool {
	return strings.Contains(strings.ToLower(text), ultracode) && theKeyword.MatchString(inBackticks.ReplaceAllString(text, " "))
}

func (o *Options) workflowsOff() bool {
	off := o.screen().DisableWorkflows
	return off != nil && *off || turnedOff(o.screen().EnableWorkflows) || o.DisableSlashCommands || o.Bare || envvar.Truthy("ONLYBASH_DISABLE_WORKFLOWS")
}

// ultracodeOn reports whether the model plans workflows without being asked:
// as /effort or --effort said, else the settings.
func (o *Options) ultracodeOn() bool {
	on := o.screen().Ultracode
	if o.Ultracode != nil {
		on = o.Ultracode
	}
	return on != nil && *on && !o.workflowsOff()
}

// keywordOn reports whether the prompt being typed asks for a workflow.
func (m *model) keywordOn() bool {
	if m.keywordOff || m.shellMode || m.viewKey != "" || turnedOff(m.opts.screen().WorkflowKeywordTriggerEnabled) || m.opts.workflowsOff() {
		return false
	}
	text := m.composedInput() // a large paste is only its token here: nobody typed it
	if !hasKeyword(text) || strings.HasPrefix(text, "!") {
		return false
	}
	_, _, command := m.slashLine(text)
	return !command
}

// skipKeyword is backspace just after the word, or alt+w: the word stays, and
// asks for nothing in this prompt.
func (m *model) skipKeyword(key string) bool {
	if key != "alt+w" && key != "backspace" || !m.keywordOn() {
		return false
	}
	if key == "backspace" {
		rs := []rune(m.input.Value())
		before := string(rs[:min(m.input.Position(), len(rs))])
		if !strings.HasSuffix(strings.ToLower(before), ultracode) {
			return false
		}
	}
	m.keywordOff = true
	return true
}

// keepKeyword is called when the prompt is sent as text: it may wait in the
// queue before submitTyped.
func (m *model) keepKeyword(text string) {
	if m.keywordOn() {
		if m.asksWorkflow == nil {
			m.asksWorkflow = map[string]bool{}
		}
		m.asksWorkflow[text] = true
	}
	m.keywordOff = false
}

// keywordMetadata marks the one task of a prompt that asks for a workflow.
func (m *model) keywordMetadata(text string, md map[string]string) {
	if m.asksWorkflow[text] {
		delete(m.asksWorkflow, text)
		md[runtime.WorkflowKeywordKey] = "true"
	}
}

// setUltracode runs /effort ultracode [on|off]; command is what the reply
// stands under.
func (m *model) setUltracode(command, word string) {
	on := word != "off"
	switch {
	case word != "" && word != "on" && word != "off":
		m.sessionReply(command, i18n.T("Usage: /effort ultracode [on|off]"), true)
	case on && m.opts.workflowsOff():
		m.sessionReply(command, i18n.T("Not turned on: workflows are switched off here (disableWorkflows or enableWorkflows in the settings, or ONLYBASH_DISABLE_WORKFLOWS)."), true)
	case on:
		m.opts.Ultracode = &on
		m.sessionReply(command, i18n.F("Ultracode on (this session only): dynamic workflows on every task. Effort stays %s.", m.effortWord()), false)
		m.showEffort()
	default:
		m.opts.Ultracode = &on
		m.sessionReply(command, i18n.F("Ultracode off. Effort stays %s.", m.effortWord()), false)
		m.showEffort()
	}
}

// effortWord is the level that ultracode leaves as it is.
func (m *model) effortWord() string {
	return firstNonEmptyStr(m.runningEffort(m.provider, m.currentModelName()), "auto")
}
