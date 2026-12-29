package config

import (
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/plugins"
)

// ChannelPlugin is an entry of allowedChannelPlugins.
type ChannelPlugin struct {
	Marketplace string `json:"marketplace"`
	Plugin      string `json:"plugin"`
}

// Channels reads the values of --channels: plugin:NAME@MARKETPLACE or
// server:NAME, several with spaces between them.
func Channels(values []string) (out []string, err error) {
	for _, name := range strings.Fields(strings.Join(values, " ")) {
		kind, rest, _ := strings.Cut(name, ":")
		switch {
		case kind == "server" && rest != "":
		case kind == "plugin":
			if _, _, err := plugins.SplitID(rest); err != nil {
				return nil, errs.Errorf("--channels %s: want plugin:NAME@MARKETPLACE", plugins.Clean(name))
			}
		default:
			return nil, errs.Errorf("--channels %s: want plugin:NAME@MARKETPLACE or server:NAME", plugins.Clean(name))
		}
		out = append(out, name)
	}
	return out, nil
}

// ChannelNames reports whether the entry of --channels means the server.
func ChannelNames(entry string, s *mcp.Status) bool {
	if id, ok := strings.CutPrefix(entry, "plugin:"); ok {
		return s.Scope == mcp.ScopePlugin && s.Source == id
	}
	name, ok := strings.CutPrefix(entry, "server:")
	return ok && s.Scope != mcp.ScopePlugin && s.Name == name
}

// ChannelRefused says why the administrator does not allow an entry of
// --channels, "" when he does. A managed file that cannot be read allows none.
func ChannelRefused(entry string) string {
	s, err := readKnown(ManagedSettingsPath())
	switch {
	case err != nil:
		return "the managed settings cannot be read"
	case s.ChannelsEnabled != nil && !*s.ChannelsEnabled:
		return "your administrator turned channels off (channelsEnabled)"
	case s.AllowedChannelPlugins == nil:
		return ""
	}
	for _, p := range *s.AllowedChannelPlugins {
		if entry == "plugin:"+plugins.ID(p.Plugin, p.Marketplace) {
			return ""
		}
	}
	return "it is not in your administrator's allowedChannelPlugins"
}
