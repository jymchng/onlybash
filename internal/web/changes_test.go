package web

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// The files are there while the first turn still runs, and what may hold
// secrets stays here then, too.
func TestChangesOfTheFirstTurnWhileItRuns(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	goOn := make(chan struct{})
	answers := runs(`echo hello > made; echo KEY=sesame > .env`)
	l := newLab(t, func(ctx context.Context, req model.Request) model.Message {
		if req.Messages[len(req.Messages)-1].Role == model.RoleTool {
			select {
			case <-goOn:
			case <-ctx.Done():
			}
		}
		return answers(ctx, req)
	})
	if out, err := exec.Command("git", "-C", l.dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	k := l.turn("change them", core.PermBypass, nil)
	b := l.browser()
	at := "/web/sessions/" + k.SessionID + "/changes"
	var got changes
	var raw string
	l.until("the files of the turn that runs", func() bool {
		_, raw = b.do("GET", at, nil, nil)
		got = changes{}
		return json.Unmarshal([]byte(raw), &got) == nil && len(got.Files) == 2
	})
	if f := got.Files[0]; f.Path != ".env" || !f.Secret || f.Added != 0 {
		t.Errorf("%s", raw)
	}
	if f := got.Files[1]; f.Path != "made" || f.Added != 1 || got.Behind || got.Reason != "" {
		t.Errorf("%s", raw)
	}
	for name, want := range map[string]bool{"made": true, ".env": false} {
		if _, body := b.do("GET", at+"?path="+name, nil, nil); strings.Contains(body, "+hello") != want || strings.Contains(body, "sesame") {
			t.Errorf("%s: %s", name, body)
		}
	}
	if now, err := l.api.GetTask(context.Background(), k.ID); err != nil || now.State.Terminal() {
		t.Errorf("the turn is over: %+v, %v", now, err)
	}
	close(goOn)
	l.over(k.ID)
}

// The files that a conversation changed, with their lines; of a file that may
// hold secrets its name alone, and of nothing else anything.
func TestChanges(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil || runtime.GOOS == "windows" { // links, and names of files
		t.Skip("needs git and Linux or macOS")
	}
	l := newLab(t, runs(`printf 'one\nthree\n' > a.txt; printf 'KEY=sesame\n' > .env.local; mv server.pem plain.txt; echo more >> plain.txt; printf 'a\0b' > blob; `+
		`printf 'x\342\200\256y\n' > odd; awk 'BEGIN{for(i=0;i<40000;i++)print "a line of a long file"}' > long; printf '%03000d\n' 7 > wide; cp .env.local copied; ln -s /etc/passwd link; mkdir private; echo sesame > private/n.txt`))
	secret := strings.Repeat("sesame of the key\n", 20)
	if err := os.MkdirAll(filepath.Join(l.dir, ".onlybash"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{".onlybash/settings.json": `{"permissions":{"deny":["Read(./private/**)"]}}`, "a.txt": "one\ntwo\n", "server.pem": secret, "untouched": "nobody asked\n"} {
		if err := os.WriteFile(filepath.Join(l.dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "-C", l.dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	k := l.over(l.turn("change them", core.PermBypass, nil).ID)
	b := l.browser()
	at := "/web/sessions/" + k.SessionID + "/changes"

	_, raw := b.do("GET", at, nil, nil)
	var got changes
	if err := json.Unmarshal([]byte(raw), &got); err != nil || got.Reason != "" || got.More {
		t.Fatalf("%v: %s", err, raw)
	}
	find := func(path string) *changed {
		if i := slices.IndexFunc(got.Files, func(f changed) bool { return f.Path == path }); i >= 0 {
			return &got.Files[i]
		}
		t.Errorf("%s is not there: %s", path, raw)
		return &changed{}
	}
	if f := find("a.txt"); f.Added != 1 || f.Removed != 1 || f.State != "" || f.Secret {
		t.Errorf("%+v", f)
	}
	for _, name := range []string{".env.local", "plain.txt", "copied", "private/n.txt"} { // a name, an old name, the same content, a rule
		if f := find(name); !f.Secret || f.Added != 0 || f.Removed != 0 {
			t.Errorf("%+v", f)
		}
	}
	if f := find("blob"); f.Bytes == nil || *f.Bytes != 3 || f.State != "new, binary" {
		t.Errorf("%+v", f)
	}
	if f := find("link"); f.State != "new, link" || f.Added != 0 {
		t.Errorf("%+v", f)
	}
	if strings.Contains(raw, "untouched") || strings.Contains(raw, "sesame") {
		t.Errorf("too much: %s", raw)
	}

	file := func(path string) (int, string, changedFile) {
		st, body := b.do("GET", at+"?path="+url.QueryEscape(path), nil, nil)
		var f changedFile
		_ = json.Unmarshal([]byte(body), &f)
		return st, body, f
	}
	if st, body, f := file("a.txt"); st != 200 || f.Cut || strings.Join(f.Lines[1:], "|") != " one|-two|+three" {
		t.Errorf("%d %s", st, body)
	}
	for _, name := range []string{".env.local", "plain.txt", "copied", "private/n.txt"} {
		if st, body, f := file(name); st != 200 || len(f.Lines) > 0 || strings.Contains(body, "sesame") {
			t.Errorf("%s: %d %s", name, st, body)
		}
	}
	if _, body, f := file("link"); len(f.Lines) > 0 || strings.Contains(body, "passwd") {
		t.Errorf("a link: %s", body)
	}
	if _, body, f := file("odd"); f.Lines[1] != `+x\u202ey` {
		t.Errorf("%s", body)
	}
	if _, body, f := file("long"); !f.Cut || len(body) > 2*maxChangedFile || len(f.Lines) < 1000 {
		t.Errorf("a long file: %d bytes, cut %v", len(body), f.Cut)
	}
	if _, _, f := file("wide"); !f.Cut || len(f.Lines) != 2 || len(f.Lines[1]) > maxChangedLine {
		t.Errorf("a long line: %+v", f)
	}
	for _, name := range []string{"untouched", "../a.txt", "/etc/passwd", filepath.Join(l.dir, "a.txt"), "server.pem", ""} {
		if st, body, _ := file(name); st != 404 {
			t.Errorf("%q: %d %s", name, st, body)
		}
	}
	if st, _ := b.do("GET", at+"?task_id=x", nil, nil); st != 400 {
		t.Errorf("another parameter: %d", st)
	}
	if st, _ := b.do("POST", at, struct{}{}, nil); st != 403 {
		t.Errorf("POST: %d", st)
	}
	if st, _ := b.do("GET", "/web/sessions/ses_none/changes", nil, nil); st != 404 {
		t.Errorf("no conversation: %d", st)
	}
	l.web.differWait = 10 * time.Millisecond
	l.web.differs <- struct{}{} // another one is being read
	if st, body := b.do("GET", at, nil, nil); st != 503 {
		t.Errorf("while it is busy: %d %s", st, body)
	}
	<-l.web.differs
	if st, _ := l.stranger().do("GET", at, nil, nil); st != 401 {
		t.Errorf("not signed in: %d", st)
	}
}
