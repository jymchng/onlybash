package disk

import (
	"bytes"
	"encoding/json"

	"github.com/jymchng/onlybash/internal/errs"
)

// Damaged is the error of a file that cannot be understood, with what to do.
func Damaged(path string, err error, remedy string) error {
	return errs.Errorf("%s is damaged (%w). %s", path, err, remedy)
}

// Salvage reads what it can of a damaged JSON file that holds a list: the
// elements before the first that is broken. The list is at key of an object, or
// the whole file.
func Salvage[T any](data []byte, key string) (out []T) {
	dec := json.NewDecoder(bytes.NewReader(data))
	open, err := dec.Token()
	if err != nil {
		return nil
	}
	if open == json.Delim('{') {
		for {
			name, err := dec.Token()
			if _, isName := name.(string); err != nil || !isName {
				return nil
			}
			if name == key {
				break
			}
			var skipped json.RawMessage
			if dec.Decode(&skipped) != nil {
				return nil
			}
		}
		open, _ = dec.Token()
	}
	if open != json.Delim('[') {
		return nil
	}
	for dec.More() {
		var v T
		if dec.Decode(&v) != nil {
			break
		}
		out = append(out, v)
	}
	return out
}
