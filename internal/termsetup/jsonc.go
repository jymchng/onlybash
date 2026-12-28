package termsetup

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
)

// clean blanks the comments and trailing commas of JSON as editors read it, so
// that what is left is JSON and stands at the same place.
func clean(src []byte) []byte {
	out := bytes.Clone(src)
	comma := -1 // the last one, while nothing but blanks came after it
	for i := 0; i < len(out); i++ {
		switch c := out[i]; {
		case c == '"':
			comma = -1
			for i++; i < len(out) && out[i] != '"'; i++ {
				if out[i] == '\\' {
					i++
				}
			}
		case c == '/' && i+1 < len(out) && out[i+1] == '/':
			for ; i < len(out) && out[i] != '\n'; i++ {
				out[i] = ' '
			}
		case c == '/' && i+1 < len(out) && out[i+1] == '*':
			end := len(out)
			if n := bytes.Index(out[i+2:], []byte("*/")); n >= 0 {
				end = i + 2 + n + 2
			}
			for ; i < end; i++ {
				if out[i] != '\n' && out[i] != '\r' {
					out[i] = ' '
				}
			}
			i--
		case c == ',':
			comma = i
		case (c == ']' || c == '}') && comma >= 0:
			out[comma] = ' '
			comma = -1
		case c != ' ' && c != '\t' && c != '\n' && c != '\r':
			comma = -1
		}
	}
	return out
}

var errNoList = errors.New("not a list of key bindings")

// list reads src as a list of objects. An empty file is an empty one.
func list(src []byte) ([]map[string]any, error) {
	src = clean(bytes.TrimPrefix(src, []byte("\ufeff")))
	if len(bytes.TrimSpace(src)) == 0 {
		return nil, nil
	}
	var out []map[string]any
	if err := json.Unmarshal(src, &out); err != nil || out == nil {
		return nil, errNoList
	}
	return out, nil
}

// add puts block, a JSON object, at the end of the list in src. Everything
// else stays as it was written, and the result is read again to be sure.
func add(src []byte, block string) ([]byte, error) {
	before, err := list(src)
	if err != nil {
		return nil, err
	}
	bare := clean(src)
	end := bytes.LastIndexByte(bare, ']')
	var out []byte
	if end < 0 {
		out = append(bytes.Clone(src), "[\n  "+block+"\n]\n"...)
	} else {
		last := len(bytes.TrimRight(bare[:end], " \t\r\n\x00")) // after the last entry or the "["
		gap := src[last:end]
		out = append(out, src[:last]...)
		if len(before) > 0 && !trailingComma(gap) {
			out = append(out, ',')
		}
		out = append(out, bytes.TrimRight(gap, " \t\r\n")...)
		out = append(out, "\n  "+block+"\n"...)
		out = append(out, src[end:]...)
	}
	var added map[string]any
	if err := json.Unmarshal([]byte(block), &added); err != nil {
		return nil, err
	}
	after, err := list(out)
	if err != nil || !reflect.DeepEqual(after, append(before, added)) {
		return nil, errNotAdded
	}
	return out, nil
}

var errNotAdded = errors.New("the file with the binding does not read back as it should")

// trailingComma reports whether gap, what stands between the last entry and
// the "]", has a comma outside of comments.
func trailingComma(gap []byte) bool {
	// clean would blank it before a "]"; before a "0" it stays.
	return bytes.IndexByte(clean(append(bytes.Clone(gap), "\n0"...)), ',') >= 0
}
