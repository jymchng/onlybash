package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/skills"
)

// searchBlock is how much of a file is read before the search looks at
// whether it is still wanted.
const searchBlock = 256 << 10

// matchContext bounds the text of a match, in characters: long lines are
// cut around what matched.
const (
	matchContext = 240
	matchLead    = 80
)

// TranscriptMatch is the first line of a transcript that has the phrase.
type TranscriptMatch struct {
	Role string // user or assistant
	Text string
}

// TranscriptSearch looks for one phrase in transcript files (PRD-077). It is
// for one goroutine.
type TranscriptSearch struct {
	phrase string
	raw    []byte // what a file must have as raw bytes; empty when unknown
	wide   bool   // raw is not all ASCII
	buf    []byte
	// Seen looks only at what the person sees of a prompt, not at what the run
	// added to it for the model.
	Seen bool
	// Bytes is how much was read so far.
	Bytes int64
}

// NewTranscriptSearch prepares a search. Upper and lower case are alike.
func NewTranscriptSearch(phrase string) *TranscriptSearch {
	s := &TranscriptSearch{phrase: foldCase(strings.TrimSpace(phrase))}
	s.raw = rawPart(s.phrase)
	s.wide = bytes.ContainsFunc(s.raw, func(r rune) bool { return r >= utf8.RuneSelf })
	s.buf = make([]byte, searchBlock+s.overlap())
	return s
}

// foldCase lowers s, one character for one. The two characters whose small
// form is an ASCII letter stay, so that rawPart finds all that matches.
func foldCase(s string) string { return strings.Map(foldRune, s) }

func foldRune(r rune) rune {
	if r == 'İ' || r == '\u212a' { // Kelvin sign
		return r
	}
	return unicode.ToLower(r)
}

// rawPart is the longest part of a folded phrase that JSON holds as it is,
// apart from upper case and from the \u escapes foreignEscape finds.
func rawPart(phrase string) []byte {
	best := ""
	for _, part := range strings.FieldsFunc(phrase, func(r rune) bool {
		if r < utf8.RuneSelf {
			return r < ' ' || r > '~' || strings.ContainsRune(`"\/<>&'+`, r)
		}
		// foldBlock works in place, so every form must be as long.
		for o := unicode.SimpleFold(r); o != r; o = unicode.SimpleFold(o) {
			if foldRune(o) == r && utf8.RuneLen(o) != utf8.RuneLen(r) {
				return true
			}
		}
		return !unicode.IsPrint(r)
	}) {
		if len(part) > len(best) {
			best = part
		}
	}
	return []byte(best)
}

// File returns the first match in the transcript at path, or nil. A file
// that has the phrase and is no transcript is an error.
func (s *TranscriptSearch) File(ctx context.Context, path string) (*TranscriptMatch, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := &searchReader{ctx: ctx, r: f, n: &s.Bytes}
	if len(s.raw) > 0 {
		// Most files end here, and this is many times faster than decoding.
		if found, err := s.hasRaw(r); err != nil || !found {
			return nil, err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	}
	m, err := s.decode(json.NewDecoder(r))
	if err != nil && ctx.Err() == nil {
		return nil, errs.Errorf("transcript is damaged: %w", err)
	}
	return m, err
}

// overlap is how much of a block is looked at again with the next one.
func (s *TranscriptSearch) overlap() int { return max(len(s.raw), len(`\u0000`)) - 1 }

// foldBlock lowers a block in place.
func foldBlock(b []byte, wide bool) {
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c-'A' < 26 {
			b[i] = c + 'a' - 'A'
		} else if wide && c >= utf8.RuneSelf {
			r, n := utf8.DecodeRune(b[i:])
			if low := foldRune(r); low != r && utf8.RuneLen(low) == n {
				utf8.EncodeRune(b[i:], low)
			}
			i += n - 1
		}
	}
}

// foreignEscape reports a \u escape of a character that this program writes
// as it is: another program wrote the file, and may have escaped the phrase.
func foreignEscape(b []byte) bool {
	for {
		i := bytes.Index(b, []byte(`\u`))
		if i < 0 || len(b) < i+6 {
			return false
		}
		if b = b[i+2:]; !bytes.HasPrefix(b, []byte("00")) && !bytes.HasPrefix(b, []byte("202")) || b[2] >= '8' && b[0] == '0' && b[1] == '0' {
			return true
		}
	}
}

func (s *TranscriptSearch) hasRaw(r io.Reader) (bool, error) {
	kept := 0 // the end of the last block, where a match may have begun
	for {
		n, err := r.Read(s.buf[kept : kept+searchBlock])
		have := s.buf[:kept+n]
		foldBlock(have, s.wide) // again for a character cut in two
		if bytes.Contains(have, s.raw) || s.wide && foreignEscape(have) {
			return true, nil
		}
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		kept = copy(s.buf, have[max(0, len(have)-s.overlap()):])
	}
}

// decode reads either form of a transcript: an object with entries, or the
// bare array a model may write.
func (s *TranscriptSearch) decode(dec *json.Decoder) (*TranscriptMatch, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if t == json.Delim('[') {
		return s.entries(dec)
	}
	if t != json.Delim('{') {
		return nil, errs.Errorf("it starts with %v", t)
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if key != "entries" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
			continue
		}
		switch t, err := dec.Token(); {
		case err != nil:
			return nil, err
		case t == nil: // null
		case t != json.Delim('['):
			return nil, errs.Errorf("its entries are %v", t)
		default:
			if m, err := s.entries(dec); m != nil || err != nil {
				return m, err
			}
		}
	}
	_, err = dec.Token()
	return nil, err
}

func (s *TranscriptSearch) entries(dec *json.Decoder) (*TranscriptMatch, error) {
	for dec.More() {
		var e struct {
			Role    string `json:"role"`
			Content string `json:"content"`
			Shown   *core.Shown
			// As in TranscriptEntry.
			MentionBytes *int `json:"mention_bytes"`
			CommandBytes *int `json:"command_bytes"`
		}
		if err := dec.Decode(&e); err != nil {
			return nil, err
		}
		if e.Role != "user" && e.Role != "assistant" {
			continue
		}
		var text string
		var ok bool
		switch {
		case s.Seen && e.Role == "user":
			seen := skills.ShownOf(e.Content, e.Shown, e.MentionBytes, e.CommandBytes).Text
			if e.Shown != nil || !AddedForModel(seen) {
				text, ok = s.line(seen)
			}
		case e.Shown != nil:
			text, ok = s.line(e.Shown.Text) // before the notes for the model
		}
		if !ok && (!s.Seen || e.Role != "user") {
			text, ok = s.line(e.Content)
		}
		if ok {
			return &TranscriptMatch{Role: e.Role, Text: text}, nil
		}
	}
	_, err := dec.Token()
	return nil, err
}

// line returns the first line of content that has the phrase, cut around it.
func (s *TranscriptSearch) line(content string) (string, bool) {
	if s.phrase == "" {
		return "", false
	}
	for line := range strings.Lines(content) {
		folded := foldCase(line)
		i := strings.Index(folded, s.phrase)
		if i < 0 {
			continue
		}
		r := []rune(line)
		start := max(0, utf8.RuneCountInString(folded[:i])-matchLead)
		return strings.TrimSpace(string(r[start:min(len(r), start+matchContext)])), true
	}
	return "", false
}

// AddedForModel reports whether a user entry of a version that wrote nothing
// down about it was not typed by anybody.
func AddedForModel(text string) bool {
	return strings.HasPrefix(text, "<system-reminder>") || strings.HasPrefix(text, "<task-notification>")
}

// searchReader counts what is read and stops when the search is over.
type searchReader struct {
	ctx context.Context
	r   io.Reader
	n   *int64
}

func (r *searchReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(p[:min(len(p), searchBlock)])
	*r.n += int64(n)
	return n, err
}
