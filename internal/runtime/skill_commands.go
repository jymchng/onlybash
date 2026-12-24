package runtime

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/skills"
)

// PipedInputKey ("true") marks a prompt that has text from standard input in
// it. A skill's command that takes arguments is then left to the model,
// unless they are one plain word, as in Claude Code.
const PipedInputKey = "piped_input"

// skillCommandsOff stands in for a command while disableSkillShellExecution
// is on. The words are Claude Code's.
const skillCommandsOff = "[shell command execution disabled by policy]"

// skillText is a skill's instructions for one use, by the person or by the
// model: the arguments filled in, and each of its commands replaced by what
// it printed. All are checked before the first one runs. Nothing is asked:
// a command that may not run, or that fails, stops the skill.
func (e *EngineImpl) skillText(ctx context.Context, cfg *Config, ws *Workspace, tools *toolRegistry, sk skills.Skill, args string) (string, error) {
	parts, err := sk.Parts(args)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	isCommand := func(p skills.Part) bool { return p.Command != "" }
	off := cfg.NoSkillCommands && sk.Scope != skills.ScopeBundled
	if off || !slices.ContainsFunc(parts, isCommand) {
		for _, p := range parts {
			if isCommand(p) {
				p.Text = skillCommandsOff
			}
			b.WriteString(p.Text)
		}
		return b.String(), nil
	}
	none := func(format string, a ...any) error {
		return fmt.Errorf("no shell command in /%s was run: %s", sk.Name, fmt.Sprintf(format, a...))
	}
	switch {
	case sk.Scope == skills.ScopeProject && !cfg.ProjectTrusted:
		return "", none("the skill belongs to a folder that you have not said you trust (%s), so neither its commands nor its allowed-tools count. "+
			"In a git repository `onlybash trust` asks you; anywhere else a skill's commands run only from your own folder, ~/.onlybash/skills", sk.Source)
	case cfg.Rules.removes("bash") != "":
		rule := cfg.Rules.removes("bash")
		return "", none("the rule %q in %s denies it", rule, cfg.Rules.source(rule))
	case cfg.Executor == nil || !tools.has("bash"):
		return "", none("this session has no bash tool")
	}
	for _, p := range parts {
		if !isCommand(p) {
			continue
		}
		if p.Err != nil {
			return "", none("%v: %s", p.Err, visibleCommand(p.Text))
		}
		if shown, bad := skills.Hidden(p.Command); bad {
			return "", none("the bash tool does not accept one of them: it contains control characters. They are shown as � here; remove them from the skill, or from its arguments: %s", shown)
		}
		if _, _, err := e.skillCommand(cfg, ws, sk, p); err != nil {
			return "", err
		}
	}
	piped := taskFlag(cfg, PipedInputKey) && !skills.PlainWord(args)
	for _, p := range parts {
		if !isCommand(p) {
			b.WriteString(p.Text)
			continue
		}
		// Again, as a command before this one may have changed a file.
		run, readOnly, err := e.skillCommand(cfg, ws, sk, p)
		if err != nil {
			return "", err
		}
		if !run || piped && p.HasArgs {
			b.WriteString("(This command has not been run. Run it with the bash tool before anything else and use its output here:\n" + p.Command + "\n)")
			continue
		}
		out, err := e.runSkillCommand(ctx, cfg, ws, sk.Name, p, readOnly)
		if err != nil {
			return "", err
		}
		b.WriteString(out)
	}
	return b.String(), nil
}

// skillCommand decides about one command as judge does about the bash tool's,
// where judge would ask it answers without asking: run is false for a command
// that the model has to run itself (auto mode), and err refuses.
func (e *EngineImpl) skillCommand(cfg *Config, ws *Workspace, sk skills.Skill, p skills.Part) (run, readOnly bool, err error) {
	cmd, mode := p.Command, effectiveMode(cfg)
	refuse := func(format string, a ...any) (bool, bool, error) {
		return false, false, fmt.Errorf("shell command permission check failed for pattern %q: %s", patternOf(p), fmt.Sprintf(format, a...))
	}
	allows := func(r *PermissionRules) bool {
		d, _ := r.decide("bash", cmd, cfg.Workspace)
		return d == ruleAllow && (r.allowsLine(cmd) || blockedWrites(cfg, cmd) == nil)
	}
	decision, rule := cfg.Rules.decide("bash", cmd, cfg.Workspace)
	critical := criticalRemoval(cfg, cmd)
	switch {
	case decision == ruleDeny:
		return refuse("the rule %q in %s denies it", rule, cfg.Rules.source(rule))
	case critical != "":
		return refuse("%s", critical)
	case mode == core.PermBypass:
		return true, false, nil
	case decision == ruleAsk:
		return refuse("the ask rule %q wants a question about it, and nothing is asked while a skill loads", rule)
	}
	sensitive := commandSensitive(cfg, cmd, networkAllowed(cfg), ws.Workspace)
	if cfg.Sandbox != nil && cfg.Sandbox.AutoAllow { // as permitCommand
		dangerous := commandDangerous(cmd, ws.Workspace)
		switch mode {
		case core.PermPlan:
			return true, true, nil
		case core.PermManual, core.PermAcceptEdits:
			if !dangerous {
				return true, false, nil
			}
		}
		sensitive = dangerous
	}
	readsOnly := readOnlyCommand(cmd, cfg.Workspace)
	if mode == core.PermPlan {
		if readsOnly {
			return true, false, nil
		}
		return refuse("plan mode is on, and it may change something")
	}
	session := ""
	if cfg.Session != nil {
		session = cfg.Session.ID
	}
	always := mode == core.PermAuto && e.approvalPolicy(cfg) == core.ApprovalAlways
	switch {
	case allows(cfg.Rules),
		// What the person approved is theirs to change, not a skill's.
		allows(&PermissionRules{Allow: sk.AllowedTools}) && !touchesApprovals(cmd),
		cfg.Modes.allowed(session, exactLine+cmd),
		commandAllowedBySession(cfg.Modes, session, cmd, cfg.Workspace) && blockedWrites(cfg, cmd) == nil,
		readsOnly && (mode != core.PermAuto || !sensitive && !always),
		mode == core.PermAcceptEdits && !touchesApprovals(cmd) && changesOwnFiles(cfg, cmd):
		return true, false, nil
	case mode == core.PermAuto:
		return false, false, nil // its own call meets the usual checks
	}
	return refuse("no rule allows it, and nothing is asked while a skill loads (%s mode). Allow it in the settings (permissions.allow) or in the skill's allowed-tools, for example: Bash(%s)",
		modeWord(mode), visibleCommand(cmd))
}

// runSkillCommand runs a command that may run, as the bash tool does.
func (e *EngineImpl) runSkillCommand(ctx context.Context, cfg *Config, ws *Workspace, skill string, p skills.Part, readOnly bool) (string, error) {
	started := e.now(cfg)
	req := e.commandRequest(cfg, ws, p.Command, defaultTimeout(cfg))
	req.ReadOnly = readOnly
	quiet := *cfg
	if toolCallIDFrom(ctx) == "" {
		quiet.Events = nil // no call that the lines of output could belong to
	}
	res := e.runCommand(ctx, &quiet, ws, req, "", nil)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	code, _ := res.Data["exit_code"].(int)
	e.emit(cfg, "skill.command", map[string]any{"skill": skill, "command": p.Command, "exit_code": code, "duration_ms": e.now(cfg).Sub(started).Milliseconds()})
	text := func(key string) string { s, _ := res.Data[key].(string); return strings.TrimRight(s, "\n") }
	out := text("stdout")
	if more := text("stderr"); more != "" {
		out = strings.TrimPrefix(out+"\n"+more, "\n")
	}
	timedOut, _ := res.Data["timed_out"].(bool)
	why := ""
	switch {
	case text("error") != "":
		why = text("error")
	case timedOut:
		why = fmt.Sprintf("it was stopped after %s", req.Timeout.Round(time.Second))
	case code != 0 && !(code == 1 && oneIsAnAnswer(p.Command)):
		why = fmt.Sprintf("exit code %d", code)
	case text("message") != "":
		return text("message"), nil // the person moved it to the background
	default:
		return out, nil
	}
	if out != "" {
		short, _ := truncateOutput(out, 4000, "output")
		why += "\n" + short
	}
	return "", fmt.Errorf("shell command failed for pattern %q: %s", patternOf(p), visibleCommand(why))
}

// patternOf names a command in a message: as the skill has it, and what it
// became where the arguments changed it.
func patternOf(p skills.Part) string {
	if strings.Contains(p.Text, p.Command) {
		return p.Text
	}
	return p.Text + " (" + p.Command + ")"
}

// oneIsAnAnswer reports whether exit code 1 of a command is a result, such as
// "nothing found", as Claude Code lists them.
func oneIsAnAnswer(cmd string) bool {
	parts := splitCommand(cmd)
	if len(parts) == 0 {
		return false
	}
	switch commandPrefix(parts[len(parts)-1].text) {
	case "grep", "rg", "egrep", "fgrep", "find", "diff", "test", "[", "git diff", "git grep":
		return true
	}
	return false
}
