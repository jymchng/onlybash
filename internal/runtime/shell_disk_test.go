package runtime

import (
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The output kept on disk ends, and says so, before the disk is full.
func TestKeptOutputLeavesTheDiskRoom(t *testing.T) {
	was := diskKeep
	diskKeep = 1 << 62 // no disk has that
	defer func() { diskKeep = was }()
	s := &spillFile{path: filepath.Join(t.TempDir(), "tool-output", "sh.log"), threshold: 10, limit: 64 << 20}
	for range 100 {
		s.write(bytes.Repeat([]byte("x"), 100_000))
	}
	raw, err := os.ReadFile(s.close())
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 2<<20 || !strings.Contains(string(raw), "MB free] ...") {
		t.Errorf("%d bytes that end with %q", len(raw), raw[max(0, len(raw)-100):])
	}
}

// What is read of a log is the same wherever its oldest byte lies.
func TestAnyPartOfALogCanBeRead(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewSource(1))
	l, all := &shellLog{}, []byte{}
	for len(all) < 3*shellLogLimit {
		p := make([]byte, rnd.Intn(300_000))
		rnd.Read(p)
		_, _ = l.Write(p)
		all = append(all, p...)
		oldest := max(0, len(all)-shellLogLimit)
		at, most := rnd.Intn(len(all)+1), rnd.Intn(5000)
		from := max(at, oldest)
		to := len(all)
		if most > 0 {
			to = min(to, from+most)
		}
		got, next, gap := l.ReadFrom(int64(at), most)
		if !bytes.Equal(got, all[from:to]) || next != int64(to) || gap != (at < oldest) {
			t.Fatalf("from %d, at most %d, of %d: %d bytes, next %d, gap %v", at, most, len(all), len(got), next, gap)
		}
	}
}
