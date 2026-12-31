//go:build unix

package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/remote"
	"github.com/jymchng/onlybash/internal/remote/sshtest"
)

// Card #501: OnlyBash is updated on a host while a conversation there is open
// here. Its daemon ends and nobody starts the next one: the first message after
// it answered `host "box": EOF` and was lost.
func TestHostSwitchesItsVersion(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	stub, err := sshtest.Write(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remote.SetSSHCommand(stub))
	p := newRemotePair(t, nil, nil)
	home := filepath.Join(dir, "remote")
	if err := os.MkdirAll(filepath.Join(home, ".local", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	daemon := func(version string, posts *atomic.Int32) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// As the daemon does. Answered while its last bytes are still written, a
			// request over a connection that is not kept (TestMain) fails.
			_, _ = io.Copy(io.Discard, r.Body)
			switch {
			case r.URL.Path == "/v1/events/stream":
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"type\":\"daemon.handover\",\"state\":\"exiting\"}\n\n")
			case r.Method == http.MethodPost:
				posts.Add(1)
				fallthrough
			default:
				fmt.Fprintf(w, `{"version":%q,"api_version":1,"capabilities":["sessions"]}`, version)
			}
		}))
		fake := "#!/bin/sh\ncase \"$1 $2\" in\n" +
			"\"version --json\") echo '{\"version\":\"" + version + "\",\"api_version\":1}' ;;\n" +
			"\"daemon ensure\") echo '{\"url\":\"" + s.URL + "\",\"version\":\"" + version + "\",\"pid\":1}' ;;\n" +
			"\"daemon key\") echo '" + tokenB + "' ;;\nesac\n"
		if err := os.WriteFile(filepath.Join(home, ".local", "bin", "onlybash"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		return s
	}
	t.Setenv("OB_STUB_EXE", exe)
	t.Setenv("OB_STUB_LOG", filepath.Join(dir, "ssh.log"))
	t.Setenv("OB_STUB_REMOTE_HOME", home)
	var before, after atomic.Int32
	old := daemon("v1", &before)
	p.setHost("lab", config.RemoteHost{SSH: "me@lab"})
	ask := func(method, path string) (int, string) {
		w := httptest.NewRecorder()
		p.a.remote.Proxy(w, httptest.NewRequestWithContext(context.Background(), method, "/", strings.NewReader("{}")), "lab", path)
		return w.Code, w.Body.String()
	}
	if code, body := ask("GET", "/v1/runtime/info"); code != 200 || !strings.Contains(body, "v1") {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := ask("GET", "/v1/events/stream"); code != 200 || !strings.Contains(body, "exiting") {
		t.Fatalf("%d %s", code, body)
	}
	old.CloseClientConnections()
	old.Close()
	defer daemon("v2", &after).Close()
	if code, body := ask("POST", "/v1/agents/agt_1/tasks"); code != 200 || !strings.Contains(body, "v2") || before.Load() != 0 || after.Load() != 1 {
		t.Errorf("the message after the switch: %d %s; %d and %d arrived", code, body, before.Load(), after.Load())
	}
}
