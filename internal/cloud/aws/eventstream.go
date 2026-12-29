package aws

import (
	"encoding/binary"
	"hash/crc32"
	"io"

	"github.com/jymchng/onlybash/internal/errs"
)

// StreamType is the media type of what EventStream reads.
const StreamType = "application/vnd.amazon.eventstream"

// Event is one message of an event stream. Its data is valid until the next
// one is read.
type Event struct {
	Headers map[string]string // the ones that are text
	Payload []byte
}

// EventStream reads AWS's binary event stream: a length, headers and a
// payload, each message with two checksums.
type EventStream struct {
	r   io.Reader
	buf []byte
}

// NewEventStream reads the messages of r.
func NewEventStream(r io.Reader) *EventStream { return &EventStream{r: r} }

// maxEvent bounds a message; AWS's own limit for a payload is 24 MB.
const maxEvent = 25 << 20

const preludeSize, crcSize = 12, 4

// Next is the next message, io.EOF at the end of the stream, or
// io.ErrUnexpectedEOF when it ends inside a message.
func (s *EventStream) Next() (Event, error) {
	var prelude [preludeSize]byte
	if _, err := io.ReadFull(s.r, prelude[:]); err != nil {
		return Event{}, err
	}
	total, headers := binary.BigEndian.Uint32(prelude[:]), binary.BigEndian.Uint32(prelude[4:])
	if crc32.ChecksumIEEE(prelude[:8]) != binary.BigEndian.Uint32(prelude[8:]) {
		return Event{}, errs.Errorf("the event stream is damaged (checksum of a message's start)")
	}
	if total > maxEvent || total < preludeSize+crcSize || headers > total-preludeSize-crcSize {
		return Event{}, errs.Errorf("the event stream is damaged (a message of %d bytes with %d of headers)", total, headers)
	}
	if uint32(cap(s.buf)) < total {
		s.buf = make([]byte, total)
	}
	msg := s.buf[:total]
	copy(msg, prelude[:])
	if _, err := io.ReadFull(s.r, msg[preludeSize:]); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return Event{}, err
	}
	end := total - crcSize
	if crc32.ChecksumIEEE(msg[:end]) != binary.BigEndian.Uint32(msg[end:]) {
		return Event{}, errs.Errorf("the event stream is damaged (checksum of a message)")
	}
	h, ok := eventHeaders(msg[preludeSize : preludeSize+headers])
	if !ok {
		return Event{}, errs.Errorf("the event stream is damaged (headers of a message)")
	}
	return Event{Headers: h, Payload: msg[preludeSize+headers : end]}, nil
}

// eventHeaders reads the headers: a name, the kind of the value, the value.
func eventHeaders(b []byte) (map[string]string, bool) {
	out := map[string]string{}
	take := func(n int) ([]byte, bool) {
		if n > len(b) {
			return nil, false
		}
		v := b[:n]
		b = b[n:]
		return v, true
	}
	for len(b) > 0 {
		name, ok := take(1 + int(b[0]))
		if !ok {
			return nil, false
		}
		kind, ok := take(1)
		if !ok {
			return nil, false
		}
		size := 0
		switch kind[0] {
		case 0, 1: // true and false
		case 2:
			size = 1
		case 3:
			size = 2
		case 4:
			size = 4
		case 5, 8:
			size = 8
		case 9:
			size = 16
		case 6, 7: // bytes and text say their length
			n, ok := take(2)
			if !ok {
				return nil, false
			}
			size = int(binary.BigEndian.Uint16(n))
		default:
			return nil, false
		}
		value, ok := take(size)
		if !ok {
			return nil, false
		}
		if kind[0] == 7 {
			out[string(name[1:])] = string(value)
		}
	}
	return out, true
}

// AppendEvent adds a message with text headers to b, for a server that
// stands in for AWS.
func AppendEvent(b []byte, headers map[string]string, payload []byte) []byte {
	var h []byte
	for name, value := range headers {
		h = append(append(h, byte(len(name))), name...)
		h = append(binary.BigEndian.AppendUint16(append(h, 7), uint16(len(value))), value...)
	}
	start := len(b)
	b = binary.BigEndian.AppendUint32(b, uint32(preludeSize+len(h)+len(payload)+crcSize))
	b = binary.BigEndian.AppendUint32(b, uint32(len(h)))
	b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[start:]))
	b = append(append(b, h...), payload...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[start:]))
}
