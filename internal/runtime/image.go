package runtime

// Images the model can see (PRD-073). view_image (and read,
// where the file tools are on) recognises them by their first bytes, keeps a copy in images/ of the session's state folder and puts a
// reference in the transcript; the data joins the messages only when a
// request is built.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

const (
	// MaxImageBytes is 5 MB in base64, the lowest limit Anthropic documents.
	MaxImageBytes = 3_750_000
	maxImageSide  = 8000
	// maxSentImages and maxSentBytes bound the images of one request. The
	// second is 20 MB in base64: requests as a whole are limited too.
	maxSentImages = 20
	maxSentBytes  = 15_000_000
	// keptImages is how many stay when the older ones are dropped. It is well
	// below the limit, so the cached prefix changes seldom.
	keptImages = 11
)

// ImageGoneText stands for an image whose copy is missing.
const (
	imageRefusedText = "[image taken out: the provider refused its size; make a smaller copy with bash and open that]"
	imageDroppedText = "[image not sent again: open it again if you need it]"
	ImageGoneText    = "[image no longer available]"
)

// ImageRef is an image in the transcript: what it is, and the name of its
// copy.
type ImageRef struct {
	SHA256    string `json:"sha256"`
	MediaType string `json:"media_type"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Bytes     int    `json:"bytes"`
	Pages     int    `json:"pages,omitempty"` // of a PDF file, which has no sides
	// From is what it was before it was made smaller, for the model to read.
	From string `json:"from,omitempty"`
	// Refused is set once the provider would not take it for its size.
	Refused bool `json:"refused,omitempty"`

	// behind is set on the copies that requests are built from: another
	// image of the same entry comes before this one.
	behind bool
}

func (r ImageRef) String() string {
	if r.MediaType == model.PDFType {
		return fmt.Sprintf("%d %s, %s", r.Pages, pluralWord(r.Pages, "page", "pages"), humanBytes(r.Bytes))
	}
	s := fmt.Sprintf("%s, %d×%d, %s", r.MediaType, r.Width, r.Height, humanBytes(r.Bytes))
	if r.From != "" {
		s += ", made smaller; it was " + r.From
	}
	return s
}

// tokens is Anthropic's formula and its highest value. The entry may come
// from the model, so its numbers are not trusted.
func (r ImageRef) tokens() int {
	if r.MediaType == model.PDFType {
		return min(max(r.Pages, 1), maxWholePages) * pdfPageTokens
	}
	side := func(n int) int { return (min(max(n, 1), maxImageSide) + 27) / 28 }
	return min(side(r.Width)*side(r.Height), 4784)
}

// imageKind is the media type data starts like, "" for none of the four.
func imageKind(data []byte) string {
	has := func(at int, s string) bool { return len(data) >= at+len(s) && string(data[at:at+len(s)]) == s }
	switch {
	case has(0, "\x89PNG\r\n\x1a\n"):
		return "image/png"
	case has(0, "\xff\xd8\xff"):
		return "image/jpeg"
	case has(0, "GIF87a"), has(0, "GIF89a"):
		return "image/gif"
	case has(0, "RIFF") && has(8, "WEBP"):
		return "image/webp"
	}
	return ""
}

// imageSize reads width and height from an image's header, 0 when it has
// none. The standard decoders have no WebP and add 160 KB to the binary.
func imageSize(data []byte) (w, h int) {
	be, le := binary.BigEndian, binary.LittleEndian
	switch imageKind(data) {
	case "image/png":
		if len(data) >= 24 && string(data[12:16]) == "IHDR" {
			return int(be.Uint32(data[16:])), int(be.Uint32(data[20:]))
		}
	case "image/gif":
		if len(data) >= 10 {
			return int(le.Uint16(data[6:])), int(le.Uint16(data[8:]))
		}
	case "image/jpeg":
		for i := 2; i+9 <= len(data) && data[i] == 0xff; {
			switch m := data[i+1]; {
			case m == 0xff: // padding
				i++
			case m >= 0xc0 && m <= 0xcf && m != 0xc4 && m != 0xc8 && m != 0xcc:
				return int(be.Uint16(data[i+7:])), int(be.Uint16(data[i+5:]))
			default:
				i += 2 + max(2, int(be.Uint16(data[i+2:])))
			}
		}
	case "image/webp":
		if len(data) < 30 {
			return 0, 0
		}
		switch string(data[12:16]) {
		case "VP8 ":
			if string(data[23:26]) == "\x9d\x01\x2a" {
				return int(le.Uint16(data[26:])) & 0x3fff, int(le.Uint16(data[28:])) & 0x3fff
			}
		case "VP8L":
			if data[20] == 0x2f {
				b := le.Uint32(data[21:])
				return int(b&0x3fff) + 1, int(b>>14&0x3fff) + 1
			}
		case "VP8X":
			u24 := func(at int) int { return int(data[at]) | int(data[at+1])<<8 | int(data[at+2])<<16 }
			return u24(24) + 1, u24(27) + 1
		}
	}
	return 0, 0
}

const smallerCopy = "make a smaller copy with bash and open that"

// describeImage checks an image against the limits.
func describeImage(data []byte) (ImageRef, error) {
	r := ImageRef{MediaType: imageKind(data), Bytes: len(data)}
	r.Width, r.Height = imageSize(data)
	switch {
	case r.Width <= 0 || r.Height <= 0:
		return r, errs.Errorf("it starts like %s but is damaged or incomplete", r.MediaType)
	case r.Bytes > MaxImageBytes:
		return r, errs.Errorf("the image has %d bytes and the limit is %d; %s", r.Bytes, MaxImageBytes, smallerCopy)
	case r.Width > maxImageSide || r.Height > maxImageSide:
		return r, errs.Errorf("the image is %d×%d and the limit is %d pixels a side; %s", r.Width, r.Height, maxImageSide, smallerCopy)
	}
	sum := sha256.Sum256(data)
	r.SHA256 = hex.EncodeToString(sum[:])
	return r, nil
}

// CheckImage says why an image cannot be sent, not even made smaller.
func CheckImage(data []byte) error {
	if imageKind(data) == "" {
		return errors.New("it is not a PNG, JPEG, GIF or WebP image")
	}
	ref, err := describeImage(data)
	if err != nil {
		err = tooLarge(data, ref, err)
	}
	if err != nil {
		why, _, _ := strings.Cut(err.Error(), ";") // the rest is advice for the model
		return errors.New(why)
	}
	return nil
}

// KeepImage stores an image in state, a session's state folder, for a prompt.
func KeepImage(state string, data []byte) (ImageRef, error) {
	if err := CheckImage(data); err != nil {
		return ImageRef{}, err
	}
	data, ref, err := fitImage(data)
	if err != nil {
		return ref, err
	}
	return ref, storeImage(filepath.Join(state, "images"), ref, data)
}

// imageResult is the answer to a call that opens an image.
func imageResult(ws *Workspace, path string, data []byte) toolResult {
	data, ref, err := fitImage(data)
	if err != nil {
		return errorResult("cannot show %q: %v", path, err)
	}
	if err := storeImage(imageDir(ws), ref, data); err != nil {
		return errorResult("cannot keep a copy of %q: %v", path, err)
	}
	return toolResult{Data: map[string]any{"path": path, "image": ref.String()}, images: []ImageRef{ref}}
}

// imageDir is images/ in the session's state folder.
func imageDir(ws *Workspace) string { return filepath.Join(filepath.Dir(ws.Memory), "images") }

// storing keeps two calls for one image apart: Windows refuses to replace a
// file that another call has open.
var storing sync.Mutex

func storeImage(dir string, ref ImageRef, data []byte) error {
	storing.Lock()
	defer storing.Unlock()
	if _, _, ok := loadImage(dir, ref); ok {
		return nil // read before
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".image-*.tmp") // mode 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = disk.Rename(tmp.Name(), filepath.Join(dir, ref.SHA256))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// loadImage reads the copy ref names. The model can edit its transcript, so
// ref proves nothing: only a file in dir whose content has that hash and is
// an image within the limits is returned.
func loadImage(dir string, ref ImageRef) (data []byte, kind string, ok bool) {
	if b, err := hex.DecodeString(ref.SHA256); err != nil || len(b) != sha256.Size {
		return nil, "", false
	}
	path := filepath.Join(dir, ref.SHA256)
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != int64(ref.Bytes) || fi.Size() > MaxImageBytes {
		return nil, "", false
	}
	if data, err = os.ReadFile(path); err != nil {
		return nil, "", false
	}
	var got ImageRef
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		got = describePDF(data)
	} else {
		got, err = describeImage(data)
	}
	if err != nil || got.SHA256 != ref.SHA256 {
		return nil, "", false
	}
	return data, got.MediaType, true
}

// CopyImages copies the images entries refer to from one session's state
// folder to another's, for a branched conversation. What is missing or is
// not what its entry says is left out.
func CopyImages(from, to string, entries []map[string]any) error {
	for _, e := range entries {
		if e["images"] == nil {
			continue
		}
		raw, err := json.Marshal(e["images"])
		if err != nil {
			return err
		}
		var refs []ImageRef
		if json.Unmarshal(raw, &refs) != nil {
			continue
		}
		if err := copyImages(from, to, refs); err != nil {
			return err
		}
	}
	return nil
}

func copyImages(from, to string, refs []ImageRef) error {
	for _, ref := range refs {
		if data, _, ok := loadImage(filepath.Join(from, "images"), ref); ok {
			if err := storeImage(filepath.Join(to, "images"), ref, data); err != nil {
				return err
			}
		}
	}
	return nil
}

// entryImages are the images of an entry that go to the model.
func entryImages(e TranscriptEntry) []ImageRef {
	if e.Role != model.RoleTool && e.Role != model.RoleUser {
		return nil
	}
	refs := slices.DeleteFunc(slices.Clone(e.Images), func(r ImageRef) bool { return r.Refused })
	for i := range refs {
		refs[i].behind = i > 0
	}
	return refs
}

// refuseImages takes the pictures of the newest entry that sends some out of
// the requests from now on. It is false when there are none.
func (t *Transcript) refuseImages() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := len(t.entries) - 1; i >= 0; i-- {
		if len(entryImages(t.entries[i])) == 0 {
			continue
		}
		images := slices.Clone(t.entries[i].Images)
		for j := range images {
			images[j].Refused = true
		}
		t.entries[i].Images = images
		t.reencodeLocked(i)
		return true
	}
	return false
}

// firstSentImage is how many of the oldest images are left out of a request.
// It replays the conversation, so a request drops what the one before it did
// until the limit is met again. The newest entry's stay: the model has not
// seen those.
func firstSentImage(refs []ImageRef) int {
	first, sum, entry := 0, 0, 0
	for i, r := range refs {
		if !r.behind {
			entry = i
		}
		sum += r.Bytes
		if i+1-first <= maxSentImages && sum <= maxSentBytes {
			continue
		}
		for first < entry && (i+1-first > keptImages || sum > maxSentBytes/2) {
			sum -= refs[first].Bytes
			first++
		}
	}
	return first
}

// imageBytes is what the images of entries add to a size in bytes that
// stands in for tokens (EstimateTokens).
func imageBytes(entries []TranscriptEntry) int {
	var refs []ImageRef
	for _, e := range entries {
		refs = append(refs, entryImages(e)...)
	}
	n := 0
	for _, r := range refs[firstSentImage(refs):] {
		n += 4 * r.tokens()
	}
	return n
}

// ImageBytes is imageBytes of the whole transcript.
func (t *Transcript) ImageBytes() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return imageBytes(t.entries)
}

// attachImages adds to msgs, the transcript's messages, the images to send.
func (st *runState) attachImages(msgs []model.Message) {
	type placed struct {
		at  int
		ref ImageRef
	}
	var all []placed
	var refs []ImageRef
	st.tr.mu.Lock()
	for i, e := range st.tr.entries[:min(len(msgs), len(st.tr.entries))] {
		if slices.ContainsFunc(e.Images, func(r ImageRef) bool { return r.Refused }) {
			msgs[i].Content = model.JoinLine(msgs[i].Content, imageRefusedText)
		}
		for _, r := range entryImages(e) {
			all, refs = append(all, placed{i, r}), append(refs, r)
		}
	}
	st.tr.mu.Unlock()
	if len(all) == 0 {
		return
	}
	first := firstSentImage(refs)
	sent := make(map[string]model.Image, len(all)-first)
	for i, p := range all {
		m := &msgs[p.at]
		if i < first {
			m.Content = model.JoinLine(m.Content, imageDroppedText)
			continue
		}
		img, ok := st.images[p.ref.SHA256]
		if !ok {
			var data []byte
			if data, img.MediaType, ok = loadImage(imageDir(st.ws), p.ref); ok {
				img.Data = base64.StdEncoding.EncodeToString(data)
			}
		}
		if !ok {
			m.Content = model.JoinLine(m.Content, ImageGoneText)
			continue
		}
		sent[p.ref.SHA256] = img
		m.Images = append(m.Images, img)
	}
	st.images = sent
}

// namedImage finds path among the files the person named in the prompt; named
// is false when it is not there. The answer is the path the person wrote, so
// the exception opens no other file, and the file itself must not be a link.
// The caller checks the sandbox and the rules as for any file.
func namedImage(cfg *Config, path string) (abs string, named bool, err error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, rest)
		}
	}
	// macOS puts a narrow no-break space in the names of screenshots, and
	// models write a plain one.
	plain := strings.NewReplacer("\u202f", " ", "\u00a0", " ").Replace
	i := slices.Index(cfg.NamedFiles, filepath.Clean(path))
	if i < 0 {
		i = slices.IndexFunc(cfg.NamedFiles, func(p string) bool { return plain(p) == plain(filepath.Clean(path)) })
	}
	if i < 0 {
		return "", false, nil
	}
	abs = cfg.NamedFiles[i]
	if s := filepath.ToSlash(abs); strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/net/") {
		// Looking there can reach another computer; on Windows it sends it
		// the person's credentials.
		return "", true, errors.New("it is on the network; copy it to this computer first")
	}
	if rel, err := filepath.Rel(cfg.Workspace, abs); err == nil && within(cfg.Workspace, abs) {
		abs, err = resolveInside(cfg.Workspace, rel) // in the project, its rules hold
		return abs, true, err
	}
	if fi, err := os.Lstat(abs); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", true, errors.New("it is a link to another file; only the file the user named may be opened")
	}
	return abs, true, nil
}

const viewImageDescription = `Look at an image file (PNG, JPEG, GIF or WebP), a PDF file or a Jupyter notebook in the workspace: you see the picture, the pages, or the cells with their outputs. Use it for screenshots, designs, charts and documents; read text files with bash. A PDF file of more than 10 pages opens in parts, with pages. A file outside the workspace opens only when the user's prompt of this turn gives its full path; copy any other into the workspace first.`

// viewImageName is Codex's name for the tool.
const viewImageName = "view_image"

// imageTool shows pictures, PDF files and notebooks. The agent works on files with
// bash, which cannot show them. For permission rules, hooks and agent files it
// is Claude Code's Read (ruleCovers, hooks.ToolName).
func (e *EngineImpl) imageTool(cfg *Config, ws *Workspace) tool {
	return tool{
		schema: model.ToolSchema{
			Name:        viewImageName,
			Description: viewImageDescription,
			Parameters: objectSchema(map[string]any{
				"path":   stringSchema("The file, relative to the workspace root, or the full path the user gave."),
				"pages":  stringSchema("Of a PDF file: one page or a range, such as \"3\" or \"1-5\", at most 20 pages."),
				"offset": typeSchema("integer", "Of a notebook too large to open whole: the cell to start at, counting from 1."),
				"limit":  typeSchema("integer", "Of a notebook too large to open whole: how many cells."),
			}, "path"),
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args viewArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			data, refused := e.openForRead(ctx, cfg, ws, viewImageName, args.Path, documentLimit(args.Path))
			if refused != nil {
				return *refused
			}
			return e.showDocument(ctx, cfg, ws, &args, data)
		},
	}
}
