package mcp

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

var varRE = lazyregexp.New(`\$\{([A-Za-z_][A-Za-z0-9_]*)(:-([^}]*))?\}`)

// heldBackRE are the logins that no remote server gets by naming them: those
// of this program and its model providers, of a cloud provider, of a proxy
// and of npm. API_KEY or GITHUB_TOKEN is the user's to give.
var heldBackRE = lazyregexp.New(`(?i)^((ANTHROPIC|CLAUDE_CODE|ONLYBASH)_(\w+_)?(KEY|TOKEN|SECRET|PASSWORD|HEADERS)|((AZURE_)?OPENAI|OPENCODE|COMMANDCODE|CMD|GEMINI|GOOGLE|XAI|MISTRAL|DEEPSEEK|GROQ|OPENROUTER|TOGETHER|FIREWORKS|CEREBRAS|MOONSHOT|VLLM)_API_KEY|AWS_(BEARER_TOKEN_BEDROCK|ACCESS_KEY_ID|SECRET_ACCESS_KEY|SESSION_TOKEN)|(HTTPS?|ALL)_PROXY|NPM_TOKEN|AZURE_OPENAI_AD_TOKEN)$`)

// HeldBack reports whether the variable reads as empty in the address and the
// headers of a remote server, set or not, as in Claude Code. A provider's
// address does only if it holds a login.
func HeldBack(name, value string) bool {
	return heldBackRE.MatchString(name) || strings.HasSuffix(strings.ToUpper(name), "_BASE_URL") && strings.Contains(value, "@")
}

// Expanded returns c with ${VAR} and ${VAR:-default} expanded from lookup
// in the command, args, cwd, env values, URL and headers, as Claude Code expands
// .mcp.json. A variable that is not set and has no default stays as written
// and is named in unset; one set to nothing is set.
func (c ServerConfig) Expanded(lookup func(string) (string, bool)) (out ServerConfig, unset []string) {
	remote := false
	exp := func(s string) string {
		return varRE.ReplaceAllStringFunc(s, func(m string) string {
			sub := varRE.FindStringSubmatch(m)
			v, ok := lookup(sub[1])
			switch {
			case remote && HeldBack(sub[1], v):
				return ""
			case ok:
				return v
			case sub[2] != "":
				return sub[3]
			}
			if !slices.Contains(unset, sub[1]) {
				unset = append(unset, sub[1])
			}
			return m
		})
	}
	all := func(m map[string]string) map[string]string {
		if m == nil {
			return nil
		}
		out := make(map[string]string, len(m))
		for k, v := range m {
			out[k] = exp(v)
		}
		return out
	}
	out = c
	out.Command, out.Cwd = exp(c.Command), exp(c.Cwd)
	out.Args = make([]string, len(c.Args))
	for i, a := range c.Args {
		out.Args[i] = exp(a)
	}
	out.Env = all(c.Env)
	remote = c.Transport() != TypeStdio
	out.URL, out.Headers = exp(c.URL), all(c.Headers)
	slices.Sort(unset) // the order of a map changes
	return out, unset
}

// UnsetNote names the variables of Status.Unset, or is "".
func UnsetNote(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "not set: " + strings.Join(names, ", ") + ". The text ${" + names[0] + "} is used as written; set the variable, or give a default: ${" + names[0] + ":-value}"
}

// HeldBack names the variables of c that read as empty (HeldBack) although
// they are set or have a default: the server misses what c gives it.
func (c ServerConfig) HeldBack(lookup func(string) (string, bool)) (names []string) {
	if c.Transport() == TypeStdio {
		return nil
	}
	text := c.URL
	for _, v := range c.Headers {
		text += "\n" + v
	}
	for _, m := range varRE.FindAllStringSubmatch(text, -1) {
		if v, _ := lookup(m[1]); HeldBack(m[1], v) && v+m[3] != "" && !slices.Contains(names, m[1]) {
			names = append(names, m[1])
		}
	}
	slices.Sort(names)
	return names
}

// HeldBackNote names the variables of Status.HeldBack, or is "".
func HeldBackNote(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "held back: " + strings.Join(names, ", ") + ". The server gets nothing for it, as it is the name of a login; to send it, copy it to a variable with a name of your own"
}

const maxResultSize = 500_000

// MaxResultSize is how many characters of a result the tool wants in the
// conversation instead of in a file, 0 when it does not say.
func (t *Tool) MaxResultSize() int {
	var meta map[string]json.RawMessage
	var n float64
	if json.Unmarshal(t.Meta, &meta) != nil || json.Unmarshal(meta["anthropic/maxResultSizeChars"], &n) != nil {
		return 0
	}
	return int(max(0, min(n, maxResultSize)))
}
