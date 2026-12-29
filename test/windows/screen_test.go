//go:build e2e

package windows

import "testing"

func TestScreen(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"one\r\ntwo", "one\ntwo\n"},
		{"abcdefghijkl", "abcdefghij\nkl\n"},
		{"abcdefghij\r\nk", "abcdefghij\nk\n"}, // a full row, then a new one
		{"a\r\nb\r\nc\r\nd\r\ne", "b\nc\nd\ne\n"},
		{"abc\x1b[1;2HX\x1b[K", "aX\n"},
		{"abc\x1b[2J\x1b[Hd", "d\n"},
		{"abcdef\x1b[1;2H\x1b[3Xz", "az  ef\n"},
		{"\x1b[1;31mr\x1b[mo\x1b]0;title\at", "rot\n"},
		{"日本\x1b[1;5Hx", "日本x\n"},
		{"a\r\nb\r\nc\x1b[1;2r\x1b[2;1H\nd", "b\nd\nc\n"},
		{"abc\x1b[1;1H\x1b[P\x1b[2@", "  bc\n"},
	} {
		for _, step := range []int{1, 100} { // byte by byte, and whole
			s := newScreen(10, 4, func(string) {})
			for i := 0; i < len(c.in); i += step {
				_, _ = s.Write([]byte(c.in[i:min(len(c.in), i+step)]))
			}
			if got := s.show(false); got != c.want {
				t.Errorf("%q in steps of %d: %q, want %q", c.in, step, got, c.want)
			}
		}
	}
}
