package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/daemon"
)

func TestDaemonWithoutThisTerminalsProxy(t *testing.T) {
	for _, n := range []string{"https_proxy", "http_proxy", "HTTP_PROXY", "no_proxy", "NO_PROXY", "NODE_EXTRA_CA_CERTS", "ONLYBASH_CLIENT_CERT", "ONLYBASH_CLIENT_KEY", "ONLYBASH_CLIENT_KEY_PASSPHRASE", "CLAUDE_CODE_CLIENT_CERT", "CLAUDE_CODE_CLIENT_KEY", "CLAUDE_CODE_CLIENT_KEY_PASSPHRASE"} {
		t.Setenv(n, "")
	}
	t.Setenv("HTTPS_PROXY", "http://someone:hunter2@proxy.corp.test:3128")
	if m := networkDiffers(&daemon.Lock{}); m != "" {
		t.Errorf("an older daemon did not say what it has: %s", m)
	}
	l := &daemon.Lock{Network: map[string]string{}}
	m := networkDiffers(l)
	for _, w := range []string{"HTTPS_PROXY", "onlybash restart", `"env"`} {
		if !strings.Contains(m, w) {
			t.Errorf("%q lacks %q", m, w)
		}
	}
	var out bytes.Buffer
	if issues := printNetwork(&out, l); len(issues) != 1 {
		t.Errorf("issues %v", issues)
	}
	if s := out.String(); !strings.Contains(s, "HTTPS_PROXY: http://proxy.corp.test:3128 (with a user name)") || strings.Contains(s, "hunter2") || strings.Contains(s, "someone") {
		t.Error(s)
	}
	l.Network["HTTPS_PROXY"] = "http://proxy.corp.test:3128 (with a user name)"
	if m := networkDiffers(l); m != "" {
		t.Error(m)
	}
}
