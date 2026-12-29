package tui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A conversation on another computer looks for pictures and dropped files
// there. They are sent along when the OnlyBash there takes them; else the
// person is told that they stay here. The prompt goes out all the same, for
// the two may share a folder.

const (
	// The limits of the browser's pictures (internal/web), for one prompt.
	maxSent      = 10
	maxSentBytes = 64 << 20
	sendFileTime = 90 * time.Second // for each
)

// sending is what goes along with one prompt to another computer. It is kept
// between tries: what has arrived is not sent again.
type sending struct {
	place    string
	pictures [][]byte
	names    []string // of the pictures there
	files    []*sentFile
}

type sentFile struct {
	foundPath
	id, there string
}

func newSendID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// droppedFiles are the files of this computer that were dropped into text,
// nil when the conversation is here too.
func (m *model) droppedFiles(text string) *sending {
	place := m.signInPlace()
	if place == "" {
		return nil
	}
	s := &sending{place: place}
	paths, _ := findPaths(text)
	for _, p := range paths {
		if !slices.Contains(m.dropped, p.path) {
			continue
		}
		if _, err := os.Stat(p.path); err == nil {
			s.files = append(s.files, &sentFile{foundPath: p, id: newSendID()})
		}
	}
	return s
}

// brings reports a prompt with pictures, or with files for another computer: it
// waits for a turn of its own, for a running one takes text only.
func (m *model) brings(text string) bool {
	if len(m.picturesIn(text)) > 0 {
		return true
	}
	s := m.droppedFiles(text)
	return s != nil && len(s.files) > 0
}

// with is send for the pictures of a prompt too, when the model can see them.
func (s *sending) with(c *client.Client, session, agent string, ids []int, pictures [][]byte, text string, metadata map[string]string) (string, []string, error) {
	if c == nil {
		return text, nil, nil
	}
	if s.pictures = pictures; len(pictures) > 0 {
		if err := timed(context.Background(), func(ctx context.Context) error { return maySend(ctx, c, session, agent, ids, pictures) }); err != nil {
			return "", nil, err
		}
	}
	return s.send(context.Background(), c, text, metadata)
}

// send sends the pictures and files, and changes the prompt to the paths that
// they have there. stay says of each file that was not sent why.
func (s *sending) send(ctx context.Context, c *client.Client, text string, metadata map[string]string) (sent string, stay []string, err error) {
	if len(s.pictures) == 0 && len(s.files) == 0 {
		return text, nil, nil
	}
	able := c.TakesFiles(ctx)
	if !able && len(s.pictures) > 0 {
		return "", nil, errs.Errorf("%s takes no pictures from here; nothing was sent", s.place)
	}
	n, sum := len(s.pictures), 0
	for i, data := range s.pictures {
		sum += len(data)
		if n > maxSent || sum > maxSentBytes {
			return "", nil, errs.Errorf("at most %d pictures and %d MB go with one prompt to %s; nothing was sent", maxSent, maxSentBytes>>20, s.place)
		}
		if i < len(s.names) {
			continue // an earlier try
		}
		name := newSendID()
		if err := timed(ctx, func(ctx context.Context) error { return c.SendPicture(ctx, name, data) }); err != nil {
			return "", nil, err
		}
		s.names = append(s.names, name)
	}
	if len(s.names) > 0 {
		metadata[core.MetaPastedImages] = strings.Join(s.names, "\n")
	}
	keep := func(f *sentFile, why string) {
		stay = append(stay, i18n.F("%s was not sent: it is on this computer, and the agent looks for this path on %s. %s", shownText(f.path), s.place, why))
	}
	named := strings.Split(metadata[core.MetaNamedFiles], "\n")
	for _, f := range slices.Backward(s.files) { // backward, so that the places in text hold
		if f.there == "" {
			fi, err := os.Stat(f.path)
			switch n++; {
			case !able:
				keep(f, i18n.T("Copy it there first."))
				continue
			case err != nil || !fi.Mode().IsRegular():
				keep(f, i18n.T("Only a single file is sent along. Copy it there first."))
				continue
			case n > maxSent || fi.Size() > runtime.MaxPictureBytes || sum+int(fi.Size()) > maxSentBytes:
				keep(f, i18n.F("At most %d files of %d MB, together %d MB, go with one prompt. Copy it there first.", maxSent, runtime.MaxPictureBytes>>20, maxSentBytes>>20))
				continue
			}
			data, err := os.ReadFile(f.path)
			if err != nil {
				return "", nil, err
			}
			sum += len(data)
			if err := timed(ctx, func(ctx context.Context) (err error) {
				f.there, err = c.SendFile(ctx, f.id, filepath.Base(f.path), data)
				return err
			}); err != nil {
				return "", nil, err
			}
		}
		there := f.there
		if strings.ContainsAny(there, " '\"()") {
			there = "'" + strings.ReplaceAll(there, "'", `'\''`) + "'"
		}
		text = text[:f.from] + there + text[f.to:]
		for i := range named {
			if named[i] == f.path {
				named[i] = f.there
			}
		}
	}
	if len(s.files) > 0 && metadata[core.MetaNamedFiles] != "" {
		metadata[core.MetaNamedFiles] = strings.Join(named, "\n")
	}
	slices.Reverse(stay)
	return text, stay, nil
}

func timed(ctx context.Context, do func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, sendFileTime)
	defer cancel()
	return do(ctx)
}

// sayStayed tells which files of a prompt stayed on this computer.
func (m *model) sayStayed(stay []string) {
	for _, text := range stay {
		m.history = append(m.history, m.noticeLine(text))
	}
}
