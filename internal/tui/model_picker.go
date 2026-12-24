package tui

// The /model picker: every provider from the server's catalog (settings-
// driven; see internal/config/defaults/providers.json) with its models
// listed underneath. Enter saves the choice as the default for new sessions
// and applies it to the conversation on screen; tab (or ctrl+s) applies it
// to this session only, without changing the default.

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
)

// modelPicker is the /model sheet.
type modelPicker struct {
	catalog *client.ModelCatalog
	err     error
	loading bool
	sel     int
	filter  string
	status  string // what the chosen provider still needs
	failed  string // why the last choice was not applied
	// targetSession is the conversation /model acts on (the viewed session,
	// or the launch session); empty before the first turn. targetAgent is the
	// launch agent that backs a conversation with no session row yet.
	targetSession string
	targetAgent   string
	// currentProvider and currentModel are what that conversation runs on
	// now, read from the server (the cursor starts there and it is marked).
	currentProvider string
	currentModel    string
	// sessionOnly is the scope toggle: tab flips it, and Enter then applies
	// to this session only instead of saving the default.
	sessionOnly bool
}

// Scope values carried by modelSetMsg (the picker's two actions).
const (
	modelScopeDefault = "default" // save for new sessions and use here
	modelScopeSession = "session" // this session only
)

// pickerRow is one line: a provider header (model == "") or a model.
type pickerRow struct {
	provider *client.ProviderModels
	model    string
}

type modelCatalogMsg struct {
	catalog *client.ModelCatalog
	err     error
	// currentProvider and currentModel are the target conversation's model
	// as the server reports it now; empty uses the TUI's launch defaults.
	currentProvider string
	currentModel    string
}

type modelSetMsg struct {
	provider, model string
	// scope is modelScopeDefault or modelScopeSession.
	scope string
	// target is the session that was changed ("" before its first turn).
	target  string
	saveErr error
	err     error
}

// currentModelName is the model of the conversation on screen: a viewed
// agent's, else this terminal's launch model. It names the model in /model's
// menu description.
func (m *model) currentModelName() string {
	if e := m.viewedEntry(); e != nil && e.Model != "" {
		return e.Model
	}
	return m.opts.Model
}

// openModelPicker starts /model. It targets the conversation on screen: a
// session opened from the agents hub, else this terminal's session. Its
// current model is read from the server when the catalog loads, so /model
// never shows the launch defaults for another conversation.
func (m *model) openModelPicker() tea.Cmd {
	p := &modelPicker{loading: true, targetAgent: m.opts.AgentID,
		currentProvider: m.provider, currentModel: m.opts.Model}
	if e := m.viewedEntry(); e != nil && e.SessionID != "" {
		p.targetSession = e.SessionID
		if e.AgentID != "" {
			p.targetAgent = e.AgentID
		}
		if e.Model != "" {
			p.currentModel = e.Model
		}
		if e.Provider != "" {
			p.currentProvider = e.Provider
		}
	} else if m.sessionID != "" {
		p.targetSession = m.sessionID
	}
	m.picker = p
	m.panelFocus = false
	c := m.opts.Client
	if c == nil {
		p.loading = false
		p.err = errs.Errorf("no API client configured")
		return nil
	}
	targetSession, targetAgent := p.targetSession, p.targetAgent
	if targetSession == "" {
		targetSession = m.modelFrom // after /clear: what the next prompt will use
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cat, err := c.ListModels(ctx)
		if cat != nil {
			for i := range cat.Providers {
				cat.Providers[i].Models = config.FlagModels(cat.Providers[i].Models)
			}
		}
		msg := modelCatalogMsg{catalog: cat, err: err}
		msg.currentProvider, msg.currentModel = conversationModel(ctx, c, targetSession, targetAgent)
		return msg
	}
}

// pickerRows flattens the catalog under the current filter. Configured
// providers come first; the active one leads.
func (m *model) pickerRows() []pickerRow {
	if m.picker == nil || m.picker.catalog == nil {
		return nil
	}
	f := strings.ToLower(strings.TrimSpace(m.picker.filter))
	var ready, other []pickerRow
	provs := m.picker.catalog.Providers
	order := make([]int, 0, len(provs))
	for i := range provs {
		if provs[i].Active {
			order = append([]int{i}, order...)
		} else {
			order = append(order, i)
		}
	}
	for _, i := range order {
		p := &provs[i]
		provMatch := f == "" || strings.Contains(strings.ToLower(p.Name+" "+p.Title), f)
		var rows []pickerRow
		// Providers that are not ready stay collapsed to their header unless
		// the filter is looking for them.
		if p.Configured || f != "" {
			for _, id := range p.Models {
				if provMatch || strings.Contains(strings.ToLower(id), f) {
					rows = append(rows, pickerRow{provider: p, model: id})
				}
			}
		}
		if len(rows) == 0 && !provMatch {
			continue
		}
		block := append([]pickerRow{{provider: p}}, rows...)
		if p.Configured {
			ready = append(ready, block...)
		} else {
			other = append(other, block...)
		}
	}
	return append(ready, other...)
}

// selectableRows are the model rows (headers are not selectable).
func (m *model) selectableRows() []pickerRow {
	var out []pickerRow
	for _, r := range m.pickerRows() {
		if r.model != "" {
			out = append(out, r)
		}
	}
	return out
}

// handlePickerKey drives the picker: type to filter, ↑/↓ to move, enter to
// apply, tab to switch the scope (default for new sessions / this session
// only), ctrl+s to apply to this session only, esc to clear the filter or
// close.
func (m *model) handlePickerKey(msg tea.KeyMsg) tea.Cmd {
	p := m.picker
	rows := m.selectableRows()
	switch msg.Type {
	case tea.KeyTab:
		p.sessionOnly = !p.sessionOnly
		return nil
	case tea.KeyCtrlS:
		return m.applyPickerRow(rows, modelScopeSession)
	case tea.KeyEsc:
		if p.filter != "" {
			p.filter, p.sel = "", 0
			return nil
		}
		m.picker = nil
		return nil
	case tea.KeyUp:
		if p.sel > 0 {
			p.sel--
		}
		return nil
	case tea.KeyDown:
		if p.sel < len(rows)-1 {
			p.sel++
		}
		return nil
	case tea.KeyPgUp:
		p.sel = max(0, p.sel-10)
		return nil
	case tea.KeyPgDown:
		p.sel = min(max(0, len(rows)-1), p.sel+10)
		return nil
	case tea.KeyBackspace:
		if r := []rune(p.filter); len(r) > 0 {
			p.filter, p.sel = string(r[:len(r)-1]), 0
		}
		return nil
	case tea.KeySpace:
		p.filter += " "
		p.sel = 0
		return nil
	case tea.KeyRunes:
		p.filter += string(msg.Runes)
		p.sel = 0
		return nil
	case tea.KeyEnter:
		scope := modelScopeDefault
		if p.sessionOnly {
			scope = modelScopeSession
		}
		return m.applyPickerRow(rows, scope)
	}
	return nil
}

// applyPickerRow switches the highlighted model at scope.
func (m *model) applyPickerRow(rows []pickerRow, scope string) tea.Cmd {
	p := m.picker
	if p == nil || p.sel >= len(rows) {
		return nil
	}
	r := rows[p.sel]
	p.status, p.failed = "", ""
	if !r.provider.Configured {
		p.status = providerHint(r.provider)
		return nil
	}
	provider, id, text := r.provider.Name, r.model, ""
	if p.targetSession == "" || p.targetSession == m.sessionID { // another's last answer is not known here
		text = m.modelSwitchCost(provider, id)
	}
	set := func(m *model) tea.Cmd { return m.setModel(provider, id, scope) }
	if text == "" {
		return set(m)
	}
	m.askSwitch(&switchAsk{title: "Change the model to " + id + "?", text: text, yes: set,
		keep: firstNonEmptyStr(p.currentModel, m.opts.Model, "the model"),
		no:   func(*model) tea.Cmd { return nil }}) // back to the list
	return nil
}

// providerHint says what an unconfigured provider needs.
func providerHint(p *client.ProviderModels) string {
	switch {
	case p.Local:
		return fmt.Sprintf("%s is not answering; start it, then reopen /model", p.Title)
	case p.Auth == "chatgpt-oauth":
		return "Sign in first: onlybash auth login " + p.Name
	case len(p.KeyEnv) > 0:
		return fmt.Sprintf("%s needs a key: export %s, or run onlybash auth login %s", p.Title, p.KeyEnv[0], p.Name)
	case p.Error != "":
		return p.Error
	}
	return fmt.Sprintf("Configure %s in ~/.onlybash/settings.json (providers.%s)", p.Title, p.Name)
}

// setModel switches the conversation on screen to provider/modelID.
//
// scope "session" stores the choice on the session only (this conversation;
// nothing else changes). scope "default" also saves it as the default for new
// sessions (user settings) and updates this launch's agent so sessions started
// from this terminal inherit it. A network switch never writes settings: a
// rejected choice leaves the previous default untouched.
func (m *model) setModel(provider, modelID, scope string) tea.Cmd {
	c := m.opts.Client
	targetSession, targetAgent := "", m.opts.AgentID
	if m.picker != nil {
		targetSession = m.picker.targetSession
		if m.picker.targetAgent != "" {
			targetAgent = m.picker.targetAgent
		}
	}
	launchAgent := m.opts.AgentID
	return func() tea.Msg {
		result := modelSetMsg{provider: provider, model: modelID, scope: scope, target: targetSession}
		if c == nil {
			result.err = errs.Errorf("no API client configured")
			return result
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		patchAgent := func(agentID string) error {
			if agentID == "" {
				return nil
			}
			_, err := c.UpdateAgent(ctx, agentID, client.AgentUpdate{Model: &modelID, Provider: &provider})
			return err
		}
		if scope == modelScopeSession {
			// This conversation only: the session row when it exists, else
			// the launch agent (the pending conversation's first turn).
			if targetSession != "" {
				result.err = c.SetSessionModel(ctx, targetSession, modelID, provider)
			} else {
				result.err = patchAgent(targetAgent)
			}
			return result
		}
		// Default for new sessions: this launch's agent first (so a failure
		// leaves nothing half-saved), then the conversation on screen, then
		// the settings file.
		if err := patchAgent(launchAgent); err != nil {
			result.err = err
			return result
		}
		if targetSession != "" {
			if err := c.SetSessionModel(ctx, targetSession, modelID, provider); err != nil {
				result.err = err
				return result
			}
		} else if targetAgent != launchAgent {
			if err := patchAgent(targetAgent); err != nil {
				result.err = err
				return result
			}
		}
		result.saveErr = config.SetModelSelection(provider, modelID)
		return result
	}
}

// renderModelPicker draws the sheet in place of the prompt box.
func (m *model) renderModelPicker(width, height int) string {
	st := m.styles
	if width <= 0 {
		width = 80
	}
	p := m.picker
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", width)) + "\n")
	curProvider, curModel := firstNonEmptyStr(m.provider, "?"), m.opts.Model
	if p != nil {
		if p.currentProvider != "" {
			curProvider = p.currentProvider
		}
		if p.currentModel != "" {
			curModel = p.currentModel
		}
	}
	b.WriteString("  " + st.bold.Render("Select model") + "  " +
		st.dim.Render(fitWidth("current: "+curProvider+" · "+curModel, max(10, width-16))) + "\n")
	filter := p.filter
	if filter == "" {
		filter = st.dim.Render("type to filter providers and models")
	}
	b.WriteString("  " + st.accent.Render("⌕ ") + filter + "\n")

	switch {
	case p.loading:
		b.WriteString("  " + st.dim.Render("Loading models from every provider…") + "\n")
	case p.err != nil:
		b.WriteString(errorRows(st, "Could not load the models. "+m.errText(p.err, ""), width))
	default:
		rows := m.pickerRows()
		sel := m.selectableRows()
		var selRow pickerRow
		if p.sel < len(sel) {
			selRow = sel[p.sel]
		}
		// Window the list around the selection.
		maxRows := min(18, max(6, height-14))
		selIdx := 0
		for i, r := range rows {
			if r.model != "" && r.provider == selRow.provider && r.model == selRow.model {
				selIdx = i
			}
		}
		start := 0
		if selIdx >= maxRows {
			start = selIdx - maxRows + 1
		}
		end := min(len(rows), start+maxRows)
		if start > 0 {
			b.WriteString("  " + st.dim.Render(fmt.Sprintf("↑ %d more", start)) + "\n")
		}
		for _, r := range rows[start:end] {
			if r.model == "" {
				b.WriteString(m.pickerHeader(r.provider, width) + "\n")
				continue
			}
			mark := ""
			if r.provider.Name == curProvider && r.model == curModel {
				mark = st.green.Render(" ✔")
			}
			label := fitWidth(r.model, width-8)
			if r.provider == selRow.provider && r.model == selRow.model {
				b.WriteString("  " + st.accent.Render("❯ "+label) + mark + "\n")
			} else if !r.provider.Configured {
				b.WriteString("    " + st.dim.Render(label) + "\n")
			} else {
				b.WriteString("    " + label + mark + "\n")
			}
		}
		if end < len(rows) {
			b.WriteString("  " + st.dim.Render(fmt.Sprintf("↓ %d more", len(rows)-end)) + "\n")
		}
		if len(rows) == 0 {
			b.WriteString("  " + st.dim.Render("No provider or model matches") + "\n")
		}
	}
	if p.status != "" {
		b.WriteString("  " + st.yellow.Render(p.status) + "\n")
	}
	if p.failed != "" {
		b.WriteString(errorRows(st, p.failed, width))
	}
	if p.loading || p.err != nil { // nothing to choose from
		hint := "esc to close"
		if p.err != nil {
			hint = retryHint
		}
		b.WriteString("\n  " + st.dim.Render(hint) + "\n")
		return b.String()
	}
	scope := "default for new sessions"
	if p.sessionOnly {
		scope = "this session only"
	}
	b.WriteString("  " + st.accent.Render("Scope: "+scope) + st.dim.Render(" · tab to change") + "\n")
	b.WriteString("  " + st.dim.Render("↑/↓ to select · enter to apply · ctrl+s this session only · type to filter · esc to close") + "\n")
	return b.String()
}

func (m *model) pickerHeader(p *client.ProviderModels, width int) string {
	st := m.styles
	state := ""
	switch {
	case p.Configured && p.Source == "live":
		state = st.green.Render("● ready") + st.dim.Render(fmt.Sprintf(" · %d models", len(p.Models)))
	case p.Configured:
		state = st.green.Render("● ready")
	default:
		state = st.dim.Render("○ " + shortHint(p))
	}
	title := st.bold.Render(p.Title)
	if p.Active {
		title += st.dim.Render(" (default)")
	}
	line := "  " + title + "  " + st.dim.Render(p.Name) + "  " + state
	if lipgloss.Width(line) > width {
		line = fitWidth(line, width)
	}
	return line
}

func shortHint(p *client.ProviderModels) string {
	switch {
	case p.Local:
		return "not running"
	case p.Auth == "chatgpt-oauth":
		return "onlybash auth login " + p.Name
	case len(p.KeyEnv) > 0:
		return "needs $" + p.KeyEnv[0]
	}
	return "not configured"
}

func firstNonEmptyStr(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
