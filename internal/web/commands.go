package web

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/server"
	"github.com/jymchng/onlybash/internal/skills"
)

// The commands after a / in a message: the terminal's own list, with what the
// page does for each, and the skills and own commands of the conversation.

// Command is one of the terminal's commands.
type Command struct {
	Name, Does, Hint string
	Aliases          []string
}

// inBrowser are the terminal's commands that the page has something for. The
// others need the terminal.
var inBrowser = map[string]string{
	"/compact": "compact", "/clear": "new", "/recap": "recap", "/btw": "btw",
	"/context": "about", "/usage": "about", "/model": "about", "/effort": "about", "/rename": "about",
	"/rewind": "back", "/diff": "changes", "/resume": "list", "/search": "list",
}

// InBrowser are their names.
func InBrowser() (names []string) {
	for name := range inBrowser {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

type offered struct {
	Name    string   `json:"name"` // with its slash
	Aliases []string `json:"aliases,omitempty"`
	Does    string   `json:"does,omitempty"`
	Hint    string   `json:"hint,omitempty"`
	// Act is what the page does: send (a skill, which the message starts), one
	// of inBrowser, or terminal.
	Act string `json:"act"`
}

// commands is GET /web/sessions/{id}/commands, with ?new=1 for a new
// conversation where this one is.
func (s *Server) commands(w http.ResponseWriter, r *http.Request) error {
	isNew := r.URL.Query().Get("new") == "1"
	meta, err := s.turnThere(r.Context(), r.PathValue("id"), isNew)
	if err != nil {
		return err
	}
	out := struct {
		Commands []offered `json:"commands"`
		Off      bool      `json:"off,omitempty"` // the conversation has none: a / is text
		Problem  string    `json:"problem,omitempty"`
	}{Commands: []offered{}}
	if meta["disable_skills"] == "true" {
		out.Off = true
		answer(w, http.StatusOK, out)
		return nil
	}
	own, err := s.ownCommands(r.Context(), meta, r.PathValue("id"), isNew)
	if err != nil {
		out.Problem = "The skills could not be read."
	}
	for _, c := range s.o.Commands {
		if !slices.ContainsFunc(own, func(o offered) bool { return o.Name == c.Name }) { // a skill replaces it
			out.Commands = append(out.Commands, offered{Name: c.Name, Aliases: c.Aliases, Does: c.Does, Hint: c.Hint, Act: cmp.Or(inBrowser[c.Name], "terminal")})
		}
	}
	out.Commands = append(out.Commands, own...)
	answer(w, http.StatusOK, out)
	return nil
}

func (s *Server) ownCommands(ctx context.Context, meta map[string]string, session string, isNew bool) (out []offered, err error) {
	if isNew {
		session = ""
	}
	list, err := s.api.ListSkills(ctx, meta[server.ProjectDirKey], session, server.FoldersOf(meta))
	if err != nil {
		return nil, err
	}
	for i := range list.Skills {
		k := &list.Skills[i]
		if !k.UserInvocable || !k.Enabled() || visible(k.Name) != k.Name ||
			k.Scope == skills.ScopeBundled && slices.ContainsFunc(s.o.Commands, func(c Command) bool { return c.Name == "/"+k.Name }) {
			continue
		}
		out = append(out, offered{Name: "/" + k.Name, Does: cut(strings.Join(strings.Fields(visible(k.Description)), " "), 200), Hint: cut(visible(k.ArgumentHint), 100), Act: "send"})
	}
	return out, nil
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// compact is POST /web/sessions/{id}/compact: /compact, with what the summary
// is to keep.
func (s *Server) compact(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Instructions string `json:"instructions"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if utf8.RuneCountInString(in.Instructions) > maxQuestion {
		return refuse(http.StatusBadRequest, "too_long", "This is too long: at most 10,000 characters.")
	}
	sess, tasks, err := s.conversation(r)
	if err != nil {
		return err
	}
	if _, why := maySend(sess, tasks); why != "" {
		return refuse(http.StatusForbidden, "not_from_browser", why)
	}
	// It goes on when the browser goes away: a half would only have cost.
	ctx, stop := context.WithTimeout(context.WithoutCancel(r.Context()), compactWait)
	defer stop()
	got, err := s.api.CompactSession(ctx, sess.ID, in.Instructions)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "a browser had a conversation summarized", "session_id", sess.ID, "device", deviceOf(r).ID, "name", deviceOf(r).Name)
	said := []string{}
	for _, m := range got.HookMessages {
		said = append(said, visible(m))
	}
	answer(w, http.StatusOK, map[string]any{"before": got.TokensBefore, "after": got.TokensAfter, "messages": said})
	return nil
}

const (
	maxQuestion = 10_000 // characters
	maxEarlier  = 5      // side questions that go along
	compactWait = 10 * time.Minute
)

// aside is POST /web/sessions/{id}/aside: /btw, and /recap without a question.
// It ends when the browser goes away.
func (s *Server) aside(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Question string `json:"question"`
		Recap    bool   `json:"recap"`
		Earlier  []struct {
			Question string `json:"question"`
			Answer   string `json:"answer"`
		} `json:"earlier"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	ask := client.RecapPrompt
	if !in.Recap {
		var b strings.Builder
		for _, e := range in.Earlier {
			b.WriteString("Question: " + e.Question + "\nAnswer: " + e.Answer + "\n\n")
		}
		if ask = strings.TrimSpace(in.Question); ask == "" {
			return refuse(http.StatusBadRequest, "invalid_request", "The question is missing.")
		}
		if b.Len() > 0 {
			ask = "Side questions from before, with your answers:\n\n" + b.String() + "The question now: " + ask
		}
	}
	if len(in.Earlier) > maxEarlier || utf8.RuneCountInString(ask) > maxMessage {
		return refuse(http.StatusBadRequest, "too_long", "The question is too long.")
	}
	sess, tasks, err := s.conversation(r)
	if err != nil {
		return err
	}
	mode, why := maySend(sess, tasks)
	if why != "" {
		return refuse(http.StatusForbidden, "not_from_browser", why)
	}
	select {
	case s.asides <- struct{}{}:
		defer func() { <-s.asides }()
	default:
		p := refuse(http.StatusServiceUnavailable, "busy", "Two side questions are being answered. Try again in a moment.")
		p.retry = 5
		return p
	}
	agent, exec, meta, _ := server.BrowserTurn(tasks)
	exec.PermissionMode = mode // the conversation's of now, not that of its last turn
	ctx, stop := context.WithTimeout(r.Context(), client.AsideWait)
	defer stop()
	got, err := s.api.AskAside(ctx, &client.SideQuestion{Agent: agent, Dir: meta[server.ProjectDirKey], Session: sess.ID, Question: ask, Execution: exec, Metadata: meta})
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return refuse(http.StatusGatewayTimeout, "no_answer", "There was no answer in three minutes.")
		}
		var none *client.NoAnswer
		if errors.As(err, &none) { // the daemon did answer
			why := "The turn ended without an answer."
			if none.Why != "" {
				why = "There was no answer: " + visible(none.Why)
			}
			return refuse(http.StatusBadGateway, "no_answer", why)
		}
		return err
	}
	answer(w, http.StatusOK, map[string]string{"answer": got})
	return nil
}

// room is how full the context was at the last answer of the model.
type room struct {
	Tokens int `json:"tokens"`
	// Compacts is where the conversation is summarized by itself, Window what
	// the model takes.
	Compacts int        `json:"compacts,omitempty"`
	Window   int        `json:"window,omitempty"`
	Parts    []roomPart `json:"parts,omitempty"`
}

type roomPart struct {
	Name   string `json:"name"`
	Tokens int    `json:"tokens"` // an estimate, made to fit the whole
}

var roomParts = [][2]string{{"system_prompt", "System prompt"}, {"tools", "System tools"}, {"mcp_tools", "MCP tools"}, {"messages", "Messages"}}

// roomOf looks in the newest turns, as one can have ended before the model
// answered.
func (s *Server) roomOf(ctx context.Context, tasks []*core.Task) *room {
	for i, seen := len(tasks)-1, 0; i >= 0 && seen < 3; i-- {
		if tasks[i].ParentTaskID != "" {
			continue
		}
		seen++
		events, err := s.api.Events(ctx, tasks[i].ID, 0)
		if err != nil {
			return nil
		}
		for j := len(events) - 1; j >= 0; j-- {
			if events[j].Type == "context.usage" {
				return roomFrom(events[j].Data)
			}
		}
	}
	return nil
}

func roomFrom(data map[string]any) *room {
	number := func(m map[string]any, key string) int { n, _ := m[key].(float64); return int(n) }
	out := &room{Tokens: number(data, "context_tokens"), Compacts: number(data, "autocompact_tokens"), Window: number(data, "context_window")}
	parts, _ := data["breakdown"].(map[string]any)
	all := 0
	for _, p := range roomParts {
		all += number(parts, p[0])
	}
	for _, p := range roomParts {
		if n := number(parts, p[0]); n > 0 {
			out.Parts = append(out.Parts, roomPart{p[1], int(float64(n) * float64(out.Tokens) / float64(all))})
		}
	}
	return out
}
