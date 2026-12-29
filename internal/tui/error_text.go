package tui

// What a panel or a command says when it fails (docs/tui.md, "Panels:
// empty, loading, failed"): what went wrong in words, then what to do.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// errText is a failed API call or file for the person: no request line,
// status or Go error chain (onlybash --debug logs those). again is the
// command that tries once more; "" where a panel's own hint says how.
// Other errors made on this side are sentences already and stay as they are.
func (m *model) errText(err error, again string) string {
	server, restart := i18n.T("The OnlyBash daemon"), i18n.T("/restart-daemon starts it again.")
	switch {
	case m.opts.RemoteServer:
		server, restart = i18n.T("The OnlyBash server"), i18n.T("Check that it runs.")
		if m.opts.Client != nil {
			server = i18n.F("The OnlyBash server at %s", m.opts.Client.BaseURL())
		}
	case m.overlay != nil: // the hub's prompt starts sessions, not commands
		restart = i18n.T("In a shell, onlybash restart starts it again.")
	}
	retry := i18n.T("Try again.")
	if again != "" {
		retry = i18n.F("Try again: %s", again)
	}
	if host := m.host(); host != "" {
		server, restart = i18n.F("OnlyBash on %s", host), i18n.F("Check it: onlybash remote test %s", host)
		if text := hostErrText(err, host, retry); text != "" {
			return text
		}
	}
	var api *client.APIError
	var ue *url.Error
	switch {
	case errors.As(err, &api):
		switch {
		case api.Status == http.StatusUnauthorized:
			if m.opts.RemoteServer {
				return i18n.F("%s refused the token. Start onlybash again with the right --token.", server)
			}
			return i18n.F("%s refused this terminal's key. Start onlybash again.", server)
		case api.Status == http.StatusNotFound && api.Code == http.StatusText(http.StatusNotFound):
			// No such route: the API's own 404s have a code.
			if m.opts.RemoteServer {
				return i18n.F("%s is too old for this. Update it, then try again.", server)
			}
			return i18n.F("%s is too old for this. %s", server, restart)
		case api.Status >= 500:
			return i18n.F("%s failed: %s. %s", server, firstNonEmptyStr(api.Message, api.Code), retry)
		case api.Status == http.StatusNotFound && m.overlay == nil && strings.HasPrefix(api.Message, "session "):
			id, _, _ := strings.Cut(strings.TrimPrefix(api.Message, "session "), ":")
			return i18n.F("There is no conversation %s any more. /resume lists the others.", id)
		}
		return firstNonEmptyStr(api.Message, api.Code)
	case errors.As(err, &ue) && !ue.Timeout():
		return i18n.F("%s is not answering (%s). %s", server, rootCause(err), restart)
	case errors.Is(err, context.DeadlineExceeded), ue != nil:
		return i18n.F("%s took too long to answer. %s", server, retry)
	case errors.Is(err, io.ErrUnexpectedEOF):
		return i18n.F("%s stopped in the middle of its answer. %s", server, retry)
	case strings.HasPrefix(err.Error(), "decode "): // the client's own words
		return i18n.F("%s sent an answer this version cannot read. %s", server, restart)
	}
	return fileErrText(err, retry)
}

// errTextLater is errText for a command or a panel that calls it outside the
// update loop: it reads a copy, not the model that changes meanwhile.
func (m *model) errTextLater() func(err error, again string) string {
	return m.copied().errText
}

// fileErrText is errText for a file on this machine: which one, why, and what
// to correct.
func fileErrText(err error, retry string) string {
	var syntax *json.SyntaxError
	var field *json.UnmarshalTypeError
	var path *fs.PathError
	switch {
	case errors.As(err, &syntax), errors.As(err, &field):
		file, _, ok := strings.Cut(err.Error(), ": "+rootCause(err))
		if !ok {
			return err.Error()
		}
		file = strings.TrimPrefix(file, "settings ")
		if strings.Contains(filepath.Base(file), "settings") {
			retry = i18n.T("onlybash config check shows where. ") + retry
		}
		return i18n.F("The file %s cannot be read: %s. Correct it. %s", file, rootCause(err), retry)
	case errors.As(err, &path):
		do := ""
		if errors.Is(err, fs.ErrPermission) {
			do = i18n.T("Check who may read and write it. ")
		}
		return i18n.F("Could not use %s (%s). %s", path.Path, rootCause(err), do+retry)
	}
	return err.Error()
}

// rootCause is the innermost error: "connection refused" of `Get "http://…":
// dial tcp …: connect: connection refused`.
func rootCause(err error) string {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err.Error()
		}
		err = next
	}
}

// errorRows draws a panel's error whole, wrapped and indented as the panel's
// other rows. What another program said may hold escapes: they are shown.
func errorRows(st *styles, text string, width int) string {
	var b textBuilder
	text = termtext.Printable(strings.Join(strings.Fields(text), " "))
	for _, l := range wrapText(text, max(20, width-4)) {
		b.WriteString("  " + st.red.Render(l) + "\n")
	}
	return b.String()
}
