package runtime

import (
	"strings"

	hostshell "github.com/jymchng/onlybash/internal/shell"
)

// blanks are what a shell skips between words; a no-break space is not.
const blanks = " \t\n"

// commandPart is one command of a shell line.
type commandPart struct {
	text string
	// subst is set when the part runs further commands inside itself:
	// $(…), `…`, <(…) or >(…).
	subst bool
}

// splitCommand splits a shell line into its commands for the checks that
// allow something, so separators inside quotes are text. Whatever could
// make this small reader disagree with the shell about where a quote ends
// ($'…', comments, here-documents, an unclosed quote) falls back to
// commandSegments, which splits at every separator, quoted or not.
func splitCommand(cmd string) []commandPart {
	parts, ok := splitQuoted(cmd)
	if ok {
		return parts
	}
	parts = nil
	for _, s := range commandSegments(cmd) {
		parts = append(parts, commandPart{text: s, subst: hasSubstitution(s)})
	}
	return parts
}

func hasSubstitution(s string) bool {
	return strings.Contains(s, "$(") || strings.Contains(s, "`") || strings.Contains(s, "<(") || strings.Contains(s, ">(")
}

func splitQuoted(cmd string) (parts []commandPart, ok bool) {
	if strings.ContainsAny(cmd, "'\"\\^%") && hostshell.IsCmd(hostshell.Path()) {
		return nil, false // a ' or a \ quotes nothing for cmd.exe
	}
	var quote byte // 0, ' or "
	start, subst := 0, false
	end := func(i int) {
		if s := strings.Trim(cmd[start:i], blanks); s != "" {
			parts = append(parts, commandPart{text: s, subst: subst})
		}
		start, subst = i+1, false
	}
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		var next byte
		if i+1 < len(cmd) {
			next = cmd[i+1]
		}
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case c == '\\':
			i++
		case c == '`' || c == '$' && next == '(':
			subst = true
		case quote == '"':
			if c == '"' {
				quote = 0
			}
		case c == '$' && next == '\'', c == '<' && next == '<':
			return nil, false
		case c == '#' && (i == 0 || strings.IndexByte(" \t\n;|&()", cmd[i-1]) >= 0):
			return nil, false
		case (c == '<' || c == '>') && next == '(':
			subst = true
		case c == '\'' || c == '"':
			quote = c
		case isSeparator(cmd, i):
			end(i)
		}
	}
	if quote != 0 {
		return nil, false
	}
	end(len(cmd))
	return parts, true
}

// isSeparator reports whether cmd[i] ends a command: ; | & or a newline,
// but not the & of a redirection (2>&1, <&3). Bash reads &>file as one
// redirection, but dash, the /bin/sh of Debian and Ubuntu, reads & and then
// >file, so what follows is another command there.
func isSeparator(cmd string, i int) bool {
	switch cmd[i] {
	case ';', '|', '\n':
		return true
	case '&':
		if i > 0 && (cmd[i-1] == '>' || cmd[i-1] == '<') {
			return i > 1 && cmd[i-2] == '\\' // \>& is a literal > and then &
		}
		return true
	}
	return false
}

// allowRuleCovers reports whether an allow rule's Bash specifier covers a
// command line: the line as written when the rule has no *, otherwise every
// command in it (read-only ones need no rule, unless the line changes what
// their names run). A * never covers a separator
// or a command substitution, so "git push *" is not "git push x; rm -rf ~".
func allowRuleCovers(spec, cmd, root string) bool {
	if !strings.Contains(spec, "*") && strings.TrimSpace(cmd) == spec {
		return true
	}
	parts := splitCommand(cmd)
	if len(parts) == 0 {
		return false
	}
	covered := func(spec string, p commandPart) bool {
		if p.subst || definesFunction(p.text) {
			return false
		}
		matches := func(cmd string) bool {
			prefix, bare := strings.CutSuffix(spec, " *") // "npm run *" is also npm run alone
			return (commandMatches(spec, cmd) || bare && cmd == prefix) && (!strings.Contains(spec, "*") || !needsOwnRule(cmd))
		}
		if matches(p.text) {
			return true
		}
		inner := withoutWrappers(p.text)
		return inner != "" && matches(inner)
	}
	// A rule may spell out a compound command: "cd web && npm run *".
	if specParts := splitCommand(spec); len(specParts) > 1 && len(specParts) == len(parts) {
		all := true
		for i, p := range parts {
			all = all && covered(specParts[i].text, p)
		}
		if all {
			return true
		}
	}
	changed := changesLookup(parts)
	for _, p := range parts {
		if !covered(spec, p) && (changed || !readOnlyCommand(p.text, root)) {
			return false
		}
	}
	return true
}
