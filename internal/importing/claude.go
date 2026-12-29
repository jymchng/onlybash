package importing

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/rulecheck"
)

// maxState is the largest ~/.claude.json that is read: it holds more than
// settings.
const maxState = 64 << 20

// globalKeys are the settings that Claude Code keeps in ~/.claude.json, by its
// documentation, and that count here.
var globalKeys = []string{"copyFullResponse", "copyOnSelect", "externalEditorContext", "showNotificationPreviews"}

// claudes answers what import.js asks about Claude Code's settings:
//
//	setting  whether a key can have a value: "" yes, ~ without effect, ~ and
//	         the parts of it that have none, a line below the rest, or ! and why not
//	rule     what a permission rule may have meant
//	project  where a value from a project's file can go (config.ProjectSetting)
//	env      a variable's name here, or - for none
//	own      why a local settings file is not the person's
//	claude   what counts of ~/.claude.json
func claudes(what, name, arg string) string {
	switch what {
	case "setting":
		known, unused, err := config.UsedSetting(name, json.RawMessage(arg))
		switch {
		case err != nil:
			return "!" + err.Error()
		case slices.Contains(unused, name):
			return "~"
		case len(unused) > 0:
			return "~" + strings.Join(unused, ", ") + "\n" + string(known)
		}
	case "project":
		return config.ProjectSetting(name, json.RawMessage(arg))
	case "rule":
		return rulecheck.Check(name, arg)
	case "env":
		if v, ok := envvar.ByClaudeCode()[name]; ok {
			return v.Name
		}
		if strings.HasPrefix(name, "CLAUDE_") {
			return "-"
		}
		return name
	case "own":
		return config.NotOwn(filepath.FromSlash(name))
	case "claude":
		return claudeState(filepath.FromSlash(name), filepath.FromSlash(arg))
	}
	return ""
}

// claudeState reads the servers and the few settings in ~/.claude.json, and
// nothing else of it: it has the account, too.
func claudeState(path, project string) string {
	data, err := disk.ReadRegular(path, maxState)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	out := map[string]any{}
	var all map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &all) != nil {
		out["bad"] = "cannot be read as JSON" // never the error: it may quote a key
	} else {
		global := map[string]json.RawMessage{}
		for _, k := range globalKeys {
			if v, ok := all[k]; ok {
				global[k] = v
			}
		}
		out["global"], out["servers"] = global, all["mcpServers"]
		var projects map[string]struct{ McpServers json.RawMessage }
		_ = json.Unmarshal(all["projects"], &projects)
		for dir, p := range projects {
			if project != "" && filepath.Clean(filepath.FromSlash(dir)) == project {
				out["local"] = p.McpServers
			}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// Newcomer reports whether this is a first start, with no prompt typed yet, of
// somebody who has settings of Claude Code.
func Newcomer() bool {
	if _, err := os.Lstat(config.HistoryPath()); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if home, err := os.UserHomeDir(); dir == "" && err == nil {
		dir = filepath.Join(home, ".claude")
	}
	fi, err := os.Stat(filepath.Join(dir, "settings.json"))
	return err == nil && fi.Mode().IsRegular()
}
