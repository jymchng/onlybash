package web

import (
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/gitpatch"
	"github.com/jymchng/onlybash/internal/runtime"
)

// What a conversation changed, to read only. All of it is the daemon's patch
// between two states of the project folder that it kept: nothing is read from
// the disk here, and the name that a browser gives is only looked for among
// the files of the patch.

const (
	maxChanged     = 500       // files that are listed
	maxChangedFile = 256 << 10 // bytes of one file's lines
	maxChangedLine = 2000      // characters
)

// emptyBlobs are git's ids of an empty file, with SHA-1 and SHA-256.
var emptyBlobs = []string{"e69de29bb2d1d6434b8b29ae775ad8c2e48c5391", "473a0f4c3be8a93681a267e3b1e9a7dcda1185436fe141f7749120a303721813"}

type changes struct {
	Files []changed `json:"files"`
	// More: there are files that are not listed.
	More   bool   `json:"more,omitempty"`
	Reason string `json:"reason,omitempty"` // why nothing is known
	// Behind: what the turn that runs now changed is missing.
	Behind bool `json:"behind,omitempty"`
}

type changed struct {
	Path    string `json:"path"`
	Was     string `json:"was,omitempty"`
	State   string `json:"state,omitempty"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Bytes   *int64 `json:"bytes,omitempty"` // of a binary file
	// Secret: it may hold secrets, and nothing else is told.
	Secret bool `json:"secret,omitempty"`
}

// changedFile is one file with its lines.
type changedFile struct {
	changed
	Lines []string `json:"lines"`
	Cut   bool     `json:"cut,omitempty"` // lines, or ends of them, are missing
}

// changes answers with the files, or with ?path=NAME with one of them.
func (s *Server) changes(w http.ResponseWriter, r *http.Request) error {
	// Each answer can take git a while and hold megabytes.
	select {
	case s.differs <- struct{}{}:
		defer func() { <-s.differs }()
	case <-time.After(s.differWait):
		p := refuse(http.StatusServiceUnavailable, "busy", "The changes of another conversation are being read. Try again in a moment.")
		p.retry = 2
		return p
	case <-r.Context().Done():
		return r.Context().Err()
	}
	got, err := s.api.SessionDiff(r.Context(), r.PathValue("id"), "")
	if err != nil {
		return err
	}
	files := gitpatch.Parse(got.Patch)
	secret := secretFiles(files, got.Withheld)
	if !got.RulesAsked { // a daemon of an older version: the rules are not known
		for i := range secret {
			secret[i] = true
		}
	}
	if r.URL.Query().Has("path") {
		path := r.URL.Query().Get("path") // also one that is not listed, behind the first 500
		i := slices.IndexFunc(files, func(f gitpatch.File) bool { return f.Path == path })
		if i < 0 {
			return refuse(http.StatusNotFound, "not_found", "The conversation did not change this file, or the change was taken back.")
		}
		v := changedFile{changed: viewChanged(&files[i], secret[i], got.Sizes), Lines: []string{}}
		if !secret[i] && files[i].Kind == "" {
			v.Lines, v.Cut = viewLines(files[i].Lines)
		}
		answer(w, http.StatusOK, v)
		return nil
	}
	out := changes{Files: []changed{}, More: got.Cut || len(files) > maxChanged, Reason: visible(got.Reason), Behind: got.Behind}
	for i := range files[:min(len(files), maxChanged)] {
		out.Files = append(out.Files, viewChanged(&files[i], secret[i], got.Sizes))
	}
	answer(w, http.StatusOK, out)
	return nil
}

// secretFiles says of each file whether its lines stay here: by its name or
// its old one, by a Read rule, or because it has the content of such a file,
// as after a copy.
func secretFiles(files []gitpatch.File, withheld []string) []bool {
	out := make([]bool, len(files))
	blobs := map[string]bool{}
	of := func(f *gitpatch.File) []string {
		return slices.DeleteFunc(slices.Clone(f.Blobs[:]), func(id string) bool {
			return strings.Trim(id, "0") == "" || slices.Contains(emptyBlobs, id)
		})
	}
	for i := range files {
		f := &files[i]
		for _, name := range []string{f.Path, f.Was} {
			out[i] = out[i] || runtime.MayHoldSecrets(name) || slices.Contains(withheld, name)
		}
		if out[i] {
			for _, id := range of(f) {
				blobs[id] = true
			}
		}
	}
	for i := range files {
		out[i] = out[i] || slices.ContainsFunc(of(&files[i]), func(id string) bool { return blobs[id] })
	}
	return out
}

func viewChanged(f *gitpatch.File, secret bool, sizes map[string]int64) changed {
	v := changed{Path: f.Path, Was: f.Was, State: f.State, Secret: secret}
	if f.Kind != "" {
		v.State = strings.TrimPrefix(f.State+", "+f.Kind, ", ")
	}
	if secret || f.Kind != "" {
		return v
	}
	v.Added, v.Removed = f.Added, f.Removed
	if n, ok := sizes[f.Path]; ok && f.Binary {
		v.Bytes = &n
	}
	return v
}

// viewLines are the lines as the terminal shows them, with a limit on what
// comes out: writing hidden characters out makes a line longer.
func viewLines(lines []string) (out []string, cut bool) {
	out, room := []string{}, maxChangedFile
	short := func(l string) string {
		if utf8.RuneCountInString(l) > maxChangedLine {
			l, cut = string([]rune(l)[:maxChangedLine]), true
		}
		return l
	}
	for _, l := range lines {
		l = short(visible(short(strings.TrimSuffix(l, "\r"))))
		if room -= len(l) + 1; room < 0 {
			return out, true
		}
		out = append(out, l)
	}
	return out, cut
}
