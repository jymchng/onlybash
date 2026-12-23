package tui

// What a panel or a command says when it fails (docs/tui.md, "Panels:
// empty, loading, failed"): what went wrong in words, then what to do.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/termtext"
)

// errText is a failed API call for the person: no request line, status or
// Go error chain. again is the command that tries once more, "" for none.
// Errors made on this side are already sentences and stay as they are.
func (m model) errText(err error, again string) string {
	server, restart := "The OnlyBash daemon", "/restart-daemon starts it again."
	switch {
	case m.opts.RemoteServer:
		server, restart = "The OnlyBash server", "Check that it runs."
		if m.opts.Client != nil {
			server += " at " + m.opts.Client.BaseURL()
		}
	case m.overlay != nil: // the hub's prompt starts sessions, not commands
		restart = "In a shell, onlybash restart starts it again."
	}
	retry := "Try again."
	if again != "" {
		retry = "Try again: " + again
	}
	var api *client.APIError
	var ue *url.Error
	var syntax *json.SyntaxError
	var field *json.UnmarshalTypeError
	switch {
	case errors.As(err, &api):
		switch {
		case api.Status == http.StatusUnauthorized:
			if m.opts.RemoteServer {
				return server + " refused the token. Start onlybash again with the right --token."
			}
			return server + " refused this terminal's key. Start onlybash again."
		case api.Status == http.StatusNotFound && api.Code == http.StatusText(http.StatusNotFound):
			// No such route: the API's own 404s have a code.
			if m.opts.RemoteServer {
				return server + " is too old for this. Update it, then try again."
			}
			return server + " is too old for this. " + restart
		case api.Status >= 500:
			return server + " failed: " + firstNonEmptyStr(api.Message, api.Code) + ". " + retry
		}
		return firstNonEmptyStr(api.Message, api.Code)
	case errors.As(err, &ue) && !ue.Timeout():
		return server + " is not answering (" + rootCause(err) + "). " + restart
	case errors.Is(err, context.DeadlineExceeded), ue != nil:
		return server + " took too long to answer. " + retry
	case errors.As(err, &syntax), errors.As(err, &field), errors.Is(err, io.ErrUnexpectedEOF):
		return server + " sent an answer this version cannot read. " + restart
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
	var b strings.Builder
	text = termtext.Printable(strings.Join(strings.Fields(text), " "))
	for _, l := range wrapText(text, max(20, width-4)) {
		b.WriteString("  " + st.red.Render(l) + "\n")
	}
	return b.String()
}
