package disk

import (
	"fmt"
	"testing"
)

func TestSalvage(t *testing.T) {
	for data, want := range map[string]string{
		"": "[]", "{": "[]", "null": "[]", `{"version":1`: "[]", `{"list":7}`: "[]", `{"version":1,"list":[`: "[]",
		`{"version":{"a":[1]},"list":[1,2,{"a"`: "[1 2]",
		`{"list":[1,2,"x",4]}`:                  "[1 2]",
		`{"list":[1,2,3],"more":`:               "[1 2 3]",
		`[1,2,`:                                 "[1 2]",
		"\x00\x00\x00\x00":                      "[]",
	} {
		if got := fmt.Sprint(Salvage[int]([]byte(data), "list")); got != want {
			t.Errorf("%q: %s, want %s", data, got, want)
		}
	}
}
