package runtime

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/plugins"
)

// The files that say what the person approved: hooks, MCP servers, folders,
// plugins from an address, and the browsers that are signed in to the browser UI. A change to one asks
// the person, whatever a rule, a hook, a skill, a mode or an earlier answer
// says; only bypass mode does not ask.

var approvalNames = []string{hooks.StoreFile, config.MCPApprovalsFile, config.FolderTrustFile, config.WebDevicesFile, plugins.URLApprovalsFile}

var (
	// inWebFolder matches the folder with the browsers (config.WebFolder), or a wildcard that
	// can mean it, in a text of plainPaths.
	inWebFolder = lazyregexp.New(`\.onlybash/(web($|[/\s;|&()<>,}])|[^/\s;|&]*[*?\[{])`)
	// toWebFolder matches a cd to OnlyBash's folder and then the name alone.
	toWebFolder = lazyregexp.New(`(?s)\b(cd|pushd)\s[^;|&\n]*\.onlybash/?($|[\s;|&)]).*[\s=<>(](\./)?web($|[/\s;|&)])`)
	// wholeFolder matches a program that replaces, fills or removes all of
	// OnlyBash's folder in the home folder.
	wholeFolder = lazyregexp.New(`\b(cp|mv|rm|ln|rsync|tar|unzip|install|ditto)\s[^;|&\n]*~/\.onlybash(/\.?)?($|[\s;|&)])`)
	// runsWeb matches `onlybash web`, also with link and devices.
	runsWeb = lazyregexp.New(`\bonlybash(\.exe)?['"]?(['"\\\s]+-\S+)*['"\\\s]+web\b`)
	// onlyFolder is OnlyBash's folder and no more, webAlone the name in it.
	onlyFolder  = lazyregexp.New(`\.onlybash(/\.?)?\s*$`)
	webAlone    = lazyregexp.New(`(^|[\s=<>(])(\./)?web($|/)`)
	manySlashes = lazyregexp.New(`/(\.?/)+`)
)

// plainPaths is a text in lower case without quotes, with / in paths and ~
// for the home folder, and with ~/.onlybash for OnlyBash's.
func plainPaths(s string) string {
	s = strings.NewReplacer(`"`, "", `'`, "", `\`, "/").Replace(strings.ToLower(s))
	s = manySlashes.ReplaceAllString(s, "/")
	own := []string{"$onlybash_home", "${onlybash_home}", "$onlybash_config_dir", "${onlybash_config_dir}"}
	for _, p := range []string{config.Home(), followLinks(config.Home(), 0)} {
		if filepath.IsAbs(p) {
			own = append(own, strings.ToLower(filepath.ToSlash(p)))
		}
	}
	for _, p := range own {
		s = strings.ReplaceAll(s, p, "~/.onlybash")
	}
	home := []string{"$home", "${home}"}
	if p, err := os.UserHomeDir(); err == nil && len(p) > 1 {
		home = append(home, strings.ToLower(filepath.ToSlash(p)))
	}
	for _, p := range home {
		s = strings.ReplaceAll(s, p+"/", "~/")
	}
	return s
}

// longText is from where on a mention of OnlyBash's folder or program is enough:
// the patterns take long there.
const longText = 64 << 10

// namesApprovals reports whether a text names one of the files, or a folder
// with one in a way that can change it.
func namesApprovals(text string) bool {
	p := plainPaths(text)
	for _, t := range []string{strings.ToLower(text), p, strings.ReplaceAll(p, "/", "")} { // the last as with \ before a letter
		if slices.ContainsFunc(approvalNames, func(name string) bool { return strings.Contains(t, name) }) {
			return true
		}
	}
	if len(p) > longText {
		return strings.Contains(p, "onlybash")
	}
	return runsWeb.MatchString(strings.ToLower(text)) || strings.Contains(p, ".onlybash") && (inWebFolder.MatchString(p) || toWebFolder.MatchString(p) || wholeFolder.MatchString(p))
}

// changesApprovals reports whether an action would change one of the files,
// also through a link, or run a command of onlybash that does.
func (cfg *Config) changesApprovals(class permClass, detail string) bool {
	switch class {
	case permEdit:
		return approvalPath(detail, cfg.Workspace) != apart
	case permExec:
		return !readOnlyCommand(detail, cfg.Workspace) && commandChangesApprovals(detail, cfg.Workspace)
	case permExternal: // what an MCP server's tool is given: a path, a command
		return argumentsNameApprovals(detail, cfg.Workspace)
	}
	return false
}

// maxPairs bounds the pairs of a folder and a name in a call's arguments that
// are looked at.
const maxPairs = 50000

// argumentsNameApprovals looks at every text in a call's arguments, keys too,
// and however long: a document that only mentions the files asks as well. It
// reads them as they are written, as of a key given twice a server may take
// either.
func argumentsNameApprovals(args, root string) bool {
	folder, web := false, false // the one in one argument, the other in another
	var dirs, names []string    // the folders that are there, and all that may be a path
	places := findApprovalPlaces()
	for d := json.NewDecoder(strings.NewReader(args)); ; {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return saysApprovals(args)
		}
		s, ok := t.(string)
		if !ok {
			continue
		}
		if saysApprovals(s) {
			return true
		}
		if len(s) > longText { // OnlyBash's folder is not in it
			web = web || strings.Contains(strings.ToLower(s), config.WebFolder)
		} else {
			p := plainPaths(s)
			folder = folder || onlyFolder.MatchString(p)
			web = web || webAlone.MatchString(p)
		}
		if folder && web {
			return true
		}
		if p := strings.TrimPrefix(strings.TrimSpace(s), "file://"); p != "" && len(p) < 4096 && !strings.Contains(p, "\n") {
			if approvalPath(p, root) != apart {
				return true
			}
			names = append(names, p)
			real := followLinks(absIn(root, expandHome(p)), 0)
			if info, err := os.Stat(real); err == nil && info.IsDir() && !slices.Contains(dirs, real) {
				dirs = append(dirs, real)
			}
		}
	}
	if len(dirs)*len(names) > maxPairs {
		return true
	}
	for _, d := range dirs {
		for _, n := range names {
			if !filepath.IsAbs(n) && places.of(followLinks(filepath.Join(d, n), 0), false) != apart {
				return true
			}
		}
	}
	return false
}
