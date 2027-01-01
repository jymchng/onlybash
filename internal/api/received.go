package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Pictures and files that a terminal on another computer sends along with a
// prompt. The limits are those of the browser's pictures (internal/web). The
// sender gives the id, so what it sends twice is there once.

// CapabilityFiles says that this server takes them.
const CapabilityFiles = "files"

const (
	receiveTime      = time.Minute // for one to arrive
	receivedLife     = time.Hour   // of a picture whose prompt never comes
	receiveAtOnce    = 3
	maxWaitPictures  = 10       // that no turn has taken yet
	maxWaitBytes     = 64 << 20 // of them together
	maxReceivedBytes = 1 << 30  // of the files that are kept
	maxReceivedFiles = 2000     // that are kept
)

var receivedID = lazyregexp.New(`^[0-9a-f]{32}$`)

type received struct {
	mu       sync.Mutex
	open     int
	pictures map[string]waitingPicture
}

type waitingPicture struct {
	size int64
	at   time.Time
}

// begin admits one more upload.
func (x *received) begin() (end func(), err error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.open >= receiveAtOnce {
		return nil, NewError(http.StatusTooManyRequests, "busy", "other files are arriving; try again in a moment")
	}
	x.open++
	return func() { x.mu.Lock(); x.open--; x.mu.Unlock() }, nil
}

// admit counts the picture name in, unless too much waits already.
func (x *received) admit(name string, size int64) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	n, sum := 1, size
	for other, p := range x.pictures {
		path := filepath.Join(config.SentImagesDir(), other)
		if time.Since(p.at) > receivedLife {
			_ = os.Remove(path)
		}
		if _, err := os.Lstat(path); err != nil { // a turn has taken it
			delete(x.pictures, other)
		} else if other != name {
			n, sum = n+1, sum+p.size
		}
	}
	if n > maxWaitPictures || sum > maxWaitBytes {
		return NewError(http.StatusConflict, "too_many", "too many pictures wait for their prompt here")
	}
	return nil
}

func (x *received) keep(name string, size int64) {
	x.mu.Lock()
	if x.pictures == nil {
		x.pictures = map[string]waitingPicture{}
	}
	x.pictures[name] = waitingPicture{size, time.Now()}
	x.mu.Unlock()
}

// taken is called with the names of a prompt that was accepted: its pictures
// wait for their turn, however long that takes, and no longer for a prompt.
func (x *received) taken(names string) {
	if names == "" {
		return
	}
	x.mu.Lock()
	for _, name := range strings.Split(names, "\n") {
		delete(x.pictures, name)
	}
	x.mu.Unlock()
}

// forPerson reports whether an API path below /v1/ takes what a person puts
// into a prompt.
func forPerson(path string) bool {
	return strings.HasPrefix(path, "pictures/") || strings.HasPrefix(path, "files/")
}

// receiveBody reads what a sender has announced.
func receiveBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	tooLarge := NewError(http.StatusRequestEntityTooLarge, "too_large", "it has more than "+strconv.Itoa(runtime.MaxPictureBytes>>20)+" MB")
	switch {
	case r.ContentLength > runtime.MaxPictureBytes:
		return nil, tooLarge
	case r.ContentLength < 0:
		return nil, NewError(http.StatusLengthRequired, "invalid_request", "its length is missing")
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(receiveTime))
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, runtime.MaxPictureBytes))
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		return nil, tooLarge
	} else if err != nil {
		return nil, errBadRequest("it did not arrive whole")
	}
	return data, nil
}

func keepReceived(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return errs.Errorf("keep it: %w", disk.Explain(err))
	}
	if err := disk.Replace(path, data, 0o600); err != nil {
		return errs.Errorf("keep it: %w", err)
	}
	return nil
}

func (s *Server) mountReceived(r chi.Router) {
	route := func(path, id string, take func(w http.ResponseWriter, r *http.Request, id string) error) {
		r.Put(path, func(w http.ResponseWriter, r *http.Request) {
			name := chi.URLParam(r, id)
			if !receivedID.MatchString(name) {
				respondError(w, r, errBadRequest("the id is 32 lower-case hex digits"))
				return
			}
			if s.fromProgram(r) { // only what a person puts into a prompt
				respondError(w, r, s.onlyThePerson(r))
				return
			}
			end, err := s.received.begin()
			if err == nil {
				defer end()
				err = take(w, r, name)
			}
			if err != nil {
				respondError(w, r, err)
			}
		})
	}
	// A picture for the pasted_images of a prompt.
	route("/pictures/{name}", "name", func(w http.ResponseWriter, r *http.Request, name string) error {
		if err := s.received.admit(name, max(0, r.ContentLength)); err != nil {
			return err
		}
		data, err := receiveBody(w, r)
		if err != nil {
			return err
		}
		if err := runtime.CheckImage(data); err != nil {
			return NewError(http.StatusUnprocessableEntity, "bad_picture", "this picture cannot be sent: "+err.Error())
		}
		config.SweepPastedImages()
		if err := keepReceived(filepath.Join(config.SentImagesDir(), name), data); err != nil {
			return err
		}
		s.received.keep(name, int64(len(data)))
		writeJSON(w, http.StatusCreated, map[string]string{"name": name})
		return nil
	})
	// A file for the agent to read; the answer says where it is.
	route("/files/{id}", "id", func(w http.ResponseWriter, r *http.Request, id string) error {
		data, err := receiveBody(w, r)
		if err != nil {
			return err
		}
		path := filepath.Join(config.ReceivedDir(), id, receivedName(r.URL.Query().Get("name")))
		switch files, sum := held(config.ReceivedDir(), path); {
		case sum+int64(len(data)) > maxReceivedBytes:
			return NewError(http.StatusInsufficientStorage, "full", "the files that this computer has received take 1 GB; delete some in "+config.ReceivedDir())
		case files >= maxReceivedFiles:
			return NewError(http.StatusInsufficientStorage, "full", "this computer keeps "+strconv.Itoa(maxReceivedFiles)+" received files, and no more; delete some in "+config.ReceivedDir())
		}
		if err := keepReceived(path, data); err != nil {
			return err
		}
		slog.Info("received a file for a prompt", "path", path, "bytes", len(data))
		writeJSON(w, http.StatusCreated, map[string]string{"path": path})
		return nil
	})
}

// receivedName is the name of a file as this system can have it: it comes from
// another one, and is no path.
func receivedName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || unicode.IsControl(r) || !unicode.IsPrint(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	for len(name) > 200 {
		_, w := utf8.DecodeRuneInString(name)
		name = name[w:] // its end says what it is
	}
	name = strings.TrimRight(name, ". ")
	if strings.Trim(name, "._ ") == "" {
		return "file"
	}
	if !filepath.IsLocal(name) { // CON, NUL and such on Windows
		return "_" + name
	}
	return name
}

// held counts the files in dir, without the one at path, which is replaced.
func held(dir, path string) (files int, sum int64) {
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && p != path && d.Type().IsRegular() {
			files++
			if st, err := os.Lstat(p); err == nil {
				sum += st.Size()
			}
		}
		return nil
	})
	return files, sum
}
