package webui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestStandIn is no test: with WEBUI_STANDIN=127.0.0.1:PORT it serves the page
// beside a stand-in for the server of docs/web.md, for testdata/walk.mjs, until
// it is stopped. WEBUI_DIST=FOLDER takes the files from there.
func TestStandIn(t *testing.T) {
	addr := os.Getenv("WEBUI_STANDIN")
	if addr == "" {
		t.Skip("WEBUI_STANDIN is not set")
	}
	s := newStandIn()
	page := Handler()
	if dir := os.Getenv("WEBUI_DIST"); dir != "" {
		page = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler(os.DirFS(dir)).ServeHTTP(w, r) })
	}
	mux := http.NewServeMux()
	mux.Handle("/", page)
	mux.HandleFunc("/web/", s.serve)
	mux.HandleFunc("/v1/", s.serve)
	mux.HandleFunc("POST /standin/{act}", s.act)
	t.Fatal((&http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
}

type obj = map[string]any

// standIn holds what docs/web.md says that a browser gets, no more.
type standIn struct {
	mu       sync.Mutex
	change   *sync.Cond
	key      string
	attempt  string // whose answer the key was
	mode     string // "" or an error for all reads: "broken"
	cut      int    // counts the times that all streams were cut
	begun    time.Time
	sessions []obj
	tasks    []obj
	entries  map[string][]obj
	asks     []obj
	events   map[string][]obj
	notices  []obj
	sent     map[string]obj // by message id
	log      []obj          // what the page wrote
}

const hostile = `<img src=x onerror="document.title='owned'"><script>document.title='owned'</script>`

func newStandIn() *standIn {
	s := &standIn{entries: map[string][]obj{}, events: map[string][]obj{}, sent: map[string]obj{}, begun: time.Now()}
	s.change = sync.NewCond(&s.mu)
	add := func(id, title, input, dir, state string, ago time.Duration) {
		at := s.begun.Add(-ago).UTC().Format(time.RFC3339Nano)
		s.sessions = append(s.sessions, obj{"session_id": id, "title": title, "branch": "main", "model": "standin-1", "status": "active", "created_at": at, "updated_at": at})
		task := obj{"task_id": "tsk_" + id, "session_id": id, "state": state, "input": input, "created_at": at, "started_at": at, "metadata": obj{"project_dir": dir}}
		if state == "COMPLETED" || state == "FAILED" || state == "CANCELLED" {
			task["finished_at"] = at
		}
		if state == "FAILED" {
			task["error"] = "The provider refused the request (HTTP 401). Check the key."
		}
		s.tasks = append(s.tasks, task)
		s.entries[id] = []obj{{"role": "user", "content": input, "task_id": "tsk_" + id, "timestamp": at}}
	}
	add("ses_retry", "Retry logic for the upload client", "Uploads fail on a bad connection. Add a retry with backoff.", "/home/me/projects/uploader", "RUNNING", 3*time.Minute)
	add("ses_plan", "", "Which database fits our metrics?", "/home/me/projects/metrics", "WAITING_FOR_APPROVAL", 9*time.Minute)
	add("ses_done", "Release notes for 2.4", "Write the release notes for 2.4.", "/home/me/projects/website", "COMPLETED", 2*time.Hour)
	add("ses_hostile", hostile+" \u202egnp.exe", hostile, "/tmp/"+hostile, "COMPLETED", 3*time.Hour)
	add("ses_failed", "Nightly build is red", "Find out why the nightly build is red.", "/home/me/projects/ci", "FAILED", 26*time.Hour)
	add("ses_long", "Move the store to generics", "Move the store to generics.", "/home/me/projects/store", "COMPLETED", 50*time.Hour)

	at := s.begun.Add(-2 * time.Hour).UTC().Format(time.RFC3339Nano)
	s.entries["ses_done"] = append(s.entries["ses_done"],
		obj{"role": "assistant", "content": "I look at what changed since 2.3 first.", "timestamp": at, "tool_calls": []obj{
			{"id": "d1", "name": "bash", "arguments": `{"command":"git log --oneline v2.3..HEAD | head -40"}`},
			{"id": "d2", "name": "bash", "arguments": `{"command":"cat docs/changes.md"}`},
			{"id": "d3", "name": "bash", "arguments": `{"command":"make docs-check"}`}}},
		obj{"role": "tool", "name": "bash", "tool_call_id": "d1", "timestamp": at, "content": `{"stdout":"a81f0c2 Search in the archive\n77c1e09 Faster start\n0b2d9aa Fix: time zones in exports\n","exit_code":0}`},
		obj{"role": "tool", "name": "bash", "tool_call_id": "d2", "timestamp": at, "content": `{"stdout":"# Changes\n","exit_code":0}`},
		obj{"role": "tool", "name": "bash", "tool_call_id": "d3", "timestamp": at, "content": `{"stdout":"","stderr":"docs/changes.md: no entry for 0b2d9aa\n","exit_code":2}`},
		obj{"role": "assistant", "timestamp": at, "content": "## Release 2.4\n\nThe archive can be **searched**, and the program starts in half the time.\n\n| Part | Before | Now |\n| --- | ---: | ---: |\n| Start | 420 ms | 210 ms |\n| Export | 3.1 s | 2.9 s |\n\n1. Search in the archive, with `find:` and `from:`\n2. Exports use the time zone of the reader\n   - old files stay as they are\n\n```sh\nbrew upgrade example\nexample --version   # 2.4.0\n```\n\nThe full list is in [the changes](https://example.com/changes/2.4). One entry was missing, for `0b2d9aa`; I added it."})
	s.entries["ses_hostile"] = append(s.entries["ses_hostile"],
		obj{"role": "assistant", "timestamp": at, "content": hostile + "\n\n# " + hostile + "\n\n[Sign in again](javascript:alert(1)) or [https://bank.example](https://evil.example/login)\n\n![](https://evil.example/seen.png)\n\n```\n" + hostile + "\n```", "tool_calls": []obj{
			{"id": "h1", "name": "bash", "arguments": `{"command":"echo ` + "\u202e" + `cod.exe; echo ok` + "\u200b" + `"}`}}},
		obj{"role": "tool", "name": "bash", "tool_call_id": "h1", "timestamp": at, "content": string(must(json.Marshal(obj{"stdout": hostile + "\n\x1b[31mred\x1b[0m \x1b]0;owned\x07", "exit_code": 0})))},
		obj{"role": "user", "timestamp": at, "notices": []obj{{"text": hostile, "state": "completed", "detail": hostile}}})
	for i := range 2500 {
		id := fmt.Sprint("l", i)
		s.entries["ses_long"] = append(s.entries["ses_long"],
			obj{"role": "assistant", "timestamp": at, "content": fmt.Sprintf("Step %d: the type of `Get` in part %d is changed, and its callers with it.", i+1, i%40), "tool_calls": []obj{{"id": id, "name": "bash", "arguments": fmt.Sprintf(`{"command":"go build ./part%d"}`, i%40)}}},
			obj{"role": "tool", "name": "bash", "tool_call_id": id, "timestamp": at, "content": `{"stdout":"ok\n","exit_code":0}`})
	}
	s.asks = []obj{{"approval_id": "apr_db", "task_id": "tsk_ses_plan", "session_id": "ses_plan", "state": "pending", "kind": "question", "requested_at": at, "questions": []obj{
		{"question": "Which database shall I use?", "header": "Database", "multiSelect": false, "options": []obj{{"label": "PostgreSQL", "description": "You run it already"}, {"label": "ClickHouse", "description": "Faster for wide scans, one more service"}}},
		{"question": "What has to be kept?", "header": "Keep", "multiSelect": true, "options": []obj{{"label": "Raw events", "description": "90 days", "selected": true}, {"label": "Daily sums", "description": "For ever"}}}}}}
	s.say("ses_retry", "turn.start", obj{"turn": 1})
	s.say("ses_retry", "model.delta", obj{"turn": 1, "text": "The client gives up at the first error. I look at how it sends.\n"})
	s.say("ses_retry", "tool.start", obj{"tool_call_id": "r1", "tool": "bash", "arguments": `{"command":"grep -rn \"client.Do\" internal/upload"}`, "command": `grep -rn "client.Do" internal/upload`})
	s.say("ses_retry", "tool.end", obj{"tool_call_id": "r1", "tool": "bash", "summary": "internal/upload/send.go:41: res, err := client.Do(req)", "output": []string{}, "is_error": false})
	s.say("ses_retry", "todo.updated", obj{"todos": []obj{{"content": "Find where requests are sent", "status": "completed"}, {"content": "Add a retry with backoff", "status": "in_progress"}, {"content": "Test a broken connection", "status": "pending"}}})
	return s
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func (s *standIn) find(list []obj, name, id string) obj {
	for _, o := range list {
		if o[name] == id {
			return o
		}
	}
	return nil
}

// say appends an event to the newest task of a session.
func (s *standIn) say(session, kind string, data obj) {
	var task obj
	for _, t := range s.tasks {
		if t["session_id"] == session {
			task = t
		}
	}
	id := task["task_id"].(string)
	seq := len(s.events[id]) + 1
	s.events[id] = append(s.events[id], obj{"event_id": fmt.Sprintf("evt_%d", seq), "task_id": id, "seq": seq, "type": kind, "data": data, "at": now()})
	state := map[string]string{"task.completed": "COMPLETED", "task.failed": "FAILED", "task.cancelled": "CANCELLED", "question.asked": "WAITING_FOR_APPROVAL", "question.answered": "RUNNING"}[kind]
	if state != "" {
		task["state"] = state
		if strings.HasPrefix(kind, "task.") {
			task["finished_at"] = now()
		}
		s.notices = append(s.notices, obj{"type": "task.changed", "task_id": id, "session_id": session, "state": state, "at": now()})
	}
	s.change.Broadcast()
}

func (s *standIn) fail(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, obj{"error": obj{"code": code, "message": message}})
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *standIn) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body := obj{}
	if r.Method == http.MethodPost {
		want := "application/json"
		if r.URL.Path == "/web/pictures" {
			want = "application/octet-stream"
		}
		if r.Header.Get("Content-Type") != want || r.Header.Get("Origin") != "http://"+r.Host {
			s.fail(w, http.StatusForbidden, "wrong_origin", "This request is not from this page.")
			return
		}
		if want == "application/json" {
			_ = json.NewDecoder(r.Body).Decode(&body)
		} else {
			data, _ := io.ReadAll(r.Body)
			body["bytes"], body["type"] = len(data), http.DetectContentType(data)
		}
		s.log = append(s.log, obj{"path": r.URL.Path, "body": body})
	}
	if r.URL.Path == "/web/sign-in" {
		if body["code"] != "standin-code" || r.Header.Get("X-OnlyBash-Web") != "1" {
			s.fail(w, http.StatusUnauthorized, "bad_code", "This address does not work any more. Run onlybash web link for a new one.")
			return
		}
		if attempt, _ := body["attempt"].(string); attempt == "" || attempt != s.attempt {
			s.key, s.attempt = fmt.Sprint("key-", time.Now().UnixNano()), attempt // the same try gets the same answer
		}
		reply(w, 200, obj{"key": s.key, "device": "Browser"})
		return
	}
	if s.key == "" || r.Header.Get("X-OnlyBash-Web") != s.key {
		s.fail(w, http.StatusUnauthorized, "signed_out", "You are signed out.")
		return
	}
	if s.mode == "broken" {
		s.fail(w, http.StatusBadGateway, "daemon_unreachable", "The OnlyBash daemon does not answer. Run onlybash status on the computer.")
		return
	}
	q := r.URL.Query()
	part := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	id := ""
	if len(part) > 2 {
		id = part[2]
	}
	switch route := r.Method + " " + strings.Replace(r.URL.Path, id, "ID", min(1, len(id))); route {
	case "GET /web/me":
		reply(w, 200, obj{"device": "Browser", "version": "stand-in", "new_conversations": true})
	case "POST /web/sign-out":
		s.key = ""
		s.cut++
		s.change.Broadcast()
		w.WriteHeader(http.StatusNoContent)
	case "GET /v1/sessions":
		reply(w, 200, obj{"sessions": s.sessions})
	case "GET /v1/sessions/ID":
		if o := s.find(s.sessions, "session_id", id); o != nil {
			reply(w, 200, o)
			return
		}
		s.fail(w, 404, "not_found", "There is no such conversation.")
	case "GET /v1/sessions/ID/transcript":
		all := s.entries[id]
		from, to := max(0, len(all)-50), len(all)
		if n, err := strconv.Atoi(q.Get("tail")); err == nil {
			from = max(0, len(all)-min(n, 200))
		}
		if n, err := strconv.Atoi(q.Get("offset")); err == nil {
			limit, _ := strconv.Atoi(q.Get("limit"))
			from, to = min(n, len(all)), min(n+min(limit, 200), len(all))
		}
		reply(w, 200, obj{"entries": all[from:to], "total": len(all), "offset": from})
	case "GET /web/sessions/ID/changes":
		if id == "ses_retry" { // a turn runs in it
			reply(w, 200, obj{"files": []obj{{"path": "internal/upload/send.go", "added": 18, "removed": 2}}, "behind": true})
			return
		}
		if id != "ses_done" {
			reply(w, 200, obj{"files": []obj{}, "reason": map[bool]string{true: "no turn of this conversation has a snapshot yet"}[id == "ses_failed"]})
			return
		}
		files := []obj{{"path": ".env.local", "state": "new", "added": 0, "removed": 0, "secret": true},
			{"path": "docs/changes.md", "added": 3, "removed": 1}, {"path": "docs/shot.png", "state": "new, binary", "added": 0, "removed": 0, "bytes": 48213},
			{"path": "src/" + hostile + "\u202egnp.exe", "was": "src/" + hostile, "state": "renamed", "added": 1, "removed": 1}}
		if !q.Has("path") {
			reply(w, 200, obj{"files": files})
			return
		}
		if o := s.find(files, "path", q.Get("path")); o != nil {
			o["lines"] = []string{"@@ -1,4 +1,6 @@ # Changes", " ", "-## Next", "+## 2.4", "+", "+* The archive can be searched, with `find:` and `from:`, and exports use the time zone of the reader", " ## 2.3", "+" + hostile}
			o["cut"] = q.Get("path") != "docs/changes.md"
			reply(w, 200, o)
			return
		}
		s.fail(w, 404, "not_found", "The conversation did not change this file, or the change was taken back.")
	case "GET /v1/tasks":
		out := []obj{}
		for _, t := range slices.Backward(s.tasks) {
			if q.Get("session_id") == "" || t["session_id"] == q.Get("session_id") {
				out = append(out, t)
			}
		}
		slices.SortStableFunc(out, func(a, b obj) int {
			return strings.Compare(b["created_at"].(string), a["created_at"].(string))
		})
		reply(w, 200, obj{"tasks": out})
	case "GET /v1/tasks/ID":
		reply(w, 200, s.find(s.tasks, "task_id", id))
	case "GET /v1/approvals":
		reply(w, 200, obj{"approvals": s.asks})
	case "GET /web/folders":
		reply(w, 200, obj{"folders": []obj{
			{"like": "ses_done", "folder": "/home/you/website", "mode": "manual"},
			{"like": "ses_retry", "folder": "/home/you/a-folder-with-a-name-that-is-long/uploader", "mode": "plan", "left": []string{"--disallowedTools", "--settings"}}}})
	case "POST /web/conversations":
		if body["text"] == "too often" {
			s.fail(w, 409, "conflict", "This did not begin.")
			return
		}
		reply(w, 202, obj{"task_id": "tsk_done", "session_id": body["like"], "queued": false})
	case "POST /web/pictures":
		reply(w, 201, obj{"name": fmt.Sprintf("picture-%d", len(s.log))})
	case "POST /web/sessions/ID/send":
		message := body["id"].(string)
		if s.sent[message] == nil {
			s.sent[message] = s.take(id, message, body["text"].(string))
		}
		reply(w, 202, s.sent[message])
	case "POST /v1/tasks/ID/cancel":
		s.say(s.find(s.tasks, "task_id", id)["session_id"].(string), "task.cancelled", obj{})
		reply(w, 200, obj{})
	case "POST /v1/approvals/ID/hold":
		w.WriteHeader(http.StatusNoContent)
	case "POST /v1/approvals/ID/answer", "POST /v1/approvals/ID/decision":
		ask := s.find(s.asks, "approval_id", id)
		if ask == nil {
			s.fail(w, 409, "conflict", "This was answered already.")
			return
		}
		for _, o := range ask["questions"].([]obj)[0]["options"].([]obj) {
			answers, _ := body["answers"].(map[string]any)
			if o["confirm"] != nil && answers[ask["questions"].([]obj)[0]["question"].(string)] == o["label"] && body["confirmed"] != true {
				s.fail(w, 409, "confirm_required", "This needs a second yes.")
				return
			}
		}
		s.answered(id)
		reply(w, 200, obj{})
	case "GET /v1/events/ID":
		s.stream(w, r, func(at int) (string, bool) {
			if at >= len(s.notices) {
				return "", false
			}
			return "data: " + string(must(json.Marshal(s.notices[at]))) + "\n\n", false
		}, len(s.notices))
	case "GET /v1/tasks/ID/events/stream":
		from, _ := strconv.Atoi(r.Header.Get("Last-Event-ID"))
		s.stream(w, r, func(at int) (string, bool) {
			if at >= len(s.events[id]) {
				return "", false
			}
			e := s.events[id][at]
			return fmt.Sprintf("id: %d\ndata: %s\n\n", e["seq"], must(json.Marshal(e))), slices.Contains([]string{"task.completed", "task.failed", "task.cancelled"}, e["type"].(string))
		}, from)
	default:
		if s.everyday(w, route, id, body) {
			return
		}
		s.fail(w, http.StatusForbidden, "not_allowed", "A browser may not do this: "+route)
	}
}

// take is a message: the running turn gets it, or a turn begins.
func (s *standIn) take(session, message, text string) obj {
	for _, t := range s.tasks {
		if t["session_id"] == session && (t["state"] == "RUNNING" || t["state"] == "WAITING_FOR_APPROVAL") {
			return obj{"task_id": t["task_id"], "queued": true}
		}
	}
	id := fmt.Sprintf("tsk_%d", len(s.tasks))
	s.tasks = append(s.tasks, obj{"task_id": id, "session_id": session, "state": "RUNNING", "input": text, "created_at": now(), "started_at": now(), "metadata": s.find(s.tasks, "session_id", session)["metadata"]})
	s.notices = append(s.notices, obj{"type": "task.changed", "task_id": id, "session_id": session, "state": "RUNNING"})
	s.say(session, "turn.start", obj{"turn": 1})
	return obj{"task_id": id, "queued": false}
}

func (s *standIn) answered(id string) {
	ask := s.find(s.asks, "approval_id", id)
	s.asks = slices.DeleteFunc(s.asks, func(o obj) bool { return o["approval_id"] == id })
	s.say(ask["session_id"].(string), "question.answered", obj{"approval_id": id})
}

// stream writes what next gives, from the entry at on, until the page goes.
func (s *standIn) stream(w http.ResponseWriter, r *http.Request, next func(int) (string, bool), at int) {
	cut := s.cut
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-r.Context().Done():
			case <-stop:
				return
			case <-time.After(10 * time.Second):
			}
			s.change.Broadcast()
			if r.Context().Err() != nil {
				return
			}
		}
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	flush := http.NewResponseController(w)
	_, _ = fmt.Fprint(w, "retry: 1000\n\n")
	_ = flush.Flush()
	for r.Context().Err() == nil && s.cut == cut {
		frame, last := next(at)
		if frame == "" {
			s.change.Wait()
			_, _ = fmt.Fprint(w, ": ping\n\n")
		} else {
			at++
			_, _ = fmt.Fprint(w, frame)
		}
		_ = flush.Flush()
		if last {
			return
		}
	}
}

// act is how the walk moves things on.
func (s *standIn) act(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var a struct {
		Session, Kind, ID string
		Data              obj
	}
	_ = json.NewDecoder(r.Body).Decode(&a)
	switch r.PathValue("act") {
	case "event":
		s.say(a.Session, a.Kind, a.Data)
	case "ask":
		a.Data["requested_at"] = now()
		if qs, ok := a.Data["questions"].([]any); ok { // as the code above has them
			out := []obj{}
			for _, q := range qs {
				q := q.(map[string]any)
				options := []obj{}
				for _, o := range q["options"].([]any) {
					options = append(options, o.(map[string]any))
				}
				q["options"] = options
				out = append(out, q)
			}
			a.Data["questions"] = out
		}
		s.asks = append(s.asks, a.Data)
		s.say(a.Data["session_id"].(string), "question.asked", obj{"approval_id": a.Data["approval_id"]})
	case "answered":
		s.answered(a.ID)
	case "mode":
		s.mode = a.Kind
	case "cut":
		s.cut++
		s.change.Broadcast()
	case "revoke":
		s.key = ""
		s.cut++
		s.change.Broadcast()
	case "empty":
		s.sessions, s.tasks, s.asks = []obj{}, []obj{}, []obj{}
	case "log":
	}
	reply(w, 200, s.log)
}
