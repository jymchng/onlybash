package sandbox

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// Logins are the places below the home folder where programs keep keys and
// sign-ins that Claude Code hides from sandboxed commands, too.
func Logins(home string) []string {
	out := []string{".ssh", ".aws", ".config/gcloud", ".azure", ".okta", ".vault-token",
		".terraform.d/credentials.tfrc.json", ".terraformrc", ".gnupg", ".claude/.credentials.json"}
	for i, p := range out {
		out[i] = filepath.Join(home, filepath.FromSlash(p))
	}
	return out
}

// maxPublicKeys is how many *.pub files of a hidden .ssh stay readable.
const maxPublicKeys = 100

// openAllowed opens what filesystem.allowRead names inside a hidden folder.
// A path that is hidden itself stays so.
func (b *planner) openAllowed() error {
	for _, p := range b.c.AllowRead {
		real, links, exists, err := realPath(p)
		if err != nil || !exists || b.inherited(real) != AccessHidden || b.rules[real] == AccessHidden {
			continue
		}
		if err := b.trustLinks(links); err != nil {
			return errs.Errorf("filesystem.allowRead: %w", err)
		}
		b.open(real)
	}
	return nil
}

// open lets path be read, or written if a rule says so, inside a hidden
// folder.
func (b *planner) open(path string) {
	b.opened[path] = true
	if _, ok := b.rules[path]; !ok {
		b.rules[path] = AccessRead
	}
}

// hideLogins hides the places in c.Logins, except one that c.AllowRead names
// and the folders a command works in. filesystem.denyRead goes before it.
func (b *planner) hideLogins() error {
	allowed := map[string]bool{}
	for _, p := range b.c.AllowRead {
		if real, links, exists, err := realPath(p); err == nil && exists && b.trustLinks(links) == nil {
			allowed[real] = true
		}
	}
	work := b.work
	for _, l := range b.c.Logins {
		real, links, exists, err := realPath(l)
		if err != nil || !exists || allowed[real] || slices.Contains(work, real) || b.rules[real] == AccessHidden || b.inherited(real) == AccessHidden {
			continue // out of a command's reach, open, or hidden already
		}
		if b.trustLinks(links) != nil {
			return errs.Errorf("sandbox: %s is a symbolic link inside a writable folder, so a command could point it elsewhere and read what it leads to; name %s in filesystem.denyRead and set sandbox.credentials.preset to \"none\", or start in another folder", l, real)
		}
		b.set(real, AccessHidden)
		if filepath.Base(l) == ".ssh" {
			b.openPublic(real)
		}
		for _, d := range work {
			if within(real, d) {
				b.open(d)
			}
		}
	}
	return nil
}

// openPublic keeps readable what of a .ssh folder is no secret and is needed
// to use an ssh agent or to check a signature.
func (b *planner) openPublic(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return // then a command cannot read it either
	}
	keys := 0
	for _, e := range entries {
		if !e.Type().IsRegular() || !publicName(e.Name()) {
			continue
		}
		if strings.HasSuffix(e.Name(), ".pub") {
			if keys++; keys > maxPublicKeys {
				continue
			}
		}
		b.open(filepath.Join(dir, e.Name()))
	}
}

func publicName(name string) bool {
	return strings.HasSuffix(name, ".pub") || name == "known_hosts" || name == "allowed_signers"
}

// PublicLogin reports whether the file name, directly in the folder login of
// Logins, stays readable.
func PublicLogin(login, name string) bool {
	return filepath.Base(login) == ".ssh" && publicName(name)
}

// shownIn are the paths of rules that stay visible directly inside the
// hidden folder dir; what lies below one of them comes with it.
func (p *Plan) shownIn(dir string) []string {
	var out []string
	for _, r := range p.Rules {
		if r.Path != dir && within(dir, r.Path) && !slices.ContainsFunc(out, func(d string) bool { return within(d, r.Path) }) {
			out = append(out, r.Path)
		}
	}
	return out
}
