package runtime

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/skills"
)

// PipedInputKey ("true") marks a prompt that has text from standard input in
// it. A skill's command that takes arguments is then left to the model,
// unless they are one plain word, as in Claude Code.
const PipedInputKey = "piped_input"

// skillCommandsOff stands in for a command while disableSkillShellExecution
// is on. The words are Claude Code's.
const skillCommandsOff = "[shell command execution disabled by policy]"

// EffortFixedKey ("true") marks a turn whose effort a skill's effort field does
// not replace: it comes from the environment.
const EffortFixedKey = "effort_fixed"

// skillEffort sets the effort a skill names for the rest of the turn. Only the
// run's own goroutine calls it: skill calls do not run side by side.
func (cfg *Config) skillEffort(sk skills.Skill) {
	if sk.Effort != "" && !taskFlag(cfg, EffortFixedKey) {
		cfg.effort = sk.Effort
	}
}

// skillVars are the variables of Claude Code that a skill's text, commands and
// allowed-tools may use, besides its own folder.
func (cfg *Config) skillVars() []string {
	vars := []string{"${CLAUDE_EFFORT}", taskEffort(cfg), "${CLAUDE_PROJECT_DIR}", filepath.ToSlash(cfg.Workspace)}
	if vars[1] == "" {
		vars[1] = "auto" // the provider's default
	}
	if cfg.Session != nil {
		vars = append(vars, "${CLAUDE_SESSION_ID}", cfg.Session.ID)
	}
	return vars
}

// skillText is a skill's instructions for one use, by the person or by the
// model: the arguments filled in, and each of its commands replaced by what
// it printed. All are checked before the first one runs, and the hooks have
// answered about them. Nothing is asked: a command that may not run, or that
// fails, stops the skill; one that a hook refuses is left out. by is who uses it.
func (e *EngineImpl) skillText(ctx context.Context, cfg *Config, ws *Workspace, tools *toolRegistry, sk skills.Skill, args, by string) (string, error) {
	if sk.Remote != nil { // an agent file names it
		return "", errs.Errorf("it is a skill of the MCP server %s: load it with the skill tool", sk.Source)
	}
	parts, err := sk.Parts(args, cfg.skillVars()...)
	if err != nil {
		return "", err
	}
	none := func(format string, a ...any) error {
		return errs.Errorf("no shell command in /"+sk.Name+" was run: "+format, a...)
	}
	judged := map[string]bool{} // what auto mode's judge let run
	off := cfg.NoSkillCommands && sk.Scope != skills.ScopeBundled && sk.Scope != skills.ScopeManaged
	may := map[int]bool{}
	for i, p := range parts {
		if p.Command == "" || off {
			continue
		}
		rule := cfg.Rules.removes("bash")
		shown, hidden := skills.Hidden(p.Command)
		switch {
		case sk.Scope == skills.ScopeProject && !trustedSkill(cfg, &sk):
			if sk.Added != "" {
				return "", none("the skill belongs to a folder that you have not said you trust, so neither its commands nor its allowed-tools count. "+
					"If it is a git repository, look at it and trust it with: %s", config.TrustCommand(sk.Added))
			}
			return "", none("the skill belongs to a folder that you have not said you trust (%s), so neither its commands nor its allowed-tools count. "+
				"In a git repository `onlybash trust` asks you; anywhere else a skill's commands run only from your own folder, ~/.onlybash/skills", sk.Source)
		case rule != "":
			return "", none("the rule %q in %s denies it", rule, cfg.Rules.source(rule))
		case cfg.Executor == nil || !tools.has("bash"):
			return "", none("this session has no bash tool")
		case p.Err != nil:
			return "", none("%v: %s", p.Err, visibleCommand(p.Text))
		case hidden:
			return "", none("the bash tool does not accept one of them: it contains control characters. They are shown as � here; remove them from the skill, or from its arguments: %s", shown)
		}
		if may[i], _, err = e.skillCommand(ctx, cfg, ws, sk, p, judged); err != nil {
			return "", err
		}
	}
	piped, text := taskFlag(cfg, PipedInputKey) && !skills.PlainWord(args), ""
	hooked := map[int]skillHook{}
	ask := func(i int) (err error) {
		if _, done := hooked[i]; !done {
			hooked[i], err = e.skillCommandHook(ctx, cfg, ws, &sk, parts[i].Command, by)
		}
		return err
	}
	for i, p := range parts {
		if may[i] && !(piped && p.HasArgs) {
			if err := ask(i); err != nil {
				return "", err
			}
		}
	}
	for i, p := range parts {
		out := p.Text
		if p.Command != "" && off {
			out = skillCommandsOff
		} else if p.Command != "" {
			// Again, as a command before this one may have changed a file.
			run, readOnly, err := e.skillCommand(ctx, cfg, ws, sk, p, judged)
			run = run && !(piped && p.HasArgs)
			if err == nil && run {
				err = ask(i) // unless it was: the first look may have left it to the model
			}
			switch h := hooked[i]; {
			case err != nil:
			case h.refused != "":
				out = h.refused
			case run:
				out, err = e.runSkillCommand(ctx, cfg, ws, sk.Name, p, readOnly, h.failed)
			default:
				out = "(This command has not been run. Run it with the bash tool before anything else and use its output here:\n" + p.Command + "\n)"
			}
			if err != nil {
				return "", err
			}
		}
		text += out
	}
	return text, nil
}

// skillCommand decides about one command as judge does about the bash tool's,
// where judge would ask it answers without asking: run is false for a command
// that the model has to run itself (auto mode), and err refuses. judged keeps
// the judge's verdicts for the second time it is called.
func (e *EngineImpl) skillCommand(ctx context.Context, cfg *Config, ws *Workspace, sk skills.Skill, p skills.Part, judged map[string]bool) (run, readOnly bool, err error) {
	cmd, mode := p.Command, effectiveMode(cfg)
	refuse := func(format string, a ...any) (bool, bool, error) {
		return false, false, errs.Errorf("shell command permission check failed for pattern %q: %s", patternOf(p), fmt.Sprintf(format, a...))
	}
	allows := func(r *PermissionRules) bool {
		d, _ := r.decide("bash", cmd, cfg.Workspace)
		return d == ruleAllow && (r.allowsLine(cmd) || blockedWrites(cfg, cmd) == nil)
	}
	decision, rule := cfg.Rules.decide("bash", cmd, cfg.Workspace)
	critical := criticalRemoval(cfg, cmd)
	if critical == "" {
		critical = keysInCommand(cmd, cfg.Workspace)
	}
	if r := cfg.outside(permExec, cmd); r != nil {
		return refuse("%v", r.Data["error"])
	}
	switch {
	case decision == ruleDeny:
		return refuse("the rule %q in %s denies it", rule, cfg.Rules.source(rule))
	case critical != "":
		return refuse("%s", critical)
	case decision == ruleAsk && cfg.skillsGrantNothing():
		return false, false, nil // the text loads, and the command's own call asks
	case decision == ruleAsk:
		return refuse("the ask rule %q wants a question about it, and nothing is asked while a skill loads", rule)
	case mode == core.PermBypass:
		return true, false, nil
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
	theirs := &PermissionRules{}
	if !cfg.skillsGrantNothing() && (!cfg.ManagedRulesOnly || sk.Scope == skills.ScopeBundled) {
		theirs.Allow = sk.Rules(cfg.skillVars()...)
	}
	// What the person approved is theirs to change, not a skill's.
	own := cfg.changesApprovals(permExec, cmd)
	ruled := !own && allows(cfg.Rules) || allows(theirs) && skillMayAllow(cfg.Workspace, cmd)
	if ruled && mode == core.PermAuto && cfg.Judge != nil && needsJudge(cfg, permExec, cmd) && !allows(cfg.autoRules()) &&
		(cfg.Judge.Rules.ClassifyAllShell || !allows(&PermissionRules{Allow: slices.DeleteFunc(slices.Clone(theirs.Allow), broadRule)}) || touchesApprovals(cmd, cfg.Workspace)) {
		if _, done := judged[cmd]; !done {
			v, err := e.askJudge(ctx, cfg, "bash", cmd)
			judged[cmd] = err == nil && v.allow
		}
		// Otherwise its own call says why, or asks.
		return judged[cmd] && effectiveMode(cfg) == core.PermAuto, false, nil
	}
	switch {
	case ruled,
		cfg.Modes.allowed(session, exactLine+cmd),
		!own && commandAllowedBySession(cfg.Modes, session, cmd, cfg.Workspace) && blockedWrites(cfg, cmd) == nil,
		readsOnly && (mode != core.PermAuto || !sensitive && !always),
		mode == core.PermAcceptEdits && !touchesApprovals(cmd, cfg.Workspace) && changesOwnFiles(cfg, cmd):
		return true, false, nil
	case mode == core.PermAuto, cfg.skillsGrantNothing():
		return false, false, nil // its own call meets the usual checks
	}
	return refuse("no rule allows it, and nothing is asked while a skill loads (%s mode). Allow it in the settings (permissions.allow) or in the skill's allowed-tools, for example: Bash(%s)",
		modeWord(mode), visibleCommand(cmd))
}

// runSkillCommand runs a command that may run, as the bash tool does.
func (e *EngineImpl) runSkillCommand(ctx context.Context, cfg *Config, ws *Workspace, skill string, p skills.Part, readOnly bool, hookFailed string) (string, error) {
	started := e.now(cfg)
	req := e.commandRequest(cfg, ws, p.Command, defaultTimeout(cfg))
	req.ReadOnly = readOnly
	quiet := *cfg
	if toolCallIDFrom(ctx) == "" {
		quiet.Events = nil // no call that the lines of output could belong to
	}
	res := e.runCommand(ctx, &quiet, ws, req, "", nil, shellLimits{foreground: req.Timeout})
	if err := ctx.Err(); err != nil {
		return "", err
	}
	code, _ := res.Data["exit_code"].(int)
	data := map[string]any{"skill": skill, "command": p.Command, "exit_code": code, "duration_ms": e.now(cfg).Sub(started).Milliseconds()}
	if hookFailed != "" {
		data["hook_failed"] = hookFailed
	}
	e.emit(cfg, "skill.command", data)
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
	return "", errs.Errorf("shell command failed for pattern %q: %s", patternOf(p), visibleCommand(why))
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

// trustedSkill reports whether the person trusts the folder that a project's
// skill is in. One of --add-dir has an answer of its own.
func trustedSkill(cfg *Config, sk *skills.Skill) bool {
	if sk.Added != "" {
		return config.TrustedRepository(sk.Added)
	}
	return cfg.ProjectTrusted
}
