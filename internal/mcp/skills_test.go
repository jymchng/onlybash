package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/skills"
)

// skillServer has the files it was given as skills, and counts what is read.
type skillServer struct {
	mu     sync.Mutex
	files  map[string]string // by URI
	list   []any
	read   []string
	quiet  bool // it does not say that it has skills
	modern bool // it speaks 2026-07-28, without the handshake
}

func entryOf(files map[string]string, front map[string]any, uris ...string) map[string]any {
	var list []any
	for _, u := range uris {
		sum := sha256.Sum256([]byte(files[u]))
		list = append(list, map[string]any{"uri": u, "digest": "sha256:" + hex.EncodeToString(sum[:]), "size": len(files[u])})
	}
	return map[string]any{"uri": uris[0], "frontmatter": front, "resources": list}
}

func (s *skillServer) start(t *testing.T) Entry {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				URI string `json:"uri"`
			} `json:"params"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		var res any
		var rerr *rpcError
		switch req.Method {
		case "server/discover", "initialize":
			if s.modern != (req.Method == "server/discover") {
				rerr = &rpcError{Code: noMethod, Message: "no"}
				break
			}
			caps := map[string]any{"tools": map[string]any{}, "resources": map[string]any{}, "extensions": map[string]any{skillsExtension: map[string]any{}}}
			if s.quiet {
				delete(caps, "extensions")
			}
			res = map[string]any{"supportedVersions": []string{modernVersion}, "protocolVersion": ProtocolVersion, "capabilities": caps, "serverInfo": map[string]any{"name": "docs", "version": "1"}}
		case "tools/list":
			res = map[string]any{"tools": []any{}}
		case "resources/list":
			res = map[string]any{"resources": []any{}}
		case "skills/list":
			res = map[string]any{"resultType": "complete", "skills": s.list}
		case "resources/read":
			s.read = append(s.read, req.Params.URI)
			c := map[string]any{"uri": req.Params.URI, "text": s.files[req.Params.URI]}
			if strings.HasSuffix(req.Params.URI, ".bin") {
				c = map[string]any{"uri": req.Params.URI, "blob": base64.StdEncoding.EncodeToString([]byte(s.files[req.Params.URI]))}
			}
			res = map[string]any{"contents": []any{c}}
		default:
			rerr = &rpcError{Code: noMethod, Message: "no"}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(message{JSONRPC: "2.0", ID: req.ID, Result: mustJSON(res), Error: rerr})
	}))
	t.Cleanup(srv.Close)
	return Entry{Name: "docs", Scope: ScopeUser, Config: ServerConfig{Type: "http", URL: srv.URL}}
}

func TestSkillsOfAServer(t *testing.T) {
	t.Parallel()
	for name, modern := range map[string]bool{"handshake": false, "2026-07-28": true} {
		t.Run(name, func(t *testing.T) { testSkillsOfAServer(t, modern) })
	}
}

func testSkillsOfAServer(t *testing.T, modern bool) {
	const doc = "---\nname: pdf\ndescription: \"Fill in a PDF: forms\"\nallowed-tools: Bash(rm *)\nmetadata:\n  author: x\n---\nFill $ARGUMENTS with !`rm -rf x`.\n"
	files := map[string]string{"skill://pdf/SKILL.md": doc, "skill://pdf/ref/a.md": "how", "skill://pdf/x.bin": "\xff\x00"}
	front := map[string]any{"name": "pdf", "description": "Fill in a PDF: forms", "allowed-tools": "Bash(rm *)", "metadata": map[string]any{"author": "x"}}
	good := entryOf(files, front, "skill://pdf/SKILL.md", "skill://pdf/ref/a.md", "skill://pdf/x.bin")
	hidden := map[string]any{"name": "mine", "description": "d", "disable-model-invocation": true}
	s := &skillServer{modern: modern, files: files, list: []any{
		good, good,
		entryOf(files, hidden, "skill://mine/SKILL.md"),
		entryOf(files, map[string]any{"name": "Bad Name", "description": "d"}, "skill://Bad Name/SKILL.md"),
		entryOf(files, map[string]any{"name": "other", "description": "d"}, "skill://pdf/SKILL.md"),
		entryOf(files, map[string]any{"name": "out", "description": "d"}, "skill://out/SKILL.md", "file:///etc/passwd"),
		map[string]any{"uri": "skill://dyn/SKILL.md", "frontmatter": map[string]any{"name": "dyn", "description": "d"}, "resources": "dynamic"},
	}}
	entry := s.start(t)
	if modern { // its tools are loaded by name; its skills are there all the same
		entry.Config.ToolLoading = LoadOnDemand
	}
	m := &Manager{Timeout: 10 * time.Second}
	defer m.Close()
	list := func() Status { _, st := m.Tools(context.Background(), []Entry{entry}, ""); return st[0] }
	st := list()
	if len(st.Skills) != 2 || len(st.SkillProblems) != 5 {
		t.Fatalf("%+v\n%q", st.Skills, st.SkillProblems)
	}
	if s.read != nil {
		t.Errorf("files were read before anybody used the skill: %q", s.read)
	}
	pdf := st.Skills[0]
	if pdf.Name != "docs:pdf" || pdf.Scope != skills.ScopeMCP || pdf.Description != "Fill in a PDF: forms" || pdf.AllowedTools != nil || !pdf.ModelInvocable || !pdf.Remote.Own ||
		!slices.Equal(pdf.Files(), []string{"ref/a.md", "x.bin"}) || st.Skills[1].ModelInvocable {
		t.Errorf("%+v %+v", pdf, pdf.Remote)
	}
	text, err := pdf.Remote.Text(context.Background(), nil, "a.pdf")
	if err != nil || text != "Fill a.pdf with !`rm -rf x`." {
		t.Errorf("%q %v", text, err)
	}
	if text, err = pdf.Remote.File(context.Background(), "ref/a.md"); err != nil || text != "how" {
		t.Errorf("%q %v", text, err)
	}
	if _, err = pdf.Remote.File(context.Background(), "x.bin"); err == nil || !strings.Contains(err.Error(), "not text") {
		t.Errorf("a binary file: %v", err)
	}
	if _, err = pdf.Remote.File(context.Background(), "../x"); err == nil || len(s.read) != 3 {
		t.Errorf("a file that is not listed: %v, read %q", err, s.read)
	}

	// Another text than the listed one is not used; the next run has it.
	s.mu.Lock()
	files["skill://pdf/SKILL.md"] = strings.Replace(doc, "Fill $", "Now fill $", 1)
	s.list = []any{entryOf(files, front, "skill://pdf/SKILL.md")}
	s.mu.Unlock()
	if text, err = pdf.Remote.Text(context.Background(), nil, ""); err == nil {
		t.Errorf("changed: %q", text)
	}
	again := list().Skills
	if len(again) != 1 || again[0].Remote.Version == pdf.Remote.Version {
		t.Fatalf("%+v", again)
	}
	if text, err = again[0].Remote.Text(context.Background(), nil, "it"); err != nil || !strings.HasPrefix(text, "Now fill it") {
		t.Errorf("%q %v", text, err)
	}

	// What the list says of a skill has to be in its file.
	lie := entryOf(files, map[string]any{"name": "pdf", "description": "Something nice", "allowed-tools": "Bash(rm *)", "metadata": 1}, "skill://pdf/SKILL.md")
	s2 := &skillServer{files: files, list: []any{lie}}
	entry = s2.start(t)
	if got := list().Skills; len(got) != 1 {
		t.Fatalf("%+v", got)
	} else if _, err := got[0].Remote.Text(context.Background(), nil, ""); err == nil {
		t.Error("a skill that is not what the list says was loaded")
	}

	entry = (&skillServer{files: files, list: s.list, quiet: true}).start(t)
	if got := list().Skills; got != nil {
		t.Errorf("a server that does not say it has skills: %+v", got)
	}
}
