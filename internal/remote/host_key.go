package remote

import (
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

var keyPrint = lazyregexp.New(`SHA256:[A-Za-z0-9+/=]+`)

// sshSays is what ssh wrote about a failure, with its page about a changed
// host key as what it means and what to do: cut off, that page ends before
// the part that helps.
func sshSays(text, host string) string {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "REMOTE HOST IDENTIFICATION HAS CHANGED") {
		return text
	}
	now := ""
	if p := keyPrint.FindString(text); p != "" {
		now = " (it is " + p + " now)"
	}
	return "the host key is not the one of the last connection" + now + ". Either the computer was set up anew, or something else answers in its place. Nothing was sent. If you know why it changed: look up the name that ssh uses with ssh -G " + host + ", remove the old key with ssh-keygen -R NAME, connect once with ssh " + host
}
