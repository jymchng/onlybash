package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/pullrequest"
	"github.com/jymchng/onlybash/internal/server"
	"github.com/jymchng/onlybash/internal/store"
)

// Card #138: deleting and resuming with a large store.

// fillHistory creates sessions conversations as a daemon keeps them: an
// automatic agent each, no workspace on the record, 5 tasks (the fourth is a
// subagent's) with 3 events each, in one of projects folders below root; one
// in ten has a name ("name <i>").
func fillHistory(tb testing.TB, st store.Store, root string, sessions, projects int) {
	tb.Helper()
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	one := func(i int) error {
		id, at := fmt.Sprintf("ses_%d", i), base.Add(time.Duration(i)*10*time.Minute)
		agent := &core.Agent{ID: fmt.Sprintf("agt_%d", i), Name: fmt.Sprintf("agent-%d", i), CreatedAt: at,
			SystemPrompt: strings.Repeat("You are helpful. ", 20), Labels: map[string]string{"auto": "true", "created_by": id}}
		if err := st.CreateAgent(ctx, agent); err != nil {
			return err
		}
		sess := &core.Session{ID: id, AgentID: agent.ID, MachineID: "m1", Status: core.SessionOffline, CreatedAt: at, MemoryRef: strings.Repeat("m", 300)}
		if i%10 == 0 {
			sess.Title = fmt.Sprintf("name %d", i)
		}
		if err := st.CreateSession(ctx, sess); err != nil {
			return err
		}
		var events []*core.Event
		for j := 1; j <= 5; j++ {
			t := &core.Task{ID: fmt.Sprintf("tsk_%d_%d", i, j), AgentID: agent.ID, SessionID: id, State: core.TaskCompleted, CreatedAt: at.Add(time.Duration(j) * time.Minute),
				Input: strings.Repeat("fix the bug ", 20), Result: strings.Repeat("done, all green ", 40),
				Metadata: map[string]string{"project_dir": filepath.Join(root, fmt.Sprintf("p%d", i%projects))}}
			if j == 4 {
				t.ParentTaskID = fmt.Sprintf("tsk_%d_3", i)
			}
			if err := st.CreateTask(ctx, t); err != nil {
				return err
			}
			for k := 0; k < 3; k++ {
				events = append(events, &core.Event{TaskID: t.ID, SessionID: id, Type: "tool.start", At: t.CreatedAt, Data: map[string]any{"text": "chunk of text"}})
			}
		}
		return st.(store.EventBatchStore).AppendEvents(ctx, events)
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := int(next.Add(1)); i <= sessions; i = int(next.Add(1)) {
				if err := one(i); err != nil {
					tb.Errorf("fill: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// scaleServer serves cfg's store and counts the bytes of its answers.
func scaleServer(tb testing.TB, dburl, state string) (*server.Server, *client.Client, *atomic.Int64) {
	tb.Helper()
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "m1", DataDir: filepath.Join(tb.TempDir(), "data"), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1", DBURL: dburl}
	s, err := server.New(context.Background(), cfg, server.Options{Version: "test", Provider: model.NewScript(), StatePath: state})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = s.Close() })
	sent := new(atomic.Int64)
	h := s.Handler()
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(&countingWriter{w, sent}, r)
	}))
	tb.Cleanup(hs.Close)
	return s, client.New(hs.URL), sent
}

type countingWriter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (w *countingWriter) Write(b []byte) (int, error) {
	w.n.Add(int64(len(b)))
	return w.ResponseWriter.Write(b)
}

// BenchmarkLargeStore deletes a session, continues the newest conversation of
// a folder and resumes one by name, with 20,000 sessions and 100,000 tasks in
// the file store of the per-user daemon and, when ONLYBASH_TEST_DB_URL names a
// throwaway database, in Postgres. sent-B is the size of the answers; rows-read
// counts the rows Postgres read for one operation.
//
//	go test ./cmd/onlybash -run '^$' -bench LargeStore -benchtime 5x
func BenchmarkLargeStore(b *testing.B) {
	const sessions, projects = 20_000, 200
	for _, kind := range []string{"file", "postgres"} {
		b.Run(kind, func(b *testing.B) {
			var dsn, schema, state string
			var admin *sql.DB
			if kind == "file" {
				state = filepath.Join(b.TempDir(), "state.json")
			} else {
				if dsn = os.Getenv("ONLYBASH_TEST_DB_URL"); dsn == "" {
					b.Skip("ONLYBASH_TEST_DB_URL not set")
				}
				var err error
				if admin, err = sql.Open("postgres", dsn); err != nil {
					b.Fatal(err)
				}
				defer admin.Close()
				schema = "onlybash_test_" + core.NewID("")
				if _, err := admin.Exec(`CREATE SCHEMA ` + schema); err != nil {
					b.Fatal(err)
				}
				defer admin.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
				dsn += "&search_path=" + schema
			}
			if kind == "file" { // before the server opens it: no autosave runs meanwhile
				m, err := store.OpenMemoryFile(state)
				if err != nil {
					b.Fatal(err)
				}
				fillHistory(b, m, "/home/dev", sessions, projects)
				if err := m.Close(); err != nil {
					b.Fatal(err)
				}
			}
			srv, c, sent := scaleServer(b, dsn, state)
			if kind == "postgres" {
				fillHistory(b, srv.Store, "/home/dev", sessions, projects)
			}
			if admin != nil {
				if _, err := admin.Exec(`VACUUM ANALYZE`); err != nil {
					b.Fatal(err)
				}
			}
			save := func() {
				if m, ok := srv.Store.(*store.Memory); ok {
					if err := m.Save(); err != nil {
						b.Fatal(err)
					}
				}
			}
			save()
			rowsRead := func() (n float64) {
				if admin == nil {
					return 0
				}
				time.Sleep(11 * time.Second) // an idle connection reports its counters after 10 s
				if err := admin.QueryRow(`SELECT sum(seq_tup_read + COALESCE(idx_tup_fetch, 0)) FROM pg_stat_user_tables WHERE schemaname = $1`, schema).Scan(&n); err != nil {
					b.Fatal(err)
				}
				return n
			}
			ctx := context.Background()
			gone := 0
			resume := func(latest bool, want string, args ...string) error {
				s, _, _, err := selectConversation(ctx, c, "/home/dev/p7", latest, false, args, io.Discard)
				if err == nil && (s == nil || s.ID != want) {
					return fmt.Errorf("resumed %v, want %s", s, want)
				}
				return err
			}
			for _, op := range []struct {
				name string
				run  func() error
			}{
				{"continue", func() error { return resume(true, "ses_19807") }},
				// Folder p7 has no names of tens: this one is given below.
				{"resume_name", func() error { return resume(false, "ses_207", "The Parser") }},
				{"delete", func() error {
					gone++
					return c.DeleteSession(ctx, fmt.Sprintf("ses_%d", gone*13))
				}},
				{"delete_and_save", func() error {
					gone++
					err := c.DeleteSession(ctx, fmt.Sprintf("ses_%d", gone*13))
					save()
					return err
				}},
			} {
				if op.name == "delete_and_save" && admin != nil {
					continue
				}
				if op.name == "resume_name" {
					if err := c.RenameSession(ctx, "ses_207", "the parser"); err != nil {
						b.Fatal(err)
					}
				}
				before, bytes := rowsRead(), sent.Load()
				if err := op.run(); err != nil {
					b.Fatalf("%s: %v", op.name, err)
				}
				bytes = sent.Load() - bytes
				read := rowsRead() - before
				b.Run(op.name, func(b *testing.B) {
					for i := 0; i < b.N; i++ {
						if err := op.run(); err != nil {
							b.Fatal(err)
						}
					}
					b.ReportMetric(float64(bytes), "sent-B")
					if admin != nil {
						b.ReportMetric(read, "rows-read")
					}
				})
			}
		})
	}
}

// TestResumeReadsOneFolder: --continue and --resume fetch the conversations
// of their folder, not the store, and the picker still finds an old one.
func TestResumeReadsOneFolder(t *testing.T) {
	srv, _, _ := scaleServer(t, "", "")
	root := t.TempDir()
	fillHistory(t, srv.Store, root, 200, 20) // 10 conversations a folder, 5 tasks each
	ctx := context.Background()
	ws := filepath.Join(root, "p7")
	task := func(id, session, dir string, day int, extra map[string]string) {
		t.Helper()
		md := map[string]string{"project_dir": dir}
		for k, v := range extra {
			md[k] = v
		}
		if err := srv.Store.CreateTask(ctx, &core.Task{ID: id, SessionID: session, State: core.TaskCompleted, Input: id, Metadata: md,
			CreatedAt: time.Date(2027, 1, day, 0, 0, 0, 0, time.UTC)}); err != nil {
			t.Fatal(err)
		}
	}
	// Newer tasks that are not this folder's conversations: one in a folder
	// below of a session listed here, and one that kept no session.
	task("tsk_below", "ses_27", filepath.Join(ws, "sub"), 1, nil)
	for i := 0; i < 30; i++ {
		task(fmt.Sprintf("tsk_unkept_%d", i), "ses_47", ws, 2, map[string]string{"no_session_persistence": "true"})
	}
	h := srv.Handler()
	var tasks, sessions int
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		var body struct{ Tasks, Sessions []json.RawMessage }
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		tasks, sessions = tasks+len(body.Tasks), sessions+len(body.Sessions)
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}))
	defer hs.Close()
	c := client.New(hs.URL)

	s, _, _, err := selectConversation(ctx, c, ws, true, false, nil, io.Discard)
	if err != nil || s.ID != "ses_187" {
		t.Fatalf("--continue took %v (%v), want ses_187", s, err)
	}
	if tasks > 20 || sessions != 0 {
		t.Errorf("--continue read %d tasks and %d sessions, want one page of 20 tasks", tasks, sessions)
	}

	// It skips an archived one until a message brings it back (card #432).
	if err := c.Archive(ctx, "ses_187", true); err != nil {
		t.Fatal(err)
	}
	if s, _, _, err = selectConversation(ctx, c, ws, true, false, nil, io.Discard); err != nil || s.ID == "ses_187" {
		t.Fatalf("--continue took the archived %v (%v)", s, err)
	}
	if s, _, _, err = selectConversation(ctx, c, ws, false, false, []string{"ses_187"}, io.Discard); err != nil || !s.Archived {
		t.Fatalf("--resume ID of an archived one: %v (%v)", s, err)
	}
	if err := c.Archive(ctx, "ses_187", false); err != nil {
		t.Fatal(err)
	}

	if err := c.RenameSession(ctx, "ses_7", "The oldest one"); err != nil {
		t.Fatal(err)
	}
	tasks, sessions = 0, 0
	s, _, _, err = selectConversation(ctx, c, ws, false, false, []string{"the oldest ONE"}, io.Discard)
	if err != nil || s.ID != "ses_7" {
		t.Fatalf("--resume by name took %v (%v), want ses_7", s, err)
	}
	if tasks != 10 || sessions != 21 { // 20 named by fillHistory
		t.Errorf("--resume read %d tasks and %d sessions, want the folder's 10 conversations and the 21 named sessions", tasks, sessions)
	}

	// With -p there is nobody to pick one (card #391).
	for query, want := range map[string]string{"not there": `no conversation in ` + ws + ` has the title "not there"`, "": "with -p, --resume needs"} {
		var args []string
		if query != "" {
			args = []string{query}
		}
		if _, _, _, err := selectConversation(ctx, c, ws, false, true, args, io.Discard); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("-p --resume %q: %v", query, err)
		}
	}

	// --from-pr has only the conversations of that pull request.
	stored, err := srv.Store.GetSession(ctx, "ses_27")
	if err != nil {
		t.Fatal(err)
	}
	stored.PullRequests = []string{"https://github.com/o/r/pull/3", "https://github.com/o/r/pull/12"}
	if err := srv.Store.UpdateSession(ctx, stored, stored.Version); err != nil {
		t.Fatal(err)
	}
	all, _, err := c.Conversations(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{"12": 1, "#3": 1, "https://github.com/o/r/pull/12/files": 1, "1": 0, "https://github.com/o/other/pull/12": 0} {
		pr, ok := pullrequest.Parse(query)
		got, err := pullRequestRows(ctx, c, conversationTasks(all, func(dir string) bool { return dir == ws }), &pr)
		if err != nil || !ok || len(got) != want || want == 1 && got[0].SessionID != "ses_27" {
			t.Errorf("--from-pr %s lists %v (%v)", query, got, err)
		}
	}
	none := pullrequest.Ref{Number: 99}
	if _, _, _, err := pickConversation(ctx, c, ws, false, false, nil, &none, io.Discard); err == nil || !strings.Contains(err.Error(), "#99") {
		t.Errorf("--from-pr 99: %v", err)
	}

	rows, titles, err := c.Conversations(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	p := &conversationPicker{rows: conversationTasks(rows, func(dir string) bool { return dir == ws }), titles: titles}
	if len(p.filtered()) != 10 {
		t.Fatalf("the picker lists %d conversations, want 10", len(p.filtered()))
	}
	for query, want := range map[string]string{"oldest": "ses_7", "ses_27": "ses_27", "ses_47": "ses_47"} {
		p.query = query
		if got := p.filtered(); len(got) != 1 || got[0].SessionID != want {
			t.Errorf("searching %q found %v, want %s", query, got, want)
		}
	}
}
