package tui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/errs"
)

const (
	streamLineMax = 16 << 20 // the longest line of stream-json input
	streamWaiting = 32 << 20 // so much waits for its turn before reading stops
)

// streamMessage is a user message of stream-json input.
type streamMessage struct {
	text     string
	pictures [][]byte
	raw      map[string]any // all of it, for --replay-user-messages
	err      error          // why it cannot be sent
	last     bool           // nothing after it was read
	id       string         // the uuid that the program gave it
	size     int
}

// streamQueue holds the messages that came while a turn ran.
type streamQueue struct {
	_ [0]func()

	mu     sync.Mutex
	change *sync.Cond
	wait   []*streamMessage
	size   int
	busy   bool // the one taken last is being run
	closed bool // no more will come
	ended  bool // nobody takes one any more
}

func newStreamQueue(ctx context.Context) *streamQueue {
	q := &streamQueue{}
	q.change = sync.NewCond(&q.mu)
	context.AfterFunc(ctx, func() {
		q.mu.Lock()
		q.ended = true
		q.mu.Unlock()
		q.change.Broadcast()
	})
	return q
}

func (q *streamQueue) put(m *streamMessage) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for !q.ended && len(q.wait) > 0 && q.size+m.size > streamWaiting {
		q.change.Wait()
	}
	q.wait = append(q.wait, m)
	q.size += m.size
	q.change.Broadcast()
}

// next is the oldest message, nil when there is none and none will come.
func (q *streamQueue) next() *streamMessage {
	q.mu.Lock()
	defer q.mu.Unlock()
	for !q.ended && !q.closed && len(q.wait) == 0 {
		q.change.Wait()
	}
	if q.ended || len(q.wait) == 0 {
		return nil
	}
	m := q.wait[0]
	q.wait, q.busy = q.wait[1:], true
	q.size -= m.size
	q.change.Broadcast()
	return m
}

func (q *streamQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.change.Broadcast()
}

// read puts the messages of in into the queue until in or ctx ends.
func (q *streamQueue) read(ctx context.Context, o *Options, h *hostControl, in io.Reader) {
	defer h.inputEnded()
	defer q.close()
	r := bufio.NewReaderSize(in, 64<<10)
	var unknown []string
	for n := 1; ctx.Err() == nil; n++ {
		line, err := streamLine(r)
		line = bytes.TrimSpace(line)
		var fields map[string]json.RawMessage
		switch {
		case err == io.EOF && len(line) == 0:
			return
		case err != nil && err != io.EOF:
			q.put(&streamMessage{err: errs.Errorf("stream-json input: line %d %v. Nothing after it was read", n, err), last: true})
			return
		case len(line) == 0:
			continue
		}
		if bad := json.Unmarshal(line, &fields); bad != nil || fields == nil {
			if bad == nil {
				bad = errors.New("null")
			}
			q.put(&streamMessage{err: errs.Errorf("stream-json input: line %d is not JSON of a message (%v). Nothing after it was read", n, bad), last: true})
			return
		}
		var kind string
		_ = json.Unmarshal(fields["type"], &kind)
		switch kind {
		case "user":
		case "control_request":
			h.request(line)
			continue
		case "control_response":
			h.response(line)
			continue
		default: // what a later version may send
			if kind = truncate(oneLine(kind), 60); len(unknown) < 10 && !slices.Contains(unknown, kind) {
				unknown = append(unknown, kind)
				fmt.Fprintf(errOut(o), "onlybash: stream-json input: lines of type %q are not known and left out\n", kind)
			}
			continue
		}
		m := streamedMessage(line)
		_ = json.Unmarshal(fields["uuid"], &m.id)
		if m.err != nil {
			m.err = errs.Errorf("stream-json input: line %d %v", n, m.err)
		} else if o.ReplayUserMessages {
			_ = json.Unmarshal(line, &m.raw)
		}
		q.put(m)
	}
}

// streamLine reads one line. What is longer than streamLineMax is not kept.
func streamLine(r *bufio.Reader) (line []byte, err error) {
	for {
		part, err := r.ReadSlice('\n')
		if len(line)+len(part) > streamLineMax+1 {
			return nil, errs.Errorf("is longer than %d MB", streamLineMax>>20)
		}
		if line = append(line, part...); err != bufio.ErrBufferFull {
			if err != nil && err != io.EOF {
				err = errs.Errorf("could not be read: %w", err)
			}
			return line, err
		}
	}
}

// streamedMessage reads a line of type user: content is a string or a list of
// parts, whose texts are joined. A picture stands in the text by its number.
func streamedMessage(line []byte) *streamMessage {
	m := &streamMessage{size: len(line)}
	var msg struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	const kinds = "has a message without content that is a string or a list of parts"
	if json.Unmarshal(line, &msg) != nil {
		m.err = errors.New(kinds)
		return m
	}
	var parts []struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Source struct {
			Type string `json:"type"`
			Kind string `json:"media_type"`
			Data []byte `json:"data"`
		} `json:"source"`
	}
	if json.Unmarshal(msg.Message.Content, &m.text) != nil {
		if err := json.Unmarshal(msg.Message.Content, &parts); err != nil {
			if m.err = errors.New(kinds); errors.As(err, new(base64.CorruptInputError)) {
				m.err = errors.New("has a picture whose data is not base64")
			}
			return m
		}
	}
	var texts []string
	for _, p := range parts {
		switch {
		case p.Type == "text":
			texts = append(texts, p.Text)
		case p.Type != "image":
			m.err = errs.Errorf("has a part of type %q; text and image can be sent", truncate(p.Type, 60))
			return m
		case p.Source.Type != "base64" || !slices.Contains(pictureTypes, p.Source.Kind) || len(p.Source.Data) == 0:
			m.err = errs.Errorf("has an image that cannot be sent: its source must be base64 data of the type %s", strings.Join(pictureTypes, ", "))
			return m
		default:
			m.pictures = append(m.pictures, p.Source.Data)
			texts = append(texts, imageToken(len(m.pictures)))
		}
	}
	if len(texts) > 0 {
		m.text = strings.Join(texts, "\n")
	}
	if m.text = strings.TrimSpace(m.text); m.text == "" {
		m.err = errors.New("has no text")
	}
	return m
}
