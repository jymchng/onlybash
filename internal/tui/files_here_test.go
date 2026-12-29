package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// fileHost is a host that takes files, or an older one; lose loses the answer
// to the first prompt.
type fileHost struct {
	able, lose bool
	mu         sync.Mutex
	puts       []string
	got        map[string]string
	tasks      []client.TaskSubmit
}

func (h *fileHost) client(t *testing.T) *client.Client {
	t.Helper()
	h.got = map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		path := strings.TrimPrefix(r.URL.Path, "/v1/remote/hosts/gpu/v1")
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch {
		case path == "/runtime/info":
			able := []string{"sessions"}
			if h.able {
				able = append(able, "files")
			}
			answer(map[string]any{"capabilities": able})
		case r.Method == http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			h.puts = append(h.puts, path)
			h.got[path+r.URL.Query().Get("name")] = string(b)
			answer(map[string]string{"path": "/home/there/in here/" + r.URL.Query().Get("name"), "name": filepath.Base(path)})
		case r.Method == http.MethodPost && strings.HasSuffix(path, "/tasks"):
			var in client.TaskSubmit
			_ = json.NewDecoder(r.Body).Decode(&in)
			if h.tasks = append(h.tasks, in); h.lose && len(h.tasks) == 1 {
				w.WriteHeader(http.StatusBadGateway)
				answer(map[string]any{"error": map[string]string{"code": "remote_host", "message": "timed out"}})
				return
			}
			answer(map[string]string{"task_id": "tsk_1"})
		default:
			answer(map[string]any{})
		}
	}))
	t.Cleanup(srv.Close)
	return client.New(srv.URL).Rebase("/v1/remote/hosts/gpu")
}

func dropped(t *testing.T, name, text string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// A picture pasted and a file dropped into a conversation on another computer
// go there, once, also when the answer to the prompt is lost.
func TestPicturesAndFilesGoToTheHost(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	h := &fileHost{able: true, lose: true}
	o := plainOpts()
	o.Client, o.AgentID, o.SessionID = h.client(t), "agt_1", "ses_1"
	m := pressPaste(t, newModel(o), withPicture(testPNG(t, 9)), "")
	if m.input.Value() != "[Image #1]" {
		t.Fatalf("pasted: %q %s %v", m.input.Value(), m.toast, m.errTexts)
	}
	file, other := dropped(t, "plan (new).pdf", "the plan"), "/srv/data/other.pdf"
	m.notePaste("'" + file + "'")
	text := "[Image #1] read '" + file + "', then " + other + "."
	if !m.brings("read '"+file+"'") || m.brings("read "+other) {
		t.Error("a prompt with a file is told to a running turn as text")
	}
	m.running = true
	send := m.submitTyped(text)
	silent, ok := send().(hostSilentMsg)
	if !ok {
		t.Fatal("the lost answer is not a host that is silent")
	}
	started, ok := silent.send().(turnStartedMsg)
	if !ok || started.taskID != "tsk_1" || len(started.stay) > 0 {
		t.Fatalf("%+v", started)
	}
	if len(h.puts) != 2 || h.got[h.puts[0]] != string(testPNG(t, 9)) || h.got[h.puts[1]+"plan (new).pdf"] != "the plan" {
		t.Errorf("sent %v", h.puts)
	}
	want := "[Image #1] read '/home/there/in here/plan (new).pdf', then /srv/data/other.pdf."
	for i, k := range h.tasks {
		if k.Input != want || k.Metadata[core.MetaPastedImages] != filepath.Base(h.puts[0]) {
			t.Errorf("prompt %d: %q %v", i+1, k.Input, k.Metadata)
		}
		if named := k.Metadata[core.MetaNamedFiles]; named != "/home/there/in here/plan (new).pdf\n"+other {
			t.Errorf("prompt %d names %q", i+1, named)
		}
	}
}

// An older host takes neither: the picture is refused when it is pasted, and
// the prompt goes out with a word about the file.
func TestPicturesAndFilesForAnOlderHost(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	h := &fileHost{}
	o := plainOpts()
	o.Client, o.AgentID, o.SessionID = h.client(t), "agt_1", "ses_1"
	m := pressPaste(t, newModel(o), withPicture(testPNG(t, 9)), "")
	if said := m.toast + fmt.Sprint(m.errTexts); m.input.Value() != "" || !strings.Contains(strings.Join(strings.Fields(said), " "), "cannot be pasted for gpu. Copy the file there") {
		t.Errorf("pasted: %q %s", m.input.Value(), said)
	}
	file := dropped(t, "plan.pdf", "x")
	m.notePaste(file)
	m.running = true
	started, _ := m.submitTyped("read " + file)().(turnStartedMsg)
	m = update(t, m, started)
	if said := fmt.Sprint(m.errTexts); strings.Count(said, "was not sent") != 1 || !strings.Contains(said, "looks for this path on gpu") {
		t.Errorf("%s %+v", said, started)
	}
	if len(h.puts) != 0 || h.tasks[0].Input != "read "+file {
		t.Errorf("%v %q", h.puts, h.tasks[0].Input)
	}
	if s := m.droppedFiles("read /srv/data/other.pdf"); len(s.files) != 0 {
		t.Error("a path that was typed counts as dropped")
	}
}

// Over the limits a file stays, and the person reads why.
func TestFilesOverTheLimit(t *testing.T) {
	h := &fileHost{able: true}
	c := h.client(t)
	big := dropped(t, "big.bin", "")
	if err := os.Truncate(big, 33<<20); err != nil {
		t.Fatal(err)
	}
	text, s := "", &sending{place: "gpu"}
	for _, p := range append([]string{big, t.TempDir()}, func() (many []string) {
		for i := range 12 {
			many = append(many, dropped(t, fmt.Sprintf("%d.txt", i), "x"))
		}
		return many
	}()...) {
		s.files = append(s.files, &sentFile{foundPath: foundPath{path: p, from: len(text), to: len(text) + len(p)}, id: newSendID()})
		text += p + " "
	}
	sent, stay, err := s.send(context.Background(), c, text, map[string]string{})
	if err != nil || len(h.puts) != 10 || len(stay) != 4 {
		t.Fatalf("%d sent, %d stay, %v", len(h.puts), len(stay), err)
	}
	if !strings.Contains(stay[0], "big.bin was not sent") || !strings.Contains(stay[0], "10 files of 32 MB, together 64 MB") || !strings.Contains(stay[1], "Only a single file") {
		t.Errorf("%q", stay)
	}
	if !strings.Contains(sent, big) || strings.Count(sent, "/home/there") != 10 {
		t.Errorf("%s", sent)
	}
}
