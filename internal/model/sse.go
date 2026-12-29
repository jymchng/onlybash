package model

// A shared SSE line reader: it hands out the bytes after "data:" from the
// buffered reader without copying each line into a string, so the provider
// decoders can unmarshal straight from the buffer (PRD-039).

import (
	"bufio"
	"bytes"
	"io"

	"github.com/jymchng/onlybash/internal/errs"
)

// maxStream bounds one whole answer of a provider: its text is kept until the
// end. A variable for tests.
var maxStream = 256 << 20

// sseReader reads Server-Sent Events lines from a stream, reusing its buffer.
type sseReader struct {
	br   *bufio.Reader
	buf  []byte
	done bool
	all  int // the bytes of the whole stream so far
	// touch, when set, runs for every line read (the idle timer's reset).
	touch func()
}

func newSSEReader(r io.Reader) *sseReader {
	return newSSEReaderFrom(bufio.NewReaderSize(r, 64<<10))
}

func newSSEReaderFrom(br *bufio.Reader) *sseReader { return &sseReader{br: br} }

// next returns the trimmed payload of the next data line (nil for lines to
// skip) or io.EOF. A line longer than maxLine fails with bufio.ErrTooLong, as
// bufio.Scanner does today.
func (s *sseReader) next(maxLine int) ([]byte, error) {
	for {
		line, err := s.readLine(maxLine)
		if err != nil {
			return nil, err
		}
		if s.touch != nil {
			s.touch()
		}
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(line[len("data:"):])
		if len(payload) == 0 {
			continue
		}
		return payload, nil
	}
}

// readLine returns one line without its line ending. The returned slice is
// valid until the next call.
func (s *sseReader) readLine(maxLine int) ([]byte, error) {
	if s.done {
		return nil, io.EOF
	}
	s.buf = s.buf[:0]
	for {
		frag, err := s.br.ReadSlice('\n')
		s.buf = append(s.buf, frag...)
		switch err {
		case nil:
		case bufio.ErrBufferFull:
			if len(s.buf) > maxLine+2 { // room for \r\n
				return nil, bufio.ErrTooLong
			}
			continue
		case io.EOF:
			s.done = true
			if len(s.buf) == 0 {
				return nil, io.EOF
			}
		default:
			return nil, err
		}
		break
	}
	if s.all += len(s.buf); s.all > maxStream {
		return nil, errs.Errorf("the answer is larger than %d MB; it was not read further", maxStream>>20)
	}
	line := bytes.TrimSuffix(s.buf, []byte("\n"))
	line = bytes.TrimSuffix(line, []byte("\r"))
	if len(line) > maxLine {
		return nil, bufio.ErrTooLong
	}
	return line, nil
}
