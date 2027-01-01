package web

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/filelist"
	"github.com/jymchng/onlybash/internal/mentions"
	"github.com/jymchng/onlybash/internal/server"
)

// The files that can be named with @ in a message: names in the conversation's
// folder, no content. What is in a file reaches the model through the daemon,
// which reads it by the rules that hold for the terminal.

const (
	maxFiles     = 30 // names in one answer
	maxFileQuery = 300
	listLife     = 15 * time.Second
	maxLists     = 4 // folders whose names are kept
)

// lists keeps the names of the folders asked about last: a page asks with
// every letter.
type lists struct {
	mu  sync.Mutex // held while one is read: more at a time would not be faster
	all []list
}

type list struct {
	dir     string
	ignored bool
	names   []string
	at      time.Time
}

func (l *lists) of(dir string, ignored bool) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.all = slices.DeleteFunc(l.all, func(x list) bool { return time.Since(x.at) > listLife })
	if i := slices.IndexFunc(l.all, func(x list) bool { return x.dir == dir && x.ignored == ignored }); i >= 0 {
		return l.all[i].names
	}
	if len(l.all) >= maxLists {
		l.all = l.all[1:]
	}
	names := filelist.Mentionable(dir, filelist.MentionLimit(), ignored)
	l.all = append(l.all, list{dir, ignored, names, time.Now()})
	return names
}

// files is POST /web/sessions/{id}/files.
func (s *Server) files(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Query string `json:"query"`
		// New: for a new conversation where this one is.
		New bool `json:"new"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if utf8.RuneCountInString(in.Query) > maxFileQuery || strings.ContainsAny(in.Query, "\n\x00") {
		return refuse(http.StatusBadRequest, "invalid_request", "The beginning of a file's name has at most 300 characters.")
	}
	meta, err := s.turnThere(r.Context(), r.PathValue("id"), in.New)
	if err != nil {
		return err
	}
	folder, err := server.BrowserFolder(meta)
	if err != nil {
		return refuse(http.StatusConflict, "no_files", "No files can be offered: "+visible(err.Error())+".")
	}
	names := filelist.Best(s.lists.of(folder.Dir, folder.Ignored), in.Query, maxFiles, func(p string) bool {
		return visible(p) == p && !strings.ContainsAny(p, "\n\r\t") && folder.Offers(p) // a name that cannot be shown as it is could pass for another
	})
	if names == nil {
		names = []string{}
	}
	answer(w, http.StatusOK, map[string]any{"files": names})
	return nil
}

// turnThere is the metadata of the turn that a message from a browser would
// begin in a conversation, or in a new one where that is.
func (s *Server) turnThere(ctx context.Context, session string, isNew bool) (map[string]string, error) {
	if isNew {
		if err := s.mayStart(); err != nil {
			return nil, refuse(http.StatusForbidden, "off", "Conversations cannot begin from a browser: "+visible(err.Error())+".")
		}
		p, err := s.placeOf(ctx, session)
		if err != nil {
			return nil, err
		}
		_, meta := server.NewTurn(p.dir, core.PermissionMode(p.Mode), p.exec)
		return meta, nil
	}
	sess, err := s.api.GetSession(ctx, session)
	if err != nil {
		return nil, err
	}
	tasks, err := s.turns(ctx, session)
	if err != nil {
		return nil, err
	}
	if _, why := maySend(sess, tasks); why != "" {
		return nil, refuse(http.StatusForbidden, "not_from_browser", why)
	}
	_, _, meta, _ := server.BrowserTurn(tasks)
	return meta, nil
}

// mentioned are the files that a message brings along: of those that the page
// says a person typed or chose, the ones that are in the text and name
// something in the conversation's own folder. The daemon looks at the rules,
// and at where links lead.
func mentioned(text string, typed []string) []string {
	return slices.DeleteFunc(mentions.Find(text), func(w string) bool {
		path := w
		if p, _, _, ok := core.MentionLines(w); ok {
			path = p
		}
		return !slices.Contains(typed, w) || strings.HasPrefix(path, "~") || strings.Contains(path, "://") || !filepath.IsLocal(filepath.FromSlash(path))
	})
}
