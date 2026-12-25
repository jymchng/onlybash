package sandbox

import (
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// A command inherits the environment, as Claude Code's do ("Executes shell
// commands in your environment"). Taken out is what Claude Code's
// CLAUDE_CODE_SUBPROCESS_ENV_SCRUB takes out, always here, and two kinds more:
// what makes a shell read a line otherwise than the permission checks did,
// and what ties git to the folder the daemon was started in.

var (
	// secretName: a part of the name ends so (PGPASSWORD) or is this word
	// (AWS_ACCESS_KEY_ID).
	secretName = lazyregexp.New(`(TOKENS?|SECRETS?|PASSWORDS?|PASSWD|PASSPHRASE|PASS|CREDENTIALS?|APIKEYS?)(_|$)|(^|_)(KEYS?|PWD|AUTH|COOKIE|JWT|HEADERS)(_|$)`)
	// secretValue is an address with a password, or a well-known kind of key.
	secretValue = lazyregexp.New(`://[^/\s:@]*:\S*@|https?://[^/\s@]+@|-----BEGIN |(?i:\b(password|pwd)=\S)|\b(sk-[\w-]{16}|gh[a-z]_\w{16}|github_pat_\w|glpat-\w|xox[a-z]-\w|AKIA[0-9A-Z]{16}|AIza[\w-]{30}|eyJ[\w-]+\.eyJ)`)
	// openName looks like a secret and stays: gh and git need it.
	openName = lazyregexp.New(`^((GITHUB|GH)(_ENTERPRISE)?_TOKEN|SSH_AUTH_SOCK|(HTTPS?|ALL)_PROXY|GIT_CONFIG_.*)$`)
	// addressName stays without the password in it.
	addressName = lazyregexp.New(`^(PIP_(EXTRA_)?INDEX_URL|NPM_CONFIG_REGISTRY)$`)
	userInfo    = lazyregexp.New(`://\S*@`)
	// otherName is no secret, or OnlyBash's own: see above.
	otherName = lazyregexp.New(`^((ONLYBASH_|CLAUDE_CODE_|BASH_FUNC_|OTEL_).*|CLAUDE_CONFIG_DIR|(OLD)?PWD|CDPATH|(BASH_)?ENV|SHELLOPTS|BASHOPTS|GLOBIGNORE|EXECIGNORE|GIT_(DIR|WORK_TREE|INDEX_FILE|PREFIX|COMMON_DIR|NAMESPACE|OBJECT_DIRECTORY|ALTERNATE_OBJECT_DIRECTORIES|QUARANTINE_PATH))$`)
	// coreName stays whatever its value.
	coreName = lazyregexp.New(`^(USERPROFILE|USER|USERNAME|LOGNAME|SHELL|LANG|TERM|TMPDIR|TEMP|TMP)$`)
)

// Environ is this program's environment for a program that is no command of
// the agent, without the secrets; named are more variables that hold one.
func Environ(named []string) []string {
	return append(inherited(os.Environ(), named), "PATH="+os.Getenv("PATH"), "HOME="+os.Getenv("HOME"))
}

// inherited is what of environ a command gets, without PATH and HOME, which
// buildEnv sets. named are variables known to hold a secret.
func inherited(environ, named []string) []string {
	known := map[string]bool{}
	for _, name := range named {
		known[envKey(name)] = true
	}
	var keep []string
	secrets := map[string]bool{}
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		up := strings.ToUpper(name)
		switch {
		case known[envKey(name)]:
			secrets[value] = true
		case name == "" || up == "PATH" || up == "HOME":
		case otherName.MatchString(up):
			if secretName.MatchString(up) && up != "PWD" && up != "OLDPWD" {
				secrets[value] = true
			}
		case openName.MatchString(up):
			keep = append(keep, kv)
		case addressName.MatchString(up):
			keep = append(keep, name+"="+userInfo.ReplaceAllString(value, "://"))
		case secretName.MatchString(up) || secretValue.MatchString(value):
			secrets[value] = true
		default:
			keep = append(keep, kv)
		}
	}
	out := keep[:0]
	for _, kv := range keep {
		// The same secret under another name. A short value may be a word.
		name, value, _ := strings.Cut(kv, "=")
		if len(value) < 8 || !secrets[value] || coreName.MatchString(strings.ToUpper(name)) {
			out = append(out, kv)
		}
	}
	return out
}
