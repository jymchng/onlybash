package runtime

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

var (
	// copyEnd ends the name of a copy that an editor or a person made.
	copyEnd = lazyregexp.New(`(~|\.(bak|backup|old|orig|save|swp|[0-9]+))$`)
	// secretName is what /ship's list, made for a warning, lacks. It is about
	// names in lower case.
	secretName = lazyregexp.New(`^(\.env([-_. ].*)?|.*\.env|\.?envrc|\.git-credentials|\.dockercfg|\.netrc.*|_netrc|\.htpasswd|\.vault-token|\.terraformrc|\.yarnrc\.yml|\.?kubeconfig|auth\.json|service[-_]?account.*\.json|.*\.(tfstate|tfvars|tfvars\.json|jks|keystore|ppk|asc|gpg|ovpn|token)|id_(rsa|dsa|ecdsa|ed25519).*|(.*[-_. ])?(secret|password|passwd|credential)s?([-_. ].*)?)$`)
	// codeName is of a program: "password_reset.go" is no password. But
	// "secrets.py" is where some programs have them.
	codeName = lazyregexp.New(`\.(go|js|jsx|mjs|cjs|ts|tsx|vue|svelte|py|rb|rs|java|kt|swift|c|h|cc|cpp|hpp|cs|php|sh|sql|html|css|scss|md|rst)$`)
	// secretFolders hold keys and sign-ins, most of sandbox.Logins among them.
	secretFolders = []string{".ssh", ".gnupg", ".aws", ".azure", ".okta", ".kube", "gcloud", "secret", "secrets"}
)

// MayHoldSecrets reports a file that by its name, or its folder's, may hold
// secrets. It is for showing files to somebody else, so it says yes rather
// than no: also of a sample, and of a copy put aside.
func MayHoldSecrets(path string) bool {
	parts := strings.FieldsFunc(strings.ToLower(path), func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) == 0 {
		return false
	}
	name, folders := parts[len(parts)-1], parts[:len(parts)-1]
	if slices.ContainsFunc(folders, func(f string) bool { return slices.Contains(secretFolders, f) }) {
		return true
	}
	if name == "config.json" && len(folders) > 0 && folders[len(folders)-1] == ".docker" {
		return true
	}
	for {
		if secretFile.MatchString("/"+strings.ReplaceAll(name, "\x00", "")+"\x00") || secretName.MatchString(strings.ReplaceAll(name, "\n", " ")) && !(codeName.MatchString(name) && strings.ContainsAny(strings.TrimLeft(name[:strings.LastIndexByte(name, '.')], "."), "-_. ")) {
			return true
		}
		cut := copyEnd.ReplaceAllString(name, "")
		if cut == name {
			return false
		}
		name = cut
	}
}
