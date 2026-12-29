package runtime

// Leaving the command sandbox (PRD-061). While a run's commands are confined
// the model may ask to run one of them outside. Only a person decides that:
// when asked, for one exact command, or beforehand with a BashUnsandboxed
// rule. Nothing written for prompts counts: not a Bash allow rule, a "don't
// ask again" answer, bypass mode, a hook's allow or a prompt tool.

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// SandboxInfo is what confines a run's commands. Nil: nothing does, and then
// no part of a run differs from one without this feature.
type SandboxInfo struct {
	Mode    string
	Network bool
	// Hosts: the network is not on as a whole, but hosts can be allowed.
	Hosts bool
	// HostsClosed is the setting that closes all but the listed hosts, with
	// its file: then nobody is asked about another. Empty for none.
	HostsClosed string
	// Writable are folders commands may write besides the workspace and /tmp.
	Writable []string
	// ReadOnlyRepo is the repository the workspace is a subfolder of, when
	// commands cannot commit to it; empty otherwise.
	ReadOnlyRepo string
	// LoginsHidden: ~/.ssh and its like cannot be read.
	LoginsHidden bool
	// AllowUnsandboxed offers the model the unsandboxed argument.
	AllowUnsandboxed bool
	// AutoAllow lets commands that stay inside run without a prompt.
	AutoAllow bool
	// Excluded are sandbox.excludedCommands (excluded_commands.go).
	Excluded []string
	// Closed are the paths of sandbox.filesystem.ask that the person has not
	// allowed.
	Closed []config.ClosedPath
}

// unsandboxedAction names the action in rules' matching, approvals and
// questions; ruleUnsandboxed is its name in the settings' rules.
const (
	unsandboxedAction = "bash_unsandboxed"
	ruleUnsandboxed   = "BashUnsandboxed"

	maxJustification = 300
	approveOnce      = "Yes, this once"
)

// unsandboxedArgs are bash's arguments while a sandbox is active.
type unsandboxedArgs struct {
	bashArgs
	Unsandboxed   bool   `json:"unsandboxed,omitempty"`
	Justification string `json:"justification,omitempty"`
}

// addUnsandboxedSchema adds the two arguments to bash's properties.
func addUnsandboxedSchema(props map[string]any, s *SandboxInfo) {
	if s == nil || !s.AllowUnsandboxed {
		return
	}
	can := "write only in /tmp"
	if s.Mode != "read-only" {
		can = "write only in " + strings.Join(append([]string{"the workspace", "/tmp"}, s.Writable...), ", ") + " (not Git's hooks and config, nor .onlybash)"
	}
	network := "have no network access"
	if s.Network {
		network = "may use the network"
	}
	if s.Hosts {
		network = "connect only to hosts the user allows, by HTTP and HTTPS"
		if s.HostsClosed != "" {
			network = "connect only to the hosts that the settings list, by HTTP and HTTPS"
		}
	}
	if s.LoginsHidden {
		network += ", and do not see logins such as ~/.ssh and ~/.aws"
	}
	props["unsandboxed"] = map[string]any{
		"type":        "boolean",
		"description": fmt.Sprintf("Run this one command outside the sandbox. Commands in the sandbox can %s and %s. Outside it a command has all the user's rights, so it needs the user's approval, each time.", can, network),
	}
	props["justification"] = stringSchema(fmt.Sprintf("Required with unsandboxed: one sentence for the user saying why the command needs to run outside the sandbox (at most %d characters).", maxJustification))
}

// cleanJustification makes the model's words one line without control or
// invisible formatting characters, so that they cannot imitate the prompt.
func cleanJustification(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// visibleCommand shows characters that could hide part of a command from the
// person (escape sequences, carriage returns, direction marks) as escapes.
func visibleCommand(s string) string {
	var b calls.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t' || unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x80:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

// singleCommand reports whether cmd is one simple command to any shell. It
// is stricter than the shell: what this small reader could get wrong counts
// as more than one, and then the person is asked.
func singleCommand(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	var quote byte
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		switch {
		case c == '\n':
			return false
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case strings.IndexByte(";&|<>()$`\\", c) >= 0:
			return false
		case c == quote:
			quote = 0
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		}
	}
	return cmd != "" && quote == 0
}

// permitUnsandboxed decides whether command may run outside the sandbox. Nil
// approves this one call; nothing is remembered.
func (e *EngineImpl) permitUnsandboxed(ctx context.Context, cfg *Config, command, justification string) *toolResult {
	record := func(outcome, by string) {
		e.emit(cfg, "sandbox.escalation", map[string]any{
			"tool_call_id": toolCallIDFrom(ctx), "command": command, "justification": justification,
			"outcome": outcome, "decided_by": by,
		})
	}
	refuse := func(by string, r toolResult) *toolResult {
		record("refused", by)
		r.refused = true
		return &r
	}
	const instead = " The command was not run. It can run in the sandbox (without unsandboxed); if it needs more than the sandbox allows, tell the user what you need."
	no := func(by, format string, args ...any) *toolResult {
		return refuse(by, errorResult("%s", "Running this command outside the sandbox was refused: "+fmt.Sprintf(format, args...)+instead))
	}

	if r := cfg.apart(permExec, command); r != nil {
		return refuse("worktree", *r)
	}
	bash, bashRule := cfg.Rules.decide("bash", command, cfg.Workspace)
	own, ownRule := cfg.Rules.decide(unsandboxedAction, command, cfg.Workspace)
	mode := effectiveMode(cfg)
	critical := criticalRemoval(cfg, command) // no rule approves one (PRD-075)
	if critical == "" {
		critical = keysInCommand(command, cfg.Workspace)
	}
	ruled := bash == ruleAsk || own == ruleAsk || hookedRule(ctx, ruleNone) == ruleAsk
	switch {
	case bash == ruleDeny:
		return no("rule", "the rule %q in %s denies it.", bashRule, cfg.Rules.source(bashRule))
	case own == ruleDeny:
		return no("rule", "the rule %q in %s denies it.", ownRule, cfg.Rules.source(ownRule))
	case !cfg.Sandbox.AllowUnsandboxed:
		return no("policy", "the settings (sandbox.allowUnsandboxed) do not allow it.")
	case mode == core.PermPlan:
		return no("policy", "plan mode is on.")
	case own == ruleAllow && !ruled && critical == "" && !cfg.careful:
		record("approved", "rule")
		return nil
	case mode == core.PermBypass || mode == core.PermDontAsk:
		return no("policy", "it needs the user's approval, and %s mode never asks.", modeWord(mode))
	case critical != "" && taskFlag(cfg, UnattendedKey):
		return no("policy", "%s, and nobody is asked in the background.", critical)
	}
	// A PermissionRequest hook may refuse, never approve.
	if r, done := e.permissionHook(ctx, cfg, true, ""); done && r != nil {
		return refuse("hook", *r)
	}
	text := visibleCommand(command) + "\n\nThe agent says: " + justification
	if critical != "" {
		text = visibleCommand(command) + "\n\n" + visibleCommand(critical) + ".\n\nThe agent says: " + justification
	}
	r, by := e.askOnce(ctx, cfg, onceQuestion{action: unsandboxedAction, header: "Run outside the sandbox", text: text,
		refuse: func(because string) *toolResult {
			r := errorResult("%s", "Running this command outside the sandbox was refused: it needs the user's approval, and "+because+"."+instead)
			return &r
		}})
	if r != nil {
		return refuse(by, *r)
	}
	record("approved", by)
	return nil
}

// permitCommand is permit for a command that stays where commands run. With
// sandbox.autoAllow the sandbox stands in for some of the prompts. readOnly
// says that the command must run in a read-only sandbox without network,
// which is what makes any command fit for plan mode.
func (e *EngineImpl) permitCommand(ctx context.Context, cfg *Config, command string, network bool, ws *Workspace) (readOnly bool, refused *toolResult) {
	if r := cfg.apart(permExec, command); r != nil {
		return false, r
	}
	sensitive := commandSensitive(cfg, command, network, ws.Workspace)
	if cfg.Sandbox != nil && cfg.Sandbox.AutoAllow && !cfg.careful && criticalRemoval(cfg, command) == "" && keysInCommand(command, cfg.Workspace) == "" {
		mode := effectiveMode(cfg)
		readOnly = mode == core.PermPlan
		decision, _ := cfg.Rules.decide("bash", command, cfg.Workspace)
		decision = hookedRule(ctx, decision)
		if decision == ruleNone || decision == ruleAllow {
			dangerous := commandDangerous(command, ws.Workspace)
			switch mode {
			case core.PermPlan:
				return true, nil
			case core.PermManual, core.PermAcceptEdits:
				if !dangerous {
					return false, nil
				}
			case core.PermAuto:
				sensitive = dangerous // the kernel enforces the rest
			}
		}
	}
	return readOnly, e.permit(ctx, cfg, permExec, "bash", command, sensitive)
}

// noteSandbox tells the model where a command ran: outside the sandbox, or,
// when it failed inside, that the sandbox may be the cause. likely_denied is
// a guess for the model to weigh; nothing acts on it.
func noteSandbox(cfg *Config, r *toolResult, unsandboxed, readOnly bool) {
	if cfg.Sandbox != nil && len(r.hosts) > 0 {
		if r.Data == nil {
			r.Data = map[string]any{}
		}
		note := refusedHostsNote
		if by := cfg.Sandbox.HostsClosed; by != "" {
			note = "The sandbox lets commands connect to listed hosts only, and nobody is asked about another (" + by + "). " +
				"Do not look for another way there. Go on without it, or end your turn and say what you need it for."
		}
		r.Data["hosts_refused"] = map[string]any{"hosts": r.hosts, "note": note}
	}
	if cfg.Sandbox == nil || r.Data == nil || r.Data["error"] != nil {
		return
	}
	if unsandboxed {
		r.Data["unsandboxed"] = true
		return
	}
	code, _ := r.Data["exit_code"].(int)
	if code == 0 {
		return
	}
	mode, network := cfg.Sandbox.Mode, cfg.Sandbox.Network
	if readOnly {
		mode, network = "read-only", false
	}
	var out calls.Builder
	for _, k := range []string{"stdout", "stderr", "output"} {
		s, _ := r.Data[k].(string)
		out.WriteString(strings.ToLower(s) + "\n")
	}
	denied := likelyDenied(code, out.String(), network)
	note := map[string]any{"mode": mode, "network": network, "likely_denied": denied}
	if repo := cfg.Sandbox.ReadOnlyRepo; denied && repo != "" && !readOnly {
		note["git"] = fmt.Sprintf("The workspace is a subfolder of the repository %s, whose Git folder is read-only here, so git add and git commit fail. They work when OnlyBash is started in %s.", repo, repo)
	}
	r.Data["sandbox"] = note
}

// refusedHostsNote goes with the hosts a command was not let connect to.
const refusedHostsNote = "The sandbox does not let commands connect to these hosts, because the user has not allowed them. " +
	"Do not look for another way there. Go on without it or end your turn and say what you need it for: " +
	"a user who is there is then asked. Otherwise they can add the host to sandbox.network.allowedDomains in " +
	"their own OnlyBash settings.json."

// exitSIGSYS is the shell's exit code for a command killed by SIGSYS.
const exitSIGSYS = 128 + 31

func likelyDenied(code int, output string, network bool) bool {
	signs := []string{"read-only file system", "operation not permitted", "permission denied"}
	if !network {
		signs = append(signs, "could not resolve host", "name resolution", "name or service not known",
			"no such host", "nodename nor servname", "network is unreachable")
	}
	for _, s := range signs {
		if strings.Contains(output, s) {
			return true
		}
	}
	return code == exitSIGSYS
}
