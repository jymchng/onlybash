//go:build load && linux

package turns

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// spans are the times one turn spent at the model.
type spans struct {
	asked, firstText time.Time     // the first request; the first text of the last answer
	done             time.Time     // the last byte of the last answer
	busy             time.Duration // all requests, from arrival to the last byte
}

// standin is a model that streams an answer of chunks pieces, one each every.
// It speaks the chat-completions API over TLS, as a real one: a connection
// that is not used again costs a handshake.
type standin struct {
	*httptest.Server
	chunks int
	every  time.Duration
	hold   atomic.Pointer[chan struct{}] // when set, answers stop half way until it closes

	conns, requests, lists atomic.Int64
	progress               atomic.Int64 // requests, pieces of answers and ended turns; see guard
	open, held             atomic.Int64

	noise *noise              // of TestFair
	calls int                 // commands that a turn runs before its answer; 0: one, if its name says tool
	print int                 // bytes each of them prints
	other string              // the command, in place of one that prints; as it is inside JSON inside JSON
	heard func(result string) // what a command said

	mu    sync.Mutex
	turns map[string]*spans
}

const mark = "load-turn-"

func newStandin(t *testing.T, http2 bool, chunks int, every time.Duration) *standin {
	m := &standin{chunks: chunks, every: every, turns: map[string]*spans{}}
	m.Server = httptest.NewUnstartedServer(m)
	m.EnableHTTP2 = http2
	m.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		switch s {
		case http.StateNew:
			m.conns.Add(1)
			m.open.Add(1)
		case http.StateClosed, http.StateHijacked:
			m.open.Add(-1)
		}
	}
	m.StartTLS()
	t.Cleanup(m.Close)
	return m
}

// take is what the model saw of a turn.
func (m *standin) take(id string) (spans, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.turns[id]
	if s == nil {
		return spans{}, false
	}
	delete(m.turns, id)
	return *s, true
}

func (m *standin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	arrived := time.Now()
	if r.Method == http.MethodGet {
		m.lists.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"object":"list","data":[{"id":"standin-1","object":"model"}]}`)
		return
	}
	m.requests.Add(1)
	m.progress.Add(1)
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if m.noise != nil && m.crowd(w, r, string(req.Messages[len(req.Messages)-1].Content), req.Messages[len(req.Messages)-1].Role) {
		return
	}
	id := ""
	for i := len(req.Messages) - 1; i >= 0 && id == ""; i-- {
		c := string(req.Messages[i].Content)
		if at := strings.LastIndex(c, mark); req.Messages[i].Role == "user" && at >= 0 {
			id = c[at : at+strings.IndexFunc(c[at:], func(r rune) bool { return r != '-' && (r < '0' || r > '9') && (r < 'a' || r > 'z') })]
		}
	}
	wantsTool := strings.HasPrefix(id, mark+"tool") && req.Messages[len(req.Messages)-1].Role == "user"
	command := "echo hello"
	if m.calls > 0 {
		ran := 0
		for i := len(req.Messages) - 1; i >= 0 && !strings.Contains(string(req.Messages[i].Content), mark); i-- {
			if req.Messages[i].Role == "tool" {
				ran++
			}
		}
		wantsTool = ran < m.calls
		command = fmt.Sprintf("yes word | head -c %d; echo %d", m.print, ran)
		if m.other != "" {
			command = m.other
		}
		if last := req.Messages[len(req.Messages)-1]; m.heard != nil && last.Role == "tool" {
			m.heard(string(last.Content))
		}
	}

	w.Header().Set("Content-Type", "text/event-stream")
	flush := http.NewResponseController(w)
	send := func(delta, finish string) {
		fmt.Fprintf(w, `data: {"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[{"index":0,"delta":%s,"finish_reason":%s}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}}`+"\n\n", delta, finish)
		_ = flush.Flush()
		m.progress.Add(1)
	}
	var first time.Time
	if wantsTool {
		// The first of two requests: a command, at the same pace.
		time.Sleep(m.every)
		send(`{"tool_calls":[{"index":0,"id":"c`+fmt.Sprint(m.requests.Load())+`","type":"function","function":{"name":"bash","arguments":"{\"command\":\"`+command+`\"}"}}]}`, "null")
		send(`{}`, `"tool_calls"`)
	} else {
		for i := range m.chunks {
			// Each piece at its own time, so a late one does not move the rest.
			time.Sleep(time.Until(arrived.Add(time.Duration(i+1) * m.every)))
			if hold := m.hold.Load(); hold != nil && i == m.chunks/2 {
				m.held.Add(1)
				<-*hold
				m.held.Add(-1)
			}
			send(`{"content":"some words, "}`, "null")
			if i == 0 {
				first = time.Now()
			}
		}
		send(`{}`, `"stop"`)
	}
	done := time.Now()
	m.mu.Lock()
	s := m.turns[id]
	if s == nil {
		s = &spans{asked: arrived}
		m.turns[id] = s
	}
	s.firstText, s.done = first, done
	s.busy += done.Sub(arrived)
	m.mu.Unlock() // before the end is sent: the turn may be over at once
	fmt.Fprint(w, "data: [DONE]\n\n")
	_ = flush.Flush()
}
