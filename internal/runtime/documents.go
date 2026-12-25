package runtime

// PDF files and notebooks (card P17). A short PDF goes to the model whole
// where the provider takes one; otherwise its pages are drawn by pdftoppm. A
// notebook is given as text, with its pictures.

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
)

const (
	maxDocumentBytes = 100 << 20 // of a file that pages or cells are taken from
	maxWholePages    = 10        // Claude Code reads a longer PDF in ranges
	maxCallPages     = 20
	pdfPageTokens    = 3000 // Anthropic's highest value for a page
)

// viewArgs is the argument object for view_image.
type viewArgs struct {
	Path   string `json:"path"`
	Pages  string `json:"pages,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// document is what a call or a mention gets of a picture, a PDF or a notebook.
type document struct {
	about  string // for people and the model: "pages 2-5 of 23"
	text   string // a notebook's cells
	images []ImageRef
}

// documentKind is "pdf" or "ipynb" by the name of a file, "image" for a
// picture's, else "".
func documentKind(path string) string {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".pdf", ".ipynb":
		return ext[1:]
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return "image"
	}
	return ""
}

// documentLimit is how large a file of that name may be.
func documentLimit(path string) int64 {
	if k := documentKind(path); k == "pdf" || k == "ipynb" {
		return maxDocumentBytes
	}
	return MaxImageBytes
}

// openDocument makes of data, the file path, what the model gets.
func (e *EngineImpl) openDocument(ctx context.Context, cfg *Config, ws *Workspace, args *viewArgs, data []byte, room int) (*document, error) {
	switch {
	case imageKind(data) != "":
		ref, err := keepPicture(ws, data)
		return &document{about: ref.String(), images: []ImageRef{ref}}, err
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return openPDF(ctx, cfg, ws, args.Pages, data)
	case documentKind(args.Path) == "ipynb":
		return openNotebook(ws, args, data, room)
	}
	return nil, errors.New("it is not a PNG, JPEG, GIF or WebP image, a PDF file or a notebook; read other files with bash")
}

// pageRange reads "3" or "1-5".
func pageRange(s string) (first, last int, err error) {
	from, to, two := strings.Cut(s, "-")
	if !two {
		to = from
	}
	first, err = strconv.Atoi(strings.TrimSpace(from))
	last, err2 := strconv.Atoi(strings.TrimSpace(to))
	switch {
	case err != nil || err2 != nil || first < 1 || last < first:
		return 0, 0, errs.Errorf("pages is %q; give one page or one range, such as \"3\" or \"1-5\", and open others with a call of their own", s)
	case last-first >= maxCallPages:
		return 0, 0, errs.Errorf("pages %s are more than %d; open them in several calls", s, maxCallPages)
	}
	return first, last, nil
}

func openPDF(ctx context.Context, cfg *Config, ws *Workspace, pages string, data []byte) (*document, error) {
	count := countPages(data)
	total := " of " + strconv.Itoa(count)
	if count == 0 {
		total = ", page count unknown"
	}
	first, last := 1, count
	if pages != "" {
		var err error
		if first, last, err = pageRange(pages); err != nil {
			return nil, err
		}
	} else if count == 0 || count > maxWholePages {
		long := "it has " + strconv.Itoa(count) + " pages"
		if count == 0 {
			long = "its page count is unknown"
		}
		return nil, errs.Errorf("%s; open a part with view_image and pages, such as \"1-5\", at most %d at a time", long, maxCallPages)
	} else if len(data) <= MaxImageBytes && cfg.Provider != nil && cfg.Provider.Name() == "anthropic" {
		ref := describePDF(data)
		ref.Pages = count
		return &document{about: ref.String(), images: []ImageRef{ref}}, storeImage(imageDir(ws), ref, data)
	}
	images, err := drawPages(ctx, cfg, ws, first, last, data)
	if err != nil {
		return nil, err
	}
	about := "page " + strconv.Itoa(first)
	if n := len(images); n > 1 {
		about = "pages " + strconv.Itoa(first) + "-" + strconv.Itoa(first+n-1)
	}
	return &document{about: about + total, images: images}, nil
}

func describePDF(data []byte) ImageRef {
	sum := sha256.Sum256(data)
	return ImageRef{SHA256: hex.EncodeToString(sum[:]), MediaType: model.PDFType, Bytes: len(data)}
}

// drawPrefix finds pdftoppm in PATH and refuses one that lies in the project:
// the working folder, or the repository around it.
const drawPrefix = `w=$(pwd -P); p=$(command -v pdftoppm) || exit 127; d=$(cd "${p%/*}" && pwd -P) || exit 127
r=$w; while [ -n "$r" ] && [ ! -e "$r/.git" ]; do r=${r%/*}; done
case "$d/" in "$w"/*|"${r:-$w}"/*) echo "the one in PATH is a file of the project, which is not used" >&2; exit 3;; esac
exec "$d/pdftoppm"`

// drawPages has pdftoppm draw the pages. It runs as a command of the agent
// does, in the sandbox if there is one, and gets the file that was checked
// rather than its path. The pictures come back the same way, so there are no
// temporary files.
func drawPages(ctx context.Context, cfg *Config, ws *Workspace, first, last int, data []byte) ([]ImageRef, error) {
	if cfg.Executor == nil {
		return nil, errors.New("no command can run here")
	}
	req := sandbox.ExecRequest{
		Command: drawPrefix + " -f " + strconv.Itoa(first) + " -l " + strconv.Itoa(last) + " -scale-to 1568 -jpeg -",
		Dir:     ws.Workspace, Stdin: string(data), Timeout: time.Minute, MaxOutput: maxSentBytes,
	}
	res, err := cfg.Executor.Exec(ctx, req)
	switch {
	case err != nil:
		return nil, errs.Errorf("pdftoppm could not be run: %w", err)
	case res.ExitCode == 127:
		return nil, errors.New("pdftoppm is not installed. Tell the user that poppler-utils is needed to show pages of a PDF file (brew install poppler, apt-get install poppler-utils)")
	case res.TimedOut:
		return nil, errors.New("pdftoppm took more than a minute; open fewer pages")
	case res.Truncated:
		return nil, errors.New("the pictures of these pages are too large together; open fewer pages")
	}
	var refs []ImageRef
	for rest := res.Stdout; rest != ""; {
		// The end of one JPEG and the start of the next: neither is found
		// inside a picture.
		page, next, more := strings.Cut(rest, "\xff\xd9\xff\xd8")
		if rest = ""; more {
			page, rest = page+"\xff\xd9", "\xff\xd8"+next
		}
		ref, err := keepPicture(ws, []byte(page))
		if err != nil {
			return nil, errs.Errorf("page %d: %w", first+len(refs), err)
		}
		refs = append(refs, ref)
	}
	if len(refs) == 0 {
		why := strings.TrimSpace(res.Stderr)
		if len(why) > 500 {
			why = why[:500]
		}
		return nil, errs.Errorf("pdftoppm showed no page: %s", strings.ToValidUTF8(why, "?"))
	}
	return refs, nil
}

func keepPicture(ws *Workspace, data []byte) (ImageRef, error) {
	if imageKind(data) == "" {
		return ImageRef{}, errors.New("not a picture")
	}
	ref, err := describeImage(data)
	if err != nil {
		return ref, err
	}
	return ref, storeImage(imageDir(ws), ref, data)
}

// pageObjects counts "/Type /Page" in a part of a PDF file.
func pageObjects(data []byte) (n int) {
	for {
		_, rest, ok := bytes.Cut(data, []byte("/Type"))
		if !ok {
			return n
		}
		data = bytes.TrimLeft(rest, " \t\r\n")
		if after, ok := bytes.CutPrefix(data, []byte("/Page")); ok && (len(after) == 0 || bytes.IndexByte([]byte(" \t\r\n/<>[("), after[0]) >= 0) {
			n++
		}
	}
}

// countPages counts the pages in a PDF file, also those listed in its
// compressed object streams. 0 is unknown, as in a file with a password. A
// file that was changed may have old pages in it, which count too.
func countPages(data []byte) (n int) {
	for room := int64(64 << 20); room > 0; {
		head, rest, ok := bytes.Cut(data, []byte("/ObjStm"))
		n += pageObjects(head)
		_, body, packed := bytes.Cut(rest, []byte("stream"))
		if data = rest; !ok {
			break
		}
		if body = bytes.TrimLeft(body, "\r\n"); !packed || len(body) < 2 {
			continue
		}
		// Behind the two bytes of zlib's header. An error leaves what came before it.
		r := bytes.NewReader(body[2:])
		plain, _ := io.ReadAll(io.LimitReader(flate.NewReader(r), room))
		room -= int64(len(plain))
		n += pageObjects(plain)
		data = body[len(body)-r.Len():]
	}
	return n
}

// cellText is text in a notebook: a string, or a list of its lines.
type cellText string

func (t *cellText) UnmarshalJSON(b []byte) error {
	var lines []string
	if json.Unmarshal(b, &lines) == nil {
		*t = cellText(strings.Join(lines, ""))
		return nil
	}
	var s string
	_ = json.Unmarshal(b, &s) // of another type: the output says which it is
	*t = cellText(s)
	return nil
}

type notebook struct {
	Cells []struct {
		Type    string   `json:"cell_type"`
		Source  cellText `json:"source"`
		Outputs []struct {
			Type      string              `json:"output_type"`
			Text      cellText            `json:"text"`
			Data      map[string]cellText `json:"data"`
			Name      string              `json:"ename"`
			Value     string              `json:"evalue"`
			Traceback []string            `json:"traceback"`
		} `json:"outputs"`
	} `json:"cells"`
}

var colourCodes = lazyregexp.New(`\x1b\[[0-9;]*[A-Za-z]`)

// openNotebook gives the cells from args.Offset on, args.Limit of them.
func openNotebook(ws *Workspace, args *viewArgs, data []byte, room int) (*document, error) {
	var nb notebook
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\ufeff")), &nb); err != nil {
		return nil, errs.Errorf("it is not a notebook: %w", err)
	}
	total := len(nb.Cells)
	from := max(args.Offset, 1)
	if total == 0 {
		return &document{about: "no cells"}, nil
	}
	if from > total {
		return nil, errs.Errorf("the notebook has %d cells", total)
	}
	to := total
	if args.Limit > 0 {
		to = min(total, from-1+min(args.Limit, total))
	}
	doc := &document{about: "cells " + strconv.Itoa(from) + "-" + strconv.Itoa(to) + " of " + strconv.Itoa(total)}
	var b calls.Builder
	sum := 0
	for i := from; i <= to; i++ {
		c := &nb.Cells[i-1]
		b.WriteString("## Cell " + strconv.Itoa(i) + " (" + c.Type + ")\n" + string(c.Source) + "\n")
		for j := range c.Outputs {
			o := &c.Outputs[j]
			b.WriteString("### Output\n")
			text := string(o.Text)
			for _, kind := range []string{"text/plain", "text/markdown", "text/latex", "text/html"} {
				if text == "" {
					text = string(o.Data[kind])
				}
			}
			if o.Name != "" {
				if text = strings.Join(o.Traceback, "\n"); text == "" {
					text = o.Name + ": " + o.Value
				}
			}
			shown := false
			for _, kind := range []string{"image/png", "image/jpeg", "image/gif", "image/webp"} {
				coded := o.Data[kind]
				if coded == "" {
					continue
				}
				shown = true
				raw, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(coded)), ""))
				var ref ImageRef
				if len(doc.images) == maxCallPages || sum+len(raw) > maxSentBytes/2 {
					err = errors.New("too many at once, open this cell alone")
				}
				if err == nil {
					ref, err = keepPicture(ws, raw)
				}
				if err != nil {
					b.WriteString("[picture not shown: " + err.Error() + "]\n")
					continue
				}
				sum += len(raw)
				doc.images = append(doc.images, ref)
				b.WriteString("[picture " + strconv.Itoa(len(doc.images)) + ": " + ref.String() + "]\n")
			}
			if text == "" && !shown {
				text = "[" + o.Type + " without text]"
			}
			if text != "" {
				b.WriteString(strings.TrimSuffix(text, "\n") + "\n")
			}
		}
	}
	doc.text = colourCodes.ReplaceAllString(b.String(), "")
	if len(doc.text) > room {
		if to > from {
			return nil, errs.Errorf("%s have %s of text and the limit is %s; open a part with view_image, offset and limit, which count cells", doc.about, humanBytes(len(doc.text)), humanBytes(room))
		}
		doc.text, _ = truncateOutput(doc.text, room, "cell")
	}
	return doc, nil
}

// showDocument is the answer to a view_image call.
func (e *EngineImpl) showDocument(ctx context.Context, cfg *Config, ws *Workspace, args *viewArgs, data []byte) toolResult {
	doc, err := e.openDocument(ctx, cfg, ws, args, data, e.toolOutputBudget(cfg)*3/4) // JSON makes it longer
	if err != nil {
		return errorResult("cannot show %q: %v", args.Path, err)
	}
	r := toolResult{Data: map[string]any{"path": args.Path}, images: doc.images}
	if imageKind(data) != "" {
		r.Data["image"] = doc.about
		return r
	}
	r.Data["shown"] = doc.about
	if doc.text != "" {
		r.Data["content"] = doc.text
	}
	return r
}

// mentionDocument is openDocument for a file named with @.
func (e *EngineImpl) mentionDocument(ctx context.Context, cfg *Config, ws *Workspace, word, abs string) (doc *document, text, why string) {
	info, err := os.Stat(abs)
	if err != nil || !info.Mode().IsRegular() {
		return nil, "", "it cannot be read"
	}
	if limit := documentLimit(abs); info.Size() > limit {
		return nil, "", humanBytes(int(info.Size())) + ", and the limit is " + humanBytes(int(limit))
	}
	data, err := readHostFile(cfg, abs)
	if err != nil {
		return nil, "", "it cannot be read"
	}
	if doc, err = e.openDocument(ctx, cfg, ws, &viewArgs{Path: abs}, data, 4*mentionTokens); err != nil {
		return nil, "", err.Error()
	}
	return doc, "<file path=" + strconv.Quote(word) + " shown=" + strconv.Quote(doc.about) + ">\n" + doc.text + "</file>", ""
}
