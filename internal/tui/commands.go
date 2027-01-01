package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
)

// execCommand runs a slash command against the live client. Every command is a
// real operation; results are appended to the transcript like any other turn.
func (m *model) execCommand(name string) tea.Cmd { return m.execCommandArgs(name, "") }

// execCommandArgs runs a slash command with the text typed after its name.
func (m *model) execCommandArgs(name, args string) tea.Cmd {
	if m.refusedHere(name, args) {
		return nil
	}
	if hasCommand(m.skillCmds, name) { // before the builtins and their aliases
		return m.runSkill(name, args)
	}
	if err := m.takesPictures(name, args); err != nil {
		m.history = append(m.history, m.errorLine(err.Error()))
		return nil
	}
	name = fullCommandName(name) // aliases are named in slashCommands only
	return m.waitFor(name, args, m.runCommand(name, args))
}

func (m *model) runCommand(name, args string) tea.Cmd {
	switch name {
	case "/help":
		m.info = &infoSheet{help: true, tabs: []string{i18n.Mark("General"), i18n.Mark("Commands"), i18n.Mark("Custom commands")}}
		return nil
	case "/model":
		open := m.openModelPicker()
		m.picker.filter = strings.TrimSpace(args)
		return open
	case "/compact":
		return m.compactCommand(args)
	case "/goal":
		return m.goalCommand(args)
	case "/goal-max":
		return m.goalFlowCommand(args)
	case "/schedule":
		return m.scheduleCommand(args)
	case "/restart-daemon":
		return m.restartDaemonCommand()
	case "/status":
		m.openInfo("Status")
		return m.fetchControlSocket()
	case "/config":
		if strings.TrimSpace(args) != "" {
			return m.configSet(args)
		}
		m.openInfo("Config")
		return m.fetchControlSocket()
	case "/usage":
		m.openInfo("Usage")
		return tea.Batch(m.fetchControlSocket(), m.loadSpending(0, false))
	case "/stats":
		m.openInfo("Stats")
		return tea.Batch(m.fetchControlSocket(), m.loadSpending(0, false))
	case "/stop":
		return m.stopCommand()
	case "/restart":
		return m.restartCommand()
	case "/notifications":
		m.notificationsCommand()
		return nil
	case "/cd":
		return m.cdCommand(args)
	case "/sandbox":
		return m.sandboxCommand(args)
	case "/debug":
		return m.debugCommand(args)
	case "/list-agents":
		return m.listAgentsCommand()
	case "/autocompact":
		if strings.TrimSpace(args) == "" {
			m.openAutocompactSheet()
			return nil
		}
		m.autocompactCommand(args)
		return nil
	case "/hooks":
		return m.openHooksSheet()
	case "/mcp":
		return m.mcpCommand(args)
	case "/memory":
		m.openMemory()
		return nil
	case "/plugin":
		return m.pluginCommand(args)
	case "/skills":
		m.skillsPanel = &skillsSheet{loading: true}
		m.menuOpen, m.mentionOpen = false, false
		return m.loadSkills(true)
	case "/skill-doctor":
		return m.pluginCommand("stats")
	case "/clear":
		return m.clearCommand(args)
	case "/search":
		return m.openSearch(strings.TrimSpace(args))
	case "/rename":
		return m.renameCommand(args)
	case "/export":
		return m.exportCommand(args)
	case "/background":
		return m.backgroundCommand(args)
	case "/effort":
		m.effortCommand(args)
		return nil
	case "/add-dir":
		return m.addDirCommand(args)
	case "/copy":
		return m.copyCommand(args)
	case "/import":
		return m.importCommand(args)
	case "/context":
		return m.contextCommand(args)
	case "/btw":
		return m.btwCommand(args)
	case "/recap":
		if m.sessionID == "" {
			m.sessionReply("/recap", i18n.T("Nothing to recap yet."), false)
			return nil
		}
		return m.sideQuestion("/recap", client.RecapPrompt)
	case "/rate-limit-options":
		return m.limitCommand()
	case "/plan":
		return m.planCommand(args)
	case "/color":
		m.colorCommand(args)
		return nil
	case "/reload-skills":
		return m.reloadSkillsCommand()
	case "/workflows":
		return m.openRuns("")
	case "/reload-plugins":
		return m.reloadPluginsCommand()
	case "/tasks":
		return m.tasksCommand()
	case "/login":
		return m.openLogin()
	case "/logout":
		m.logoutCommand()
		return nil
	case "/doctor":
		return m.doctorCommand(args)
	case "/changelog":
		m.openChangelog()
		return nil
	case "/terminal-setup":
		m.terminalSetup()
		return nil
	case "/keybindings":
		m.keybindingsCommand()
		return nil
	case "/statusline":
		return m.statusLineCommand(args)
	case "/focus":
		m.focusCommand()
		return nil
	case "/scroll-speed":
		m.scrollSpeedCommand(args)
		return nil
	case "/theme":
		return m.themeCommand(args)
	case "/output-style":
		m.outputStyleCommand(args)
		return nil
	case "/rewind":
		return m.rewindCommand(args)
	case "/resume":
		return m.resumeCommand(args)
	case "/branch":
		return m.branchCommand(args)
	case "/fork":
		return m.forkCommand(args)
	case "/subtask":
		return m.subtaskCommand(args)
	case "/diff":
		return m.diffCommand()
	case "/init":
		if m.running {
			m.sessionReply("/init", i18n.T("Wait for the turn to finish."), true)
			return nil
		}
		m.history = append(m.history, RenderUserTurn(&m.opts, wrapPrompt("/init", flowWidth)))
		m.offerImport()
		m.startTurn()
		return m.submit(initPrompt)
	case "/permissions":
		return m.permissionsCommand(args)
	case "/quit", "/exit":
		return m.leave()
	default:
		m.reportUnknownCommand(strings.TrimSpace(name + " " + args))
		return nil
	}
}

// listCommand fetches data in the background and appends the result.
func (m *model) listCommand(label string, fetch func(context.Context) (string, error)) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		text, err := fetch(ctx)
		if err != nil {
			return commandResultMsg{label: label, err: err}
		}
		return commandResultMsg{label: label, text: text}
	}
}

// commandFailed says what did not happen, before errText's reason.
var commandFailed = map[string]string{
	"compact":    i18n.Mark("Could not compact the conversation. "),
	"rename":     i18n.Mark("The new name is not saved. "),
	"background": i18n.Mark("Could not move the session to the background. "),
}

// commandResultMsg carries the outcome of a slash command fetch.
type commandResultMsg struct {
	label string
	text  string
	err   error
}

// compactCommand summarises the session's transcript on the server, so the
// next turn starts from the summary. args steer the summary.
func (m *model) compactCommand(args string) tea.Cmd {
	switch {
	case m.running:
		m.history = append(m.history, m.styles.dim.Render("  "+i18n.T("wait for the turn to finish before /compact"))+"\n\n")
		return nil
	case m.sessionID == "":
		m.history = append(m.history, m.styles.dim.Render("  "+i18n.T("nothing to compact yet"))+"\n\n")
		return nil
	case m.opts.Client == nil:
		m.history = append(m.history, m.styles.red.Render("  "+i18n.T("no API client configured"))+"\n\n")
		return nil
	}
	m.compacting = true
	c, sessionID := m.opts.Client, m.sessionID
	m.commandStart = time.Now()
	if m.opts.ScreenReader != "" {
		m.history = append(m.history, "✻ "+i18n.T("Compacting conversation")+"…\n")
	}
	// The working line shows how long it takes: it can be a minute.
	m.started, m.verb, m.outChars, m.retry = m.commandStart, i18n.T("Compacting conversation"), 0, nil
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		res, err := c.CompactSession(ctx, sessionID, args)
		if err != nil {
			return commandResultMsg{label: "compact", err: err}
		}
		return compactDoneMsg{res: res}
	}
}

// compactDoneMsg reports a finished /compact.
type compactDoneMsg struct {
	res     *client.CompactResult
	idle    bool // nobody asked for it (idle_compact.go)
	resumed bool // chosen when it was opened again (resume_summary.go)
}

// autocompactCommand toggles automatic compaction in the user settings file,
// which the daemon reads before every run: "on"/"off" set it, and a token
// count ("300k") sets the threshold and turns it on. With no argument the
// slider opens instead (autocompact_sheet.go).
func (m *model) autocompactCommand(args string) {
	arg := strings.ToLower(strings.TrimSpace(args))
	var err error
	switch arg {
	case "on", "true":
		err = config.SetSetting("autoCompact", "true")
	case "off", "false":
		err = config.SetSetting("autoCompact", "false")
	default:
		n, perr := config.ParseTokens(arg)
		if perr != nil || n <= 0 {
			m.history = append(m.history, m.styles.red.Render("  usage: /autocompact [on|off|<tokens>]")+"\n\n")
			return
		}
		if err = config.SaveAutoCompactWindow(m.opts.Model, n); err == nil {
			err = config.SetSetting("autoCompact", "true")
		}
	}
	if err != nil {
		m.history = append(m.history, m.errorLine(i18n.T("Not saved. ")+m.errText(err, "/autocompact "+args)))
		return
	}
	state := i18n.T("auto-compact off")
	if th := config.AutoCompactWindow(m.opts.Model); th > 0 {
		state = i18n.F("auto-compact on at %s tokens", windowLabel(th))
	}
	m.history = append(m.history, m.styles.dim.Render("  "+state)+"\n\n")
}
