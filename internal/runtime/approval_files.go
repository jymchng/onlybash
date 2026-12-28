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
)

// The files that say what the person approved: hooks, MCP servers, folders,
// and the browsers that are signed in to the browser UI. A change to one asks
// the person, whatever a rule, a hook, a skill, a mode or an earlier answer
// says; only bypass mode does not ask.

var approvalNames = []string{hooks.StoreFile, config.MCPApprovalsFile, config.FolderTrustFile, config.WebDevicesFile}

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

// namesApprovals reports whether a text names one of the files, or a folder
// with one in a way that can change it.
func namesApprovals(text string) bool {
	lower := strings.ToLower(text)
	if slices.ContainsFunc(approvalNames, func(name string) bool { return strings.Contains(lower, name) }) {
		return true
	}
	p := plainPaths(text)
	return runsWeb.MatchString(lower) || strings.Contains(p, ".onlybash") && (inWebFolder.MatchString(p) || toWebFolder.MatchString(p) || wholeFolder.MatchString(p))
}

// changesApprovals reports whether an action would change one of the files,
// also through a link.
func (cfg *Config) changesApprovals(class permClass, detail string) bool {
	there := func(p string) bool {
		return namesApprovals(p) || namesApprovals(followLinks(absIn(cfg.Workspace, p), 0))
	}
	switch class {
	case permEdit:
		return there(detail)
	case permExec:
		return !readOnlyCommand(detail, cfg.Workspace) && (namesApprovals(detail) ||
			slices.ContainsFunc(commandWrites(detail, cfg.Workspace, written), func(w commandWrite) bool { return slices.ContainsFunc(w.paths, there) }))
	case permExternal: // what an MCP server's tool is given: a path, a command
		return argumentsNameApprovals(detail)
	}
	return false
}

// argumentsNameApprovals looks at every text in a call's arguments, keys too,
// and however long: a document that only mentions the files asks as well. It
// reads them as they are written, as of a key given twice a server may take
// either.
func argumentsNameApprovals(args string) bool {
	folder, web := false, false // the one in one argument, the other in another
	for d := json.NewDecoder(strings.NewReader(args)); ; {
		t, err := d.Token()
		if err == io.EOF {
			return false
		}
		if err != nil {
			return namesApprovals(args)
		}
		s, ok := t.(string)
		if !ok {
			continue
		}
		if namesApprovals(s) {
			return true
		}
		folder = folder || onlyFolder.MatchString(plainPaths(s))
		web = web || webAlone.MatchString(plainPaths(s))
		if folder && web {
			return true
		}
	}
}
