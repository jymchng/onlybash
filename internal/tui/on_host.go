package tui

// A conversation on one of the settings' hosts (onlybash attach box:demo).

import (
	"errors"
	"net/http"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

// host is the host the conversation runs on, "" for one on this computer or
// on a server given with --server.
func (m *model) host() string {
	if m.opts.Client == nil {
		return ""
	}
	return m.opts.Client.RemoteHost()
}

// refuseShell answers "! command" in a conversation on a host. A shell of this
// computer would run it in another folder than the one the screen shows, and
// the model would take the output for the host's.
func (m *model) refuseShell(command, host string) tea.Cmd {
	m.sessionReply("!"+command, "Not run: this conversation works on "+host+", and ! runs commands on this computer. "+
		"Ask for the command in a prompt: the agent runs it on "+host+". For one on this computer use another terminal.", true)
	return func() tea.Msg { return advanceQueue{} }
}

// hostErrText is errText for a conversation on host; "" leaves the error to
// the texts for any server.
func hostErrText(err error, host, retry string) string {
	check := " Check it: onlybash remote test " + host
	var api *client.APIError
	switch {
	case !errors.As(err, &api):
		return ""
	case api.Code == "remote_host": // the daemon here could not reach it
		return host + " does not answer (" + api.Message + "). What runs there goes on. " + retry + check
	case api.Status == http.StatusUnauthorized:
		return host + " refused the token. Give it the right one: onlybash remote login " + host
	}
	return ""
}
