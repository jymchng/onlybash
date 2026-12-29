package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Pictures that a browser sends along. They lie where the terminal leaves its
// own for the daemon, which takes them when the turn starts, makes large ones
// smaller, keeps them with the conversation and deletes the file.

const (
	picturesPath    = "/web/pictures"
	pictureTime     = time.Minute // for one to arrive
	pictureLife     = time.Hour   // of one that is not sent
	maxPictures     = 10          // of a device that are not sent, and of a message
	maxPictureBytes = 64 << 20    // of a device, together
	picturesAtOnce  = 3           // uploads of all devices
	pictureType     = "application/octet-stream"
)

type pictures struct {
	mu    sync.Mutex
	kept  map[string]*picture // by name
	busy  map[string]bool     // devices that send one now
	slots chan struct{}
	life  time.Duration
}

type picture struct {
	device string
	bytes  int
	taken  bool // a message has it
}

func picturePath(name string) string { return filepath.Join(config.PastedImagesDir(), name) }

// begin lets a device send one of n bytes.
func (p *pictures) begin(device string, n int64) (end func(), err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	count, sum := 0, n
	for _, x := range p.kept {
		if x.device == device {
			count, sum = count+1, sum+int64(x.bytes)
		}
	}
	switch {
	case p.busy[device]:
		return nil, slowDown(1)
	case count >= maxPictures || sum > maxPictureBytes:
		return nil, refuse(http.StatusConflict, "too_many", "There are too many pictures that were not sent yet. Send or remove some first.")
	}
	select {
	case p.slots <- struct{}{}:
	default:
		return nil, slowDown(2)
	}
	p.busy[device] = true
	return func() {
		p.mu.Lock()
		delete(p.busy, device)
		p.mu.Unlock()
		<-p.slots
	}, nil
}

// keep puts a checked picture where the daemon takes it from.
func (p *pictures) keep(device string, data []byte) (name string, err error) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	name = hex.EncodeToString(b)
	path := picturePath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", errs.Errorf("keep the picture: %w", disk.Explain(err))
	}
	config.SweepPastedImages()
	// Replace writes a new file and renames it: nobody finds half of one.
	if err := disk.Replace(path, data, 0o600); err != nil {
		return "", errs.Errorf("keep the picture: %w", err)
	}
	p.mu.Lock()
	p.kept[name] = &picture{device: device, bytes: len(data)}
	p.mu.Unlock()
	time.AfterFunc(p.life, func() { p.drop(func(n string, x *picture) bool { return n == name && !x.taken }) })
	return name, nil
}

// take gives names to a message of device: all of them or none, and each one
// once. back returns them when the message was not taken; done forgets them,
// as the daemon has them.
func (p *pictures) take(device string, names []string) (back, done func(), ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, n := range names {
		if x := p.kept[n]; x == nil || x.device != device || x.taken || slices.Contains(names[:i], n) {
			return nil, nil, false
		}
	}
	set := func(taken bool) {
		for _, n := range names {
			if x := p.kept[n]; x != nil {
				x.taken = taken
			}
		}
	}
	set(true)
	back = func() {
		p.mu.Lock()
		set(false)
		p.mu.Unlock()
		time.AfterFunc(p.life, func() { p.drop(func(n string, x *picture) bool { return slices.Contains(names, n) && !x.taken }) })
	}
	return back, func() { p.forget(names) }, true
}

// drop deletes the pictures that which names.
func (p *pictures) drop(which func(name string, x *picture) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for n, x := range p.kept {
		if which(n, x) {
			delete(p.kept, n)
			_ = disk.Remove(picturePath(n))
		}
	}
}

// check deletes those of devices that are not signed in any more.
func (p *pictures) check(in func(device string) bool) {
	p.mu.Lock()
	devices := map[string]bool{}
	for _, x := range p.kept {
		devices[x.device] = true
	}
	p.mu.Unlock()
	for d := range devices {
		if !in(d) {
			p.drop(func(_ string, x *picture) bool { return x.device == d && !x.taken })
		}
	}
}

// forget is for a message that the daemon has though its answer was lost: the
// files are the daemon's, which may not have read them yet.
func (p *pictures) forget(names []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, n := range names {
		delete(p.kept, n)
	}
}

// addPicture is POST /web/pictures: the bytes of one, and nothing else.
func (s *Server) addPicture(w http.ResponseWriter, r *http.Request) error {
	tooLarge := refuse(http.StatusRequestEntityTooLarge, "too_large", "This picture has more than "+strconv.Itoa(runtime.MaxPictureBytes>>20)+" MB.")
	if r.ContentLength > runtime.MaxPictureBytes {
		return tooLarge
	} else if r.ContentLength < 0 { // the limit of a device counts with it
		return refuse(http.StatusLengthRequired, "invalid_request", "The length of the picture is missing.")
	}
	device := deviceOf(r).ID
	end, err := s.pictures.begin(device, r.ContentLength)
	if err != nil {
		return err
	}
	defer end()
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(pictureTime))
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, runtime.MaxPictureBytes))
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		return tooLarge
	} else if err != nil {
		return refuse(http.StatusBadRequest, "invalid_request", "The picture did not arrive whole.")
	}
	if err := runtime.CheckImage(data); err != nil {
		return refuse(http.StatusUnprocessableEntity, "bad_picture", "This picture cannot be sent: "+err.Error()+".")
	}
	name, err := s.pictures.keep(device, bytes.Clone(data))
	if err != nil {
		slog.Warn("web: a picture", "err", err)
		return refuse(http.StatusInternalServerError, "internal", "The picture could not be kept: the disk may be full.")
	}
	answer(w, http.StatusCreated, map[string]string{"name": name})
	return nil
}

// withPictures is the text of a prompt with n pictures, marked as in the
// terminal. They are counted here: such a mark that somebody typed is text.
func withPictures(text string, n int) string {
	marks := make([]string, n)
	for i := range marks {
		marks[i] = "[Image #" + strconv.Itoa(i+1) + "]"
	}
	return strings.TrimSpace(text + "\n" + strings.Join(marks, " "))
}

// blind says that the conversation's model takes no pictures, when that is
// known.
func (s *Server) blind(ctx context.Context, session, agent string) error {
	if name := s.api.BlindModel(ctx, session, agent); name != "" {
		return refuse(http.StatusConflict, "no_pictures", "The model "+visible(name)+" cannot see pictures, so nothing was sent.")
	}
	return nil
}
