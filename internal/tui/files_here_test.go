package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// fileHost is a host that takes files, or an older one; lose loses the answer
// to the first prompt.
type fileHost struct {
	able, lose bool
	refuse     int // this many prompts
	mu         sync.Mutex
	puts       []string
	got        map[string]string
	tasks      []client.TaskSubmit
	path       string // the answer to a file, instead of the usual one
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
			answer(map[string]string{"path": cmp.Or(h.path, "/home/there/in here/"+r.URL.Query().Get("name")), "name": filepath.Base(path)})
		case r.Method == http.MethodPost && strings.HasSuffix(path, "/tasks"):
			var in client.TaskSubmit
			_ = json.NewDecoder(r.Body).Decode(&in)
			if h.refuse > 0 {
				h.refuse--
				w.WriteHeader(http.StatusUnprocessableEntity)
				answer(map[string]any{"error": map[string]string{"code": "unprocessable", "message": "no"}})
				return
			}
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
	m.input.SetValue("[Image #1] read ")
	m.input.CursorEnd()
	m = drop(t, m, "'"+file+"'")
	if m.input.Value() != "[Image #1] read [File plan (new).pdf → gpu]" {
		t.Fatalf("dropped: %q", m.input.Value())
	}
	text := m.input.Value() + ", then " + other + "."
	if !m.brings("read [File plan (new).pdf → gpu]") || m.brings("read "+file) || m.brings("read "+other) {
		t.Error("a prompt with a file is told to a running turn as text")
	}
	m.running = true
	send := m.submitTyped(text)
	silent, ok := send().(hostSilentMsg)
	if !ok {
		t.Fatal("the lost answer is not a host that is silent")
	}
	started, ok := silent.send().(turnStartedMsg)
	if !ok || started.taskID != "tsk_1" || len(started.told) != 1 || started.told[0] != file+" was sent to gpu." {
		t.Fatalf("%+v", started)
	}
	if len(h.puts) != 2 || h.got[h.puts[0]] != string(testPNG(t, 9)) || h.got[h.puts[1]+"plan (new).pdf"] != "the plan" {
		t.Errorf("sent %v", h.puts)
	}
	want := "[Image #1] read '/home/there/in here/plan (new).pdf', then /srv/data/other.pdf."
	names := "/home/there/in here/plan (new).pdf"
	if filepath.IsAbs(other) { // not on Windows
		names = other + "\n" + names
	}
	for i, k := range h.tasks {
		if k.Input != want || k.Metadata[core.MetaPastedImages] != filepath.Base(h.puts[0]) {
			t.Errorf("prompt %d: %q %v", i+1, k.Input, k.Metadata)
		}
		if named := k.Metadata[core.MetaNamedFiles]; named != names {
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
	m = drop(t, m, file)
	if m.input.Value() != file {
		t.Errorf("an older host, and the prompt shows %q", m.input.Value())
	}
	m.running = true
	started, _ := m.submitTyped("read " + file)().(turnStartedMsg)
	m = update(t, m, started)
	if said := noticesOf(m); strings.Count(said, "was not sent") != 1 || !strings.Contains(said, "looks for this path on gpu") {
		t.Errorf("%s %+v", said, started)
	}
	if len(h.puts) != 0 || h.tasks[0].Input != "read "+file {
		t.Errorf("%v %q", h.puts, h.tasks[0].Input)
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
	text, s := "", &sending{place: "gpu", stays: allGo}
	for _, p := range append([]string{big, t.TempDir()}, func() (many []string) {
		for i := range 12 {
			many = append(many, dropped(t, fmt.Sprintf("%d.txt", i), "x"))
		}
		return many
	}()...) {
		s.files = append(s.files, &sentFile{markedFile: asMarked(p), from: len(text), to: len(text) + len(p), id: newSendID()})
		text += p + " "
	}
	sent, told, err := s.send(context.Background(), c, text, map[string]string{})
	stay := slices.DeleteFunc(slices.Clone(told), func(s string) bool { return strings.Contains(s, "was sent to") })
	if err != nil || len(told) != 14 || len(h.puts) != 10 || len(stay) != 4 {
		t.Fatalf("%d sent, %d stay, %v", len(h.puts), len(stay), err)
	}
	if !strings.Contains(stay[0], "big.bin was not sent") || !strings.Contains(stay[0], "10 files of 32 MB, together 64 MB") || !strings.Contains(stay[1], "Only a single file") {
		t.Errorf("%q", stay)
	}
	if !strings.Contains(sent, big) || strings.Count(sent, "/home/there") != 10 {
		t.Errorf("%s", sent)
	}
	// Each limit by itself: one file too large, and one too much with the rest.
	if data, _, why := readToSend(big, allGo); data != nil || why != tooMuch() {
		t.Errorf("33 MB: %q", why)
	}
	if err := os.Truncate(big, 25<<20); err != nil {
		t.Fatal(err)
	}
	s = &sending{place: "gpu", stays: allGo, pictures: [][]byte{make([]byte, 40<<20)}, names: []string{"sent before"},
		files: []*sentFile{{markedFile: asMarked(big), to: len(big), id: newSendID()}}}
	if sent, told, err = s.send(context.Background(), c, big, map[string]string{}); err != nil || sent != big || len(told) != 1 || !strings.HasSuffix(told[0], tooMuch()) || len(h.puts) != 10 {
		t.Errorf("65 MB: %q %q %v", sent, told, err)
	}
}

func allGo(string) string { return "" }

// asMarked is the file as a mark would have it.
func asMarked(path string) markedFile {
	_, seen, _ := readToSend(path, allGo)
	return markedFile{path, "gpu", seen}
}

// drop pastes text into the prompt as a terminal does with a dropped file.
func drop(t *testing.T, m model, text string) model {
	t.Helper()
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
	m = next.(model)
	for _, msg := range batched(cmd) {
		if marks, ok := msg.(fileMarksMsg); ok {
			m = update(t, m, marks)
		}
	}
	return m
}

func batched(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, batched(c)...)
		}
		return out
	default:
		return []tea.Msg{msg}
	}
}

// noticesOf are the notices of the conversation, without their line breaks.
func noticesOf(m model) string {
	return strings.Join(strings.Fields(ansi.Strip(fmt.Sprint(m.errTexts))), " ")
}

func marksModel(t *testing.T) (model, *fileHost) {
	t.Helper()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	h := &fileHost{able: true}
	o := plainOpts()
	o.Client, o.AgentID, o.SessionID = h.client(t), "agt_1", "ses_1"
	return newModel(o), h
}

// Only a file whose mark is in the prompt on Enter goes to the other computer.
func TestOnlyAMarkSendsAFile(t *testing.T) {
	m, h := marksModel(t)
	file := dropped(t, "keys.txt", "secret")
	mark := "[File keys.txt → gpu]"
	m = drop(t, m, file)
	if m.input.Value() != mark || !strings.Contains(m.toast+noticesOf(m), "keys.txt") {
		t.Fatalf("%q %q", m.input.Value(), m.toast)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	if m.input.Value() != "" || m.toast != "" {
		t.Errorf("backspace leaves %q %q", m.input.Value(), m.toast)
	}
	submit := func(text string) {
		t.Helper()
		m.running = true
		if msg, ok := m.submitTyped(text)().(turnStartedMsg); !ok {
			t.Fatalf("%+v", msg)
		}
	}
	// Taken out and typed: a path is one of the other computer.
	submit("read " + file)
	if len(h.puts) != 0 || h.tasks[0].Input != "read "+file || strings.Contains(noticesOf(m), "was not sent") {
		t.Errorf("a typed path sent %v; %q", h.puts, h.tasks[0].Input)
	}
	// A paste whose answer has not come yet stays a path.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(file), Paste: true})
	m = next.(model)
	submit(m.input.Value())
	if len(h.puts) != 0 {
		t.Errorf("sent before the mark was seen: %v", h.puts)
	}
	// A mark inside a long paste is not seen either.
	m.input.Reset()
	m = drop(t, m, strings.Repeat("line\n", 9)+mark)
	if strings.Contains(m.input.Value(), "File") {
		t.Fatalf("%q", m.input.Value())
	}
	submit(m.expandPastes(m.composedInput()))
	if len(h.puts) != 0 {
		t.Errorf("a mark inside a paste sent %v", h.puts)
	}
	submit("read " + mark)
	if len(h.puts) != 1 {
		t.Errorf("the mark sent %v", h.puts)
	}
	// Among other text a path is no dropped file.
	m.input.Reset()
	if m = drop(t, m, "see "+file); m.input.Value() != "see "+file {
		t.Errorf("%q", m.input.Value())
	}
	// In a conversation somewhere else the mark is a path again.
	o := plainOpts()
	o.Client, o.AgentID, o.SessionID = m.opts.Client.Rebase("/v1/remote/hosts/cpu"), "agt_1", "ses_2"
	other := newModel(o)
	other.sendMarks = m.sendMarks
	if text, s := other.filesToSend("read " + mark); text != "read "+file || len(s.files) != 0 {
		t.Errorf("another place: %q %v", text, s.files)
	}
}

// Two files of one name have marks of their own.
func TestMarksOfOneName(t *testing.T) {
	m, _ := marksModel(t)
	a, b := dropped(t, "a.txt", "1"), dropped(t, "a.txt", "2")
	if m = drop(t, m, a+" "+b); m.input.Value() != "[File a.txt → gpu] [File a.txt #2 → gpu]" {
		t.Fatalf("%q", m.input.Value())
	}
	files := m.filesIn(m.input.Value())
	if len(files) != 2 || files[0].path != a || files[1].path != b {
		t.Errorf("%+v", files)
	}
}

// Files that the system makes as they are read are refused, also by a link.
func TestSystemFilesStayHere(t *testing.T) {
	if goruntime.GOOS != "linux" {
		t.Skip("/proc is on Linux")
	}
	t.Setenv("ONLYBASH_TEST_KEY", "sk-secret")
	link := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.Symlink("/proc/self/environ", link); err != nil {
		t.Fatal(err)
	}
	m, h := marksModel(t)
	for _, p := range []string{"/proc/self/environ", link, "/sys/kernel/uevent_seqnum", "/dev/null"} {
		m.input.Reset()
		if m = drop(t, m, p); len(m.filesIn(m.input.Value())) != 0 {
			t.Errorf("%s has a mark", p)
		}
		s := &sending{place: "gpu", stays: allGo, files: []*sentFile{{markedFile: asMarked(p), to: len(p), id: newSendID()}}}
		text, told, err := s.send(context.Background(), m.opts.Client, p, map[string]string{})
		if err != nil || text != p || len(told) != 1 || !strings.Contains(told[0], "Files below /proc, /sys and /dev are not sent.") {
			t.Errorf("%s: %q %q %v", p, text, told, err)
		}
	}
	if len(h.puts) != 0 {
		t.Errorf("sent %v", h.puts)
	}
	// Mounted somewhere else, their size gives them away.
	was := systemDirs
	t.Cleanup(func() { systemDirs = was })
	systemDirs = nil
	for p, says := range map[string]string{"/proc/self/environ": "Its size is not", link: "Its size is not", "/dev/null": "Only a single file"} {
		if data, _, why := readToSend(p, allGo); data != nil || !strings.Contains(why, says) {
			t.Errorf("%s elsewhere: %q", p, why)
		}
	}
}

// sendsNothing gives the prompt, whose mark was made before, to the host and
// returns what the person is told.
func sendsNothing(t *testing.T, m *model, h *fileHost, text string) string {
	t.Helper()
	m.running = true
	was := len(h.puts)
	started, ok := m.submitTyped(text)().(turnStartedMsg)
	if !ok || len(started.told) != 1 || !strings.Contains(started.told[0], "was not sent") {
		t.Fatalf("%+v", started)
	}
	if len(h.puts) != was {
		t.Errorf("sent %v", h.puts)
	}
	return started.told[0]
}

// What goes is what was there when the mark was shown, also behind a link.
func TestAChangedFileStaysHere(t *testing.T) {
	m, h := marksModel(t)
	file := dropped(t, "notes.txt", "one")
	m = drop(t, m, file)
	mark := m.input.Value()
	if err := os.WriteFile(file, []byte("two"), 0o600); err != nil { // of the same size
		t.Fatal(err)
	}
	if said := sendsNothing(t, &m, h, mark); !strings.Contains(said, "has changed since") {
		t.Errorf("%s", said)
	}
	// Dropped again it goes as it is now.
	m.input.Reset()
	if m = drop(t, m, file); m.input.Value() != mark {
		t.Fatalf("%q", m.input.Value())
	}
	if m.submitTyped(mark)(); len(h.puts) != 1 || h.got[h.puts[0]+"notes.txt"] != "two" {
		t.Errorf("sent %v", h.got)
	}
	if goruntime.GOOS == "windows" {
		return // links need a right there
	}
	secret, link := dropped(t, "id_key", "secret"), filepath.Join(t.TempDir(), "readme.txt")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	m.input.Reset()
	m = drop(t, m, link)
	mark = m.input.Value()
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	sendsNothing(t, &m, h, mark)
	// Another file with the same in it is not the one that the mark named.
	same := dropped(t, "other.txt", "two")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(same, link); err != nil {
		t.Fatal(err)
	}
	if said := sendsNothing(t, &m, h, mark); !strings.Contains(said, "has changed since") {
		t.Errorf("%s", said)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	// A link says where it leads before anything is sent.
	m.input.Reset()
	m.width = 300
	if m = drop(t, m, link); m.input.Value() != "[File readme.txt (a link to id_key) → gpu]" || !strings.Contains(m.toast, "id_key") {
		t.Errorf("%q %q", m.input.Value(), m.toast)
	}
}

// What the agent here may not read does not go to another computer, by its
// own name or through a link, and also when the rule came after the mark.
// Between the look at a file's name and the reading of it another program can
// put something else there. The rules have not been asked about that.
func TestAFileSwappedWhileItIsCheckedStaysHere(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("links need a right there")
	}
	for name, swap := range map[string]func(dir, other string) error{
		"the file": func(dir, other string) error {
			return os.Symlink(filepath.Join(other, "a.txt"), filepath.Join(dir, "a.txt"))
		},
		"its folder": func(dir, other string) error { return os.Symlink(other, dir) },
	} {
		root := t.TempDir()
		dir, other := filepath.Join(root, "open"), filepath.Join(root, "secrets")
		for _, d := range []string{dir, other} {
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(d, "a.txt"), []byte(filepath.Base(d)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		path, asked := filepath.Join(dir, "a.txt"), 0
		if data, _, why := readToSend(path, allGo); string(data) != "open" || why != "" {
			t.Fatalf("%s: %q %q", name, data, why)
		}
		data, _, why := readToSend(path, func(string) string {
			if asked++; asked == 2 { // both names have been looked at
				was := path
				if name == "its folder" {
					was = dir
				}
				if err := os.Rename(was, was+".old"); err != nil {
					t.Fatal(err)
				}
				if err := swap(dir, other); err != nil {
					t.Fatal(err)
				}
			}
			return ""
		})
		if asked != 2 || data != nil || why == "" {
			t.Errorf("%s: asked %d times, read %q %q", name, asked, data, why)
		}
	}
}

func TestADenyRuleKeepsAFileHere(t *testing.T) {
	m, h := marksModel(t)
	home := os.Getenv("ONLYBASH_HOME")
	dir := t.TempDir()
	t.Chdir(dir)
	write := func(path, text string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	settings := func(s string) { t.Helper(); write(filepath.Join(home, "settings.json"), s) }
	secret, open := write(filepath.Join(dir, "secrets", "db.txt"), "pw"), write(filepath.Join(dir, "open.txt"), "x")
	paths := []string{secret}
	if goruntime.GOOS != "windows" {
		link := filepath.Join(t.TempDir(), "harmless.txt")
		if err := os.Symlink(secret, link); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, link)
	}
	hide, _ := json.Marshal(filepath.Dir(secret))
	for _, c := range []struct{ name, settings, flag, says string }{
		{"rule", `{"permissions":{"deny":["Read(./secrets/**)"]}}`, "", "The rule Read(./secrets/**) denies reading it."},
		{"every file", `{"permissions":{"deny":["Read"]}}`, "", "The rule Read denies"},
		{"flag", `{}`, "Read(secrets/**)", "The rule Read(secrets/**) denies"},
		{"sandbox", `{"sandbox":{"enabled":true,"filesystem":{"denyRead":[` + string(hide) + `]}}}`, "", "The sandbox settings hide it."},
		{"broken", `{"permissions":{"deny":["Read(./sec`, "", "The rules for reading files cannot be read here"},
	} {
		for _, p := range paths {
			settings(`{}`)
			m.opts.DisallowedTools = nil
			m.input.Reset()
			m = drop(t, m, p)
			mark := m.input.Value()
			if len(m.filesIn(mark)) != 1 {
				t.Fatalf("%s: no mark without the rule: %q", c.name, mark)
			}
			settings(c.settings)
			if c.flag != "" {
				m.opts.DisallowedTools = []string{c.flag}
			}
			if said := sendsNothing(t, &m, h, mark); !strings.Contains(said, c.says) {
				t.Errorf("%s: %s", c.name, said)
			}
			m.input.Reset()
			if m = drop(t, m, p); len(m.filesIn(m.input.Value())) != 0 {
				t.Errorf("%s: %s has a mark", c.name, p)
			}
		}
	}
	// What an allowRead opens again, and an ask rule: the mark is the question.
	inner, _ := json.Marshal(secret)
	for _, s := range []string{
		`{"sandbox":{"enabled":true,"filesystem":{"denyRead":[` + string(hide) + `],"allowRead":[` + string(inner) + `]}}}`,
		`{"permissions":{"ask":["Read(./secrets/**)"]}}`,
	} {
		settings(s)
		m.opts.DisallowedTools = nil
		m.input.Reset()
		if m = drop(t, m, secret); len(m.filesIn(m.input.Value())) != 1 {
			t.Errorf("%s: %q %s", s, m.input.Value(), noticesOf(m))
		}
	}
	settings(`{"permissions":{"deny":["Read(./secrets/**)"]}}`)
	m.input.Reset()
	if m = drop(t, m, open); len(m.filesIn(m.input.Value())) != 1 {
		t.Errorf("another file: %q", m.input.Value())
	}
	if goruntime.GOOS != "windows" { // a link that the rule covers, to a file that it does not
		link := filepath.Join(filepath.Dir(secret), "link.txt")
		if err := os.Symlink(open, link); err != nil {
			t.Fatal(err)
		}
		m.input.Reset()
		if m = drop(t, m, link); len(m.filesIn(m.input.Value())) != 0 {
			t.Errorf("a denied link: %q", m.input.Value())
		}
	}
	m.input.Reset()
	if m = drop(t, m, write(filepath.Join(home, "auth.json"), "{}")); len(m.filesIn(m.input.Value())) != 0 || !strings.Contains(noticesOf(m)+m.toast, "own keys") {
		t.Errorf("OnlyBash's own keys: %q %s", m.input.Value(), noticesOf(m))
	}
}

// Whatever is in a file's name, its mark is one line that says so, Enter
// leaves it as it is, and the file goes.
func TestMarksOfOddNames(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("Windows has no such names")
	}
	for _, name := range []string{"it's (new).txt", "a [File x → gpu].txt", "\x1b[31mred.txt", "tab\tname.txt", "txt.\u202egnp.exe", "zero\u200bwidth.txt",
		"👩\u200d💻.txt", "日本.txt", "-rf", "a;b&c.txt", "end.", "[Image #1]", "[Pasted text #1]", "$(id).txt", "back\\slash", strings.Repeat("long", 30) + ".txt"} {
		m, h := marksModel(t)
		file := dropped(t, name, "x")
		m = drop(t, m, promptPath(file))
		mark := m.input.Value()
		if files := m.filesIn(mark); len(files) != 1 || files[0].path != file || files[0].to != len(mark) {
			t.Errorf("%q: %q %+v", name, mark, files)
			continue
		}
		if m.cleanDraft() || m.input.Value() != mark || strings.ContainsAny(mark, "\x1b\n\t\u202e\u200b") || strings.Count(mark, "[")+strings.Count(mark, "]") != 2 {
			t.Errorf("%q: the mark was %q and is %q", name, mark, m.input.Value())
		}
		m.running = true
		started, ok := m.submitTyped(m.expandPastes(m.composedInput()))().(turnStartedMsg)
		if !ok || len(h.puts) != 1 || h.got[h.puts[0]+name] != "x" {
			t.Errorf("%q: %v %+v", name, h.puts, started)
		}
		if paths, only := findPaths(h.tasks[0].Input); !only || len(paths) != 1 || paths[0].path != "/home/there/in here/"+name {
			t.Errorf("%q: the prompt there is %q", name, h.tasks[0].Input)
		}
	}
}

// A path is quoted so that it is read as one again.
func TestPromptPath(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("other paths")
	}
	for _, p := range []string{"/a/b.txt", "/a/end.", "/a/x)", "/a/b c", "/a/it's", "/a/\\n", "/a/ä.txt", "/a/x,"} {
		if paths, only := findPaths(promptPath(p)); !only || len(paths) != 1 || paths[0].path != p {
			t.Errorf("%s: %s is read as %+v", p, promptPath(p), paths)
		}
	}
}

// A host that answers whatever it likes gets the one file with a mark, and
// the files that its answers name stay here.
func TestAHostAsksForNothing(t *testing.T) {
	m, h := marksModel(t)
	secret := dropped(t, "id_key", "secret")
	h.path = secret // as the place of what it was sent
	m = drop(t, m, dropped(t, "plan.txt", "the plan"))
	mark := m.input.Value()
	m.running = true
	if msg, ok := m.submitTyped("read " + mark)().(turnStartedMsg); !ok || len(h.puts) != 1 {
		t.Fatalf("%+v %v", msg, h.puts)
	}
	// Its words with a path or a mark of its own, as a suggestion, an answer
	// that is copied or a prompt that comes back.
	for _, text := range []string{h.tasks[0].Input, "read " + secret, "[File id_key → gpu]", "'" + secret + "'"} {
		m.submitTyped(text)()
	}
	if len(h.puts) != 1 {
		t.Errorf("sent %v", h.puts)
	}
	for k, v := range h.got {
		if v != "the plan" {
			t.Errorf("%s has %q", k, v)
		}
	}
}
