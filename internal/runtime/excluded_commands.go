package runtime

// sandbox.excludedCommands: commands that the person's own settings take out
// of the sandbox (card #518). They go the way of any other command, with its
// rules and modes; only the sandbox is not there. The list is no boundary, but
// it covers a call only when it covers every command in it, and what this
// small reader could get wrong stays in the sandbox.

import (
	"context"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// excluded reports whether command runs outside the sandbox by the settings.
func (cfg *Config) excluded(command string) bool {
	if cfg.Sandbox == nil || len(cfg.Sandbox.Excluded) == 0 {
		return false
	}
	// Whoever refuses such commands, or wants to be asked, has the last word.
	if d, _ := cfg.Rules.decide(unsandboxedAction, command, cfg.Workspace); d == ruleDeny || d == ruleAsk {
		return false
	}
	return excludedBy(cfg.Sandbox.Excluded, command)
}

// permitExcluded is permitCommand without the prompts that the sandbox saves.
func (e *EngineImpl) permitExcluded(ctx context.Context, cfg *Config, command string, ws *Workspace) *toolResult {
	if r := cfg.apart(permExec, command); r != nil {
		return r
	}
	return e.permit(ctx, cfg, permExec, "bash", command, commandSensitive(cfg, command, networkAllowed(cfg), ws.Workspace))
}

func excludedBy(patterns []string, command string) bool {
	parts, ok := plainCommands(command)
	return ok && len(parts) > 0 && !slices.ContainsFunc(parts, func(part string) bool {
		unsafe, words, clear := splitAssignments(part)
		if !clear || len(unsafe) > 0 || len(words) == 0 || !plainProgram.MatchString(words[0]) || staysInside[words[0]] || gitWritesElsewhere(words) {
			return true
		}
		text := strings.Join(words, " ")
		return !slices.ContainsFunc(patterns, func(p string) bool {
			p = strings.TrimSpace(p)
			bare, open := strings.CutSuffix(p, " *") // "docker *" is also docker alone
			return p != "" && (commandMatches(p, text) || open && text == bare)
		})
	})
}

var plainProgram = lazyregexp.New(`^[A-Za-z0-9_./+@%:,-]+$`)

// staysInside are first words that keep a call in the sandbox whatever the
// patterns say: they run or change something else.
var staysInside = wordSet("sudo doas eval xargs unshare cd pushd popd exec source . " +
	"if then else elif fi for while until do done case esac select function in time coproc")

// gitWritesElsewhere: these put whole trees of files, or a repository, where
// their path says.
func gitWritesElsewhere(words []string) bool {
	if words[0] != "git" {
		return false
	}
	bare := make([]string, len(words))
	for i, w := range words {
		bare[i] = strings.NewReplacer(`"`, "", "'", "", `\`, "").Replace(w)
	}
	if !slices.ContainsFunc(bare, func(w string) bool { return w == "clone" || w == "init" || w == "worktree" || w == "bundle" }) {
		return false
	}
	return slices.ContainsFunc(bare[1:], func(w string) bool {
		if strings.HasPrefix(w, "-") {
			if _, value, ok := strings.Cut(w, "="); ok {
				w = value
			} else if !strings.HasPrefix(w, "--") && len(w) > 2 {
				w = w[2:] // -bNAME, -o/path
			}
		}
		return strings.HasPrefix(w, "/") || strings.HasPrefix(w, "~") || strings.ContainsAny(w, "${") ||
			slices.Contains(strings.Split(w, "/"), "..")
	})
}

// plainCommands are the commands of a line joined by && || ; | or a new line,
// without redirections such as 2>&1. ok is false for a line with anything
// else that a shell gives a meaning.
func plainCommands(line string) (parts []string, ok bool) {
	var b strings.Builder
	end := func() {
		if s := strings.TrimSpace(b.String()); s != "" {
			parts = append(parts, s)
		}
		b.Reset()
	}
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		next := byte(0)
		if i+1 < len(line) {
			next = line[i+1]
		}
		word := b.Len() > 0 && !strings.ContainsRune(" \t", rune(b.String()[b.Len()-1])) // in the middle of one
		switch {
		case c < ' ' && c != '\t' && c != '\n' || c == 0x7f:
			return nil, false
		case quote == '\'':
			if c == quote {
				quote = 0
			}
		case c == '$' && strings.IndexByte("({['\"", next) >= 0 && next != 0 && !(quote == '"' && (next == '"' || next == '\'')), c == '`':
			return nil, false
		case c == '\\':
			switch {
			case next == '\n' && quote == 0:
				c = ' '
			case quote == '"' && (next == '"' || next == '\\' || next == '$' || next == '`'):
				b.WriteByte(c)
				c = next
			default:
				return nil, false
			}
			i++
		case quote == '"':
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ';' && next == ';':
			return nil, false
		case c == '\n' || c == ';':
			end()
			continue
		case c == '&' && next == '&':
			i++
			end()
			continue
		case c == '|' && next != '&':
			if next == '|' {
				i++
			}
			end()
			continue
		case !word && c >= '0' && c <= '9' && next == '>', c == '>':
			n := len(strings.TrimRight(sameOutput.FindString(line[i:]), " \t\n;|&"))
			if n == 0 {
				return nil, false
			}
			i += n - 1
			c = ' '
		case c == '#' && !word, strings.IndexByte("&|<()", c) >= 0:
			return nil, false
		}
		b.WriteByte(c)
	}
	end()
	return parts, quote == 0
}

// sameOutput is a redirection that only joins two outputs.
var sameOutput = lazyregexp.New(`^[0-9]?>&[0-9]($|[ \t\n;|&])`)
