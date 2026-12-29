package web

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/server"
)

// A search over the conversations that the list has, also over those that the
// page has not read yet: in their names, folders and first words, and in what
// was said, as the page would show it.

const (
	maxQuery   = 200 // characters
	maxFound   = 50
	findPages  = 10 // of 200 conversations that are looked through
	findSlice  = 50 // conversations that the daemon is asked about at once
	searchTime = 20 * time.Second
)

// found is a conversation that has the words.
type found struct {
	ID       string    `json:"session_id"`
	Title    string    `json:"title,omitempty"`
	Input    string    `json:"input,omitempty"` // the beginning of its last prompt
	Folder   string    `json:"folder,omitempty"`
	Archived bool      `json:"archived,omitempty"`
	At       time.Time `json:"at"`
	// Role and Text are of the first line of it that has the words, if it was
	// not the name.
	Role string `json:"role,omitempty"`
	Text string `json:"text,omitempty"`
}

type findings struct {
	Found    []*found `json:"found"`
	Searched int      `json:"searched"` // conversations
	// More: there are others that were not looked at.
	More bool `json:"more,omitempty"`
	// Unread is how many could not be read.
	Unread int `json:"unread,omitempty"`
}

// search is POST /web/search. The words are in the body: an address is kept in
// logs.
func (s *Server) search(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Query string `json:"query"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	words := plain(in.Query)
	if n := utf8.RuneCountInString(words); n < 2 || n > maxQuery {
		return refuse(http.StatusBadRequest, "invalid_request", "A search needs 2 to 200 characters.")
	}
	// It reads whole transcripts: one at a time.
	select {
	case s.searches <- struct{}{}:
		defer func() { <-s.searches }()
	case <-time.After(s.differWait):
		p := refuse(http.StatusServiceUnavailable, "busy", "Another search is running. Try again in a moment.")
		p.retry = 1
		return p
	case <-r.Context().Done():
		return r.Context().Err()
	}
	out := &findings{Found: []*found{}}
	ctx, cancel := context.WithTimeout(r.Context(), s.searchTime)
	defer cancel()
	err := s.find(ctx, words, out)
	if ctx.Err() != nil && r.Context().Err() == nil { // what it has until then
		out.More, err = true, nil
	}
	if err != nil {
		return err
	}
	answer(w, http.StatusOK, out)
	return nil
}

// find looks through the conversations, the newest first.
func (s *Server) find(ctx context.Context, words string, out *findings) error {
	archived, err := s.api.Archived(ctx)
	if err != nil {
		return err
	}
	after := ""
	for range findPages {
		var in struct {
			Tasks []*core.Task `json:"tasks"`
			Next  string       `json:"next_cursor"`
		}
		q := map[string]string{"slim": "true", "limit": "200", "roots": "true", "latest_per_session": "true", "order": "desc"}
		if after != "" {
			q["after"] = after
		}
		if err := s.api.Page(ctx, "/v1/tasks", q, &in); err != nil {
			return err
		}
		var page []*found
		for _, t := range in.Tasks {
			if t.SessionID != "" {
				page = append(page, &found{ID: t.SessionID, Input: beginning(t.Input), Folder: folderOf(t), Archived: archived[t.SessionID], At: lastOf(t)})
			}
		}
		for len(page) > 0 {
			n := min(findSlice, len(page))
			if err := s.findIn(ctx, words, page[:n], out); err != nil {
				return err
			}
			page = page[n:]
			if len(out.Found) >= maxFound {
				out.More = out.More || len(out.Found) > maxFound || len(page) > 0 || in.Next != ""
				out.Found = out.Found[:maxFound]
				return nil
			}
		}
		if after = in.Next; after == "" {
			return nil
		}
	}
	out.More = true
	return nil
}

// findIn looks through some of them, in their order.
func (s *Server) findIn(ctx context.Context, words string, some []*found, out *findings) error {
	ids := make([]string, len(some))
	for i, f := range some {
		ids[i] = f.ID
	}
	about, err := s.api.SessionDetails(ctx, ids)
	if err != nil {
		return err
	}
	hit := map[string]bool{}
	var rest []string
	for _, f := range some {
		f.Title = about[f.ID].Title
		if strings.Contains(plain(f.Title+"\n"+f.Input), words) || strings.Contains(plain(f.Folder), words) {
			hit[f.ID] = true
		} else {
			rest = append(rest, f.ID)
		}
	}
	said := map[string]core.SearchLine{}
	unread := 0
	if len(rest) > 0 {
		err = s.api.SearchSeen(ctx, words, rest, func(l core.SearchLine) {
			switch {
			case l.Problem == core.SearchUnreadable:
				unread++
			case l.Text != "":
				said[l.SessionID] = l
			}
		})
	}
	var old *client.APIError
	switch {
	case errors.Is(err, client.ErrSearchUnsupported) || errors.As(err, &old) && old.Status == http.StatusBadRequest:
		return refuse(http.StatusServiceUnavailable, "old_daemon", "The OnlyBash daemon is from an older version and cannot search. On your computer: onlybash restart")
	case err != nil && ctx.Err() == nil:
		return err
	}
	// Also when the time was over: what it found until then counts.
	for _, f := range some {
		if l, ok := said[f.ID]; ok {
			f.Role, f.Text = l.Role, l.Text
		} else if !hit[f.ID] {
			continue
		}
		out.Found = append(out.Found, f)
	}
	if err == nil {
		out.Searched += len(some)
		out.Unread += unread
	}
	return err
}

func beginning(text string) string {
	if r := []rune(text); len(r) > maxQuery {
		return string(r[:maxQuery])
	}
	return text
}

// folderOf is the name of its folder, without what is above it.
func folderOf(t *core.Task) string {
	dir := strings.ReplaceAll(t.Metadata[server.ProjectDirKey], `\`, "/")
	if dir == "" {
		return ""
	}
	return path.Base(dir)
}

func lastOf(t *core.Task) time.Time {
	switch {
	case t.FinishedAt != nil:
		return *t.FinishedAt
	case t.StartedAt != nil:
		return *t.StartedAt
	}
	return t.CreatedAt
}
