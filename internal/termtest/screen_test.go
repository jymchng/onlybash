package termtest

import "testing"

func TestScreen(t *testing.T) {
	in := "\x1b[?1049h\x1b]0;✓ title\x07\x1b[2J\x1b[Hone\r\ntwo 世界\r\n\x1b[31mthree\x1b[m\x1b[2;1H\x1b[KTWO\x1b[1;2r\x1b[2;1H\n\x1b[r\x1b[3;6H!"
	for step := 1; step < len(in); step++ {
		s := New(t, 10, 3)
		for at := 0; at < len(in); at += step {
			_, _ = s.Write([]byte(in[at:min(at+step, len(in))]))
		}
		if got := s.Text(); got != "TWO\n\nthree!" {
			t.Fatalf("read by %d: %q", step, got)
		}
	}
}
