package tui

// The /model picker: every provider from the server's catalog (settings-
// driven; see internal/config/defaults/providers.json) with its models
// listed underneath. Enter saves the choice as the default for new sessions
// and applies it to the conversation on screen; tab (or ctrl+s) applies it
// to this session only, without changing the default.

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
	llm "github.com/jymchng/onlybash/internal/model"
)

// modelPicker is the /model sheet.
type modelPicker struct {
	_       [0]func()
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
	// effort is the level that ←/→ chose, "" while they were not used.
	effort string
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
	_ [0]func()
	// picker is the sheet that asked; the answer to a closed one is dropped.
	// again counts how often it asked for what a look at this computer finds.
	picker  *modelPicker
	again   int
	catalog *client.ModelCatalog
	err     error
	// currentProvider and currentModel are the target conversation's model
	// as the server reports it now; empty uses the TUI's launch defaults.
	currentProvider string
	currentModel    string
}

type modelSetMsg struct {
	_               [0]func()
	provider, model string
	// scope is modelScopeDefault or modelScopeSession.
	scope string
	// target is the session that was changed ("" before its first turn).
	target string
	// said is what PreModelSwitch hooks have to say.
	said    []string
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
	m.opts.SavedEffort = m.opts.SavedEffort.WithLimits()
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
	detect := "now"
	if m.opts.NoLocalModels {
		detect = "off"
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cat, err := offeredModels(ctx, c, detect)
		msg := modelCatalogMsg{picker: p, catalog: cat, err: err}
		msg.currentProvider, msg.currentModel = c.ConversationModel(ctx, targetSession, targetAgent)
		return msg
	}
}

// offeredModels is the server's catalog without the models that this process's
// --settings leave out. Every list the picker shows comes from here.
func offeredModels(ctx context.Context, c *client.Client, detect string) (*client.ModelCatalog, error) {
	cat, err := c.FindModels(ctx, detect)
	if cat != nil {
		for i := range cat.Providers {
			cat.Providers[i].Models = config.FlagModels(cat.Providers[i].Models)
		}
	}
	return cat, err
}

// showCatalog takes a catalog in. While the server still looks for model
// servers on its computer, it is asked again in a moment.
func (m *model) showCatalog(msg modelCatalogMsg) tea.Cmd {
	p := m.picker
	if p == nil || msg.picker != nil && msg.picker != p {
		return nil
	}
	if msg.again == 0 {
		p.loading, p.catalog, p.err = false, msg.catalog, msg.err
		if msg.currentModel != "" {
			p.currentModel, p.currentProvider = msg.currentModel, msg.currentProvider
		}
		provider, id := p.currentProvider, p.currentModel
		if id == "" {
			provider, id = m.provider, m.opts.Model
		}
		m.selectModel(provider, id)
	} else if msg.err == nil {
		// Found servers go to the top: the cursor stays on its model.
		var on pickerRow
		if rows := m.selectableRows(); p.sel < len(rows) {
			on = rows[p.sel]
		}
		p.catalog = msg.catalog
		if on.provider != nil {
			m.selectModel(on.provider.Name, on.model)
		}
		p.sel = max(0, min(p.sel, len(m.selectableRows())-1))
	}
	c := m.opts.Client
	if c == nil || p.catalog == nil || !p.catalog.Detecting || msg.again >= 20 {
		return nil
	}
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cat, err := offeredModels(ctx, c, "")
		return modelCatalogMsg{picker: p, again: msg.again + 1, catalog: cat, err: err}
	})
}

// selectModel puts the cursor on a model, if the list has it.
func (m *model) selectModel(provider, id string) {
	for i, r := range m.selectableRows() {
		if r.provider.Name == provider && r.model == id {
			m.picker.sel = i
		}
	}
}

// newestOf is the model of ids that an alias such as opus stands for, or "".
func newestOf(ids []string, alias string) (found string) {
	of, newest := llm.AliasFamily(alias, false), 0
	for _, id := range ids {
		if family, version := llm.ClaudeVersion(id); of != "" && family == of && version > newest {
			found, newest = id, version
		}
	}
	return found
}

// pickerRows flattens the catalog under the current filter, by pickerRank.
func (m *model) pickerRows() []pickerRow {
	if m.picker == nil || m.picker.catalog == nil {
		return nil
	}
	f := strings.ToLower(strings.TrimSpace(m.picker.filter))
	var out []pickerRow
	provs := m.picker.catalog.Providers
	for rank := range pickerRanks {
		for i := range provs {
			p := &provs[i]
			if pickerRank(p) != rank {
				continue
			}
			provMatch := f == "" || strings.Contains(strings.ToLower(p.Name+" "+p.Title), f)
			header := len(out)
			out = append(out, pickerRow{provider: p})
			// Providers that are not ready stay collapsed to their header unless
			// the filter is looking for them.
			if p.Configured || f != "" {
				for _, id := range p.Models {
					if provMatch || strings.Contains(strings.ToLower(id), f) {
						out = append(out, pickerRow{provider: p, model: id})
					}
				}
				if newestOf(p.Models, f) != "" && !slices.Contains(p.Models, f) {
					out = append(out, pickerRow{provider: p, model: f}) // follows the newest
				}
			}
			if len(out) == header+1 && !provMatch {
				out = out[:header]
			}
		}
	}
	return out
}

const pickerRanks = 6

// pickerRank is a provider's place in the list: the servers found on this
// computer, the active provider, the other ready ones; then what is not ready,
// servers of this computer before the ones that need a key.
func pickerRank(p *client.ProviderModels) int {
	switch {
	case p.Local && p.Configured && isTrue(p.Detected):
		return 0
	case p.Configured && p.Active:
		return 1
	case p.Configured:
		return 2
	case p.Active:
		return 3
	case p.Local:
		return 4
	}
	return 5
}

func isTrue(b *bool) bool { return b != nil && *b }

// selectableRows are the model rows (headers are not selectable). Not inlined,
// for the size, like localState and pickerLine.
//
//go:noinline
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
	case tea.KeyLeft, tea.KeyRight:
		m.slidePickerEffort(rows, msg.Type == tea.KeyRight)
		return nil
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
		p.filter += typedLine(msg.Runes)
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
		p.status = m.providerHint(r.provider)
		return nil
	}
	provider, id, text := r.provider.Name, r.model, ""
	if p.targetSession == "" || p.targetSession == m.sessionID { // another's last answer is not known here
		text = m.modelSwitchCost(provider, firstNonEmptyStr(newestOf(r.provider.Models, id), id))
	}
	if ask := m.pickerEffortAsk(provider, id, scope); ask != nil && text == "" {
		m.askSwitch(ask)
		return nil
	}
	return m.setModel(provider, id, scope, text, false)
}

// providerHint says what an unconfigured provider needs.
func (m *model) providerHint(p *client.ProviderModels) string {
	switch {
	case p.Local:
		return i18n.F("%s is %s. Then reopen /model", p.Title, m.localState(p))
	case p.Auth == "chatgpt-oauth":
		return i18n.F("Sign in first: onlybash auth login %s", p.Name)
	case cloudNeeds(p, false) != "":
		return cloudNeeds(p, false)
	case len(p.KeyEnv) > 0:
		return i18n.F("%s needs a key: export %s, or run onlybash auth login %s", p.Title, p.KeyEnv[0], p.Name)
	case p.Error != "":
		return p.Error
	}
	return i18n.F("Configure %s in ~/.onlybash/settings.json (providers.%s)", p.Title, p.Name)
}

// setModel switches the conversation on screen to provider/modelID.
//
// scope "session" stores the choice on the session only (this conversation;
// nothing else changes). scope "default" also saves it as the default for new
// sessions (user settings) and updates this launch's agent so sessions started
// from this terminal inherit it. A network switch never writes settings: a
// rejected choice leaves the previous default untouched. The server has the
// person asked question, if there is one, unless a PreModelSwitch hook allows
// the switch.
func (m *model) setModel(provider, modelID, scope, question string, confirmed bool) tea.Cmd {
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
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second) // hooks may take 30
		defer cancel()
		patchSession := func() (err error) {
			result.said, err = c.SwitchModel(ctx, targetSession, map[string]any{"model": modelID, "provider": provider, "source": "picker", "confirmed": confirmed, "question": question})
			return err
		}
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
				result.err = patchSession()
			} else {
				result.err = patchAgent(targetAgent)
			}
			return result
		}
		// Default for new sessions: the conversation on screen first (a hook
		// may refuse, and then nothing changes), then this launch's agent,
		// then the settings file.
		if targetSession != "" {
			if err := patchSession(); err != nil {
				result.err = err
				return result
			}
		}
		if err := patchAgent(launchAgent); err != nil {
			result.err = err
			return result
		}
		if targetSession == "" && targetAgent != launchAgent {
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
	b.WriteString("  " + st.bold.Render(i18n.T("Select model")) + "  " +
		st.dim.Render(fitWidth(i18n.F("current: %s", curProvider+" · "+curModel), max(10, width-16))) + "\n")
	filter := p.filter
	if filter == "" {
		filter = st.dim.Render(i18n.T("type to filter providers and models"))
	}
	pickerLine(&b, st.accent.Render("⌕ ")+filter)

	switch {
	case p.loading:
		pickerLine(&b, st.dim.Render(i18n.T("Loading models from every provider…")))
	case p.err != nil:
		b.WriteString(errorRows(st, i18n.T("Could not load the models. ")+m.errText(p.err, ""), width))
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
			pickerLine(&b, st.hit(hitMove, 0, false)+st.dim.Render(i18n.F("↑ %d more", start)))
		}
		at := -1 // of the rows that can be chosen
		for _, r := range rows[:start] {
			if r.model != "" {
				at++
			}
		}
		for _, r := range rows[start:end] {
			if r.model == "" {
				pickerLine(&b, m.pickerHeader(r.provider, width))
				continue
			}
			mark := ""
			if r.provider.Name == curProvider && r.model == curModel {
				mark = st.green.Render(" ✔")
			}
			if slices.Contains(r.provider.NoTools, r.model) {
				mark += st.dim.Render(i18n.T(" · takes no tools"))
			}
			label := fitWidth(r.model, width-8-textWidth(mark))
			at++
			b.WriteString(st.hit(hitEnter, at, at == p.sel))
			if r.provider == selRow.provider && r.model == selRow.model {
				pickerLine(&b, st.accent.Render("❯ "+label)+mark)
			} else if !r.provider.Configured {
				pickerLine(&b, "  "+st.dim.Render(label)+mark)
			} else {
				pickerLine(&b, "  "+label+mark)
			}
		}
		if end < len(rows) {
			pickerLine(&b, st.hit(hitMove, len(sel)-1, false)+st.dim.Render(i18n.F("↓ %d more", len(rows)-end)))
		}
		if len(rows) == 0 {
			pickerLine(&b, st.dim.Render(i18n.T("No provider or model matches")))
		}
	}
	if p.status != "" {
		pickerLine(&b, st.yellow.Render(p.status))
	}
	if p.failed != "" {
		b.WriteString(errorRows(st, p.failed, width))
	}
	if p.loading || p.err != nil { // nothing to choose from
		hint := i18n.T("esc to close")
		if p.err != nil {
			hint = i18n.Look(retryHint)
		}
		b.WriteString("\n")
		pickerLine(&b, st.dim.Render(hint))
		return b.String()
	}
	scope := i18n.T("Scope: default for new sessions")
	if p.sessionOnly {
		scope = i18n.T("Scope: this session only")
	}
	m.pickerEffortLine(&b)
	pickerLine(&b, st.accent.Render(scope)+st.dim.Render(i18n.T(" · tab to change")))
	pickerLine(&b, st.dim.Render(i18n.T("↑/↓ to select · enter to apply · ctrl+s this session only · type to filter · esc to close")))
	return b.String()
}

// pickerLine is not inlined: a copy for each line made the binary larger.
//
//go:noinline
func pickerLine(b *textBuilder, text string) { b.WriteString("  " + text + "\n") }

func (m *model) pickerHeader(p *client.ProviderModels, width int) string {
	st := m.styles
	state := ""
	switch {
	case p.Configured && isTrue(p.Detected):
		n := i18n.N(len(p.Models), " · %d model", " · %d models")
		if len(p.Models) == 0 {
			n = i18n.T(" · no models")
		}
		state = st.green.Render("● "+i18n.T("running")) + st.dim.Render(n)
	case p.Configured && p.Source == "live":
		state = st.green.Render("● "+i18n.T("ready")) + st.dim.Render(i18n.N(len(p.Models), " · %d model", " · %d models"))
	case p.Configured:
		state = st.green.Render("● " + i18n.T("ready"))
	default:
		state = st.dim.Render("○ " + m.shortHint(p))
	}
	title := st.bold.Render(p.Title)
	if p.Active {
		title += st.dim.Render(i18n.T(" (default)"))
	}
	line := title + "  " + st.dim.Render(p.Name) + "  " + state
	return ansi.Truncate(line, width-2, "…") // also inside the hint: its start says most
}

// localState says why a server on this computer cannot be chosen.
//
//go:noinline
func (m *model) localState(p *client.ProviderModels) string {
	switch {
	case isTrue(p.Detected):
		return i18n.F("running, but it asks for a key: onlybash --provider %s", p.Name)
	case isTrue(p.Reachable):
		return i18n.T("not running: another program has its address")
	case p.Reachable == nil && p.Error == "" && m.picker.catalog.Detecting:
		return i18n.T("looking…")
	case p.Reachable == nil && p.Error == "":
		return i18n.T("not looked for (localModelDetection)")
	case p.Start != "":
		return i18n.F("not running · start: %s", p.Start)
	}
	return i18n.T("not running")
}

func (m *model) shortHint(p *client.ProviderModels) string {
	switch {
	case p.Local:
		return m.localState(p)
	case p.Auth == "chatgpt-oauth":
		return "onlybash auth login " + p.Name
	case cloudNeeds(p, true) != "":
		return i18n.F("needs %s", cloudNeeds(p, true))
	case len(p.KeyEnv) > 0:
		return i18n.F("needs %s", "$"+p.KeyEnv[0])
	}
	return i18n.T("not configured")
}

//go:noinline
func firstNonEmptyStr(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
