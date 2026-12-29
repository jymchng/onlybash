package remote

import (
	"strings"
	"testing"
)

func TestSSHSays(t *testing.T) {
	page := "@@@@@\n@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @\n@@@@@\nIT IS POSSIBLE THAT SOMEONE IS DOING SOMETHING NASTY!\nThe fingerprint for the ED25519 key sent by the remote host is\nSHA256:Zaoe+onNyA3E.\nPlease contact your system administrator.\n"
	got := sshSays(page, "gpu")
	if strings.ContainsAny(got, "\n@") || !strings.Contains(got, "SHA256:Zaoe+onNyA3E now") || !strings.Contains(got, "ssh-keygen -R") {
		t.Errorf("%q", got)
	}
	if got := sshSays(" Permission denied (publickey).\n", "gpu"); got != "Permission denied (publickey)." {
		t.Errorf("%q", got)
	}
}
