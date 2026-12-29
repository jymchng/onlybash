package tui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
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
	path     string
	from, to int // of its mark in the text
	id       string
	there    string // its path there, once it is sent
}

func newSendID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// brings reports a prompt with pictures, or with files for another computer: it
// waits for a turn of its own, for a running one takes text only.
func (m *model) brings(text string) bool {
	return len(m.picturesIn(text)) > 0 || len(m.filesIn(text)) > 0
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
// they have there. told says of each file that it went, or why it did not.
func (s *sending) send(ctx context.Context, c *client.Client, text string, metadata map[string]string) (sent string, told []string, err error) {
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
	var named []string
	if was := metadata[core.MetaNamedFiles]; was != "" {
		named = strings.Split(was, "\n")
	}
	for _, f := range slices.Backward(s.files) { // backward, so that the places in text hold
		if n++; f.there == "" {
			data, why := []byte(nil), i18n.T("Copy it there first.")
			if able {
				data, why = readToSend(f.path)
			}
			if why == "" && (n > maxSent || sum+len(data) > maxSentBytes) {
				why = tooMuch()
			}
			if why != "" {
				told = append(told, stayed(f.path, s.place, why))
				text = text[:f.from] + promptPath(f.path) + text[f.to:]
				continue
			}
			sum += len(data)
			if err := timed(ctx, func(ctx context.Context) (err error) {
				f.there, err = c.SendFile(ctx, f.id, filepath.Base(f.path), data)
				return err
			}); err != nil {
				return "", nil, err
			}
		}
		told = append(told, i18n.F("%s was sent to %s.", shownText(f.path), s.place))
		text = text[:f.from] + promptPath(f.there) + text[f.to:]
		if len(named) < core.MaxNamedFiles && !slices.Contains(named, f.there) {
			named = append(named, f.there)
		}
	}
	if len(named) > 0 {
		metadata[core.MetaNamedFiles] = strings.Join(named, "\n")
	}
	slices.Reverse(told)
	return text, told, nil
}

func tooMuch() string {
	return i18n.F("At most %d files of %d MB, together %d MB, go with one prompt. Copy it there first.", maxSent, runtime.MaxPictureBytes>>20, maxSentBytes>>20)
}

func stayed(path, place, why string) string {
	return i18n.F("%s was not sent: it is on this computer, and the agent looks for this path on %s. %s", shownText(path), place, why)
}

func promptPath(p string) string {
	if strings.ContainsAny(p, " '\"()") {
		return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	}
	return p
}

// openToSend opens a file that may go to another computer, or says why not.
// Links are followed first: what counts is where the file is.
func openToSend(path string) (f *os.File, size int64, why string) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, 0, i18n.T("It cannot be read.")
	}
	for _, dir := range []string{"/proc", "/sys", "/dev"} {
		if real == dir || strings.HasPrefix(real, dir+"/") {
			return nil, 0, i18n.T("Files below /proc, /sys and /dev are not sent.")
		}
	}
	single := i18n.T("Only a single file is sent along. Copy it there first.")
	if fi, err := os.Stat(real); err != nil || !fi.Mode().IsRegular() { // a pipe would block the open
		return nil, 0, single
	}
	if f, err = os.Open(real); err != nil {
		return nil, 0, i18n.T("It cannot be read.")
	}
	fi, err := f.Stat()
	switch {
	case err != nil || !fi.Mode().IsRegular():
		why = single
	case fi.Size() > runtime.MaxPictureBytes:
		why = tooMuch()
	default:
		return f, fi.Size(), ""
	}
	_ = f.Close()
	return nil, 0, why
}

// readToSend reads such a file. One that has more in it than its size says is
// made by the system as it is read, wherever that is mounted, or still grows.
func readToSend(path string) (data []byte, why string) {
	f, size, why := openToSend(path)
	if why != "" {
		return nil, why
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, size+1))
	if err != nil {
		return nil, i18n.T("It cannot be read.")
	}
	if int64(len(data)) > size {
		return nil, i18n.T("Its size is not the one that the system names.")
	}
	return data, ""
}

func timed(ctx context.Context, do func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, sendFileTime)
	defer cancel()
	return do(ctx)
}

// tellFiles says what became of the files of a prompt.
func (m *model) tellFiles(told []string) {
	for _, text := range told {
		m.history = append(m.history, m.noticeLine(text))
	}
}
