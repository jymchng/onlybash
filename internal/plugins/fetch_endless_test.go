package plugins

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// endlessRepo is a git server over https whose pack never ends. sent counts
// its bytes, and open its answers that somebody still reads.
func endlessRepo(t *testing.T) (address string, sent, open *atomic.Int64) {
	t.Helper()
	const commit = "1234567890123456789012345678901234567890"
	line := func(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }
	noise := make([]byte, 1<<20)
	_, _ = rand.Read(noise)
	object := bytes.NewBuffer([]byte{3<<4 | 0x80, 0x80, 0x80, 0x04}) // a blob of 1 MiB
	z, _ := zlib.NewWriterLevel(object, zlib.NoCompression)
	_, _ = z.Write(noise)
	_ = z.Close()
	sent, open = &atomic.Int64{}, &atomic.Int64{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info/refs") {
			w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
			_, _ = io.WriteString(w, line("# service=git-upload-pack\n")+"0000"+line(commit+" HEAD\x00shallow agent=test\n")+line(commit+" refs/heads/main\n")+"0000")
			return
		}
		ask, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
		_, _ = io.WriteString(w, line("shallow "+commit)+"0000")
		if !bytes.Contains(ask, []byte("done")) {
			return
		}
		open.Add(1)
		defer open.Add(-1)
		_, _ = io.WriteString(w, line("NAK\n")+"PACK")
		_ = binary.Write(w, binary.BigEndian, []uint32{2, 1 << 17})
		for {
			n, err := w.Write(object.Bytes())
			if sent.Add(int64(n)); err != nil {
				return
			}
			time.Sleep(10 * time.Millisecond) // the disk of the tests is not for this
		}
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	t.Setenv("GIT_SSL_NO_VERIFY", "1")
	return srv.URL + "/endless.git", sent, open
}

func sizeOf(dir string) (n int64) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if st, err := os.Lstat(p); err == nil {
				n += st.Size()
			}
		}
		return nil
	})
	return n
}

// A repository without an end stops at the limit or in time. Nothing of it
// stays, and no part of git goes on in the background.
func TestMarketplaceWithoutEnd(t *testing.T) {
	for _, c := range []struct {
		name, want string
		size       int64
		time       time.Duration
	}{
		{"size", "larger than 24 MiB", 24 << 20, time.Minute},
		{"time", "timed out after 1s", 1 << 40, time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			address, sent, open := endlessRepo(t)
			defer func(b int64, d time.Duration) { maxFetchBytes, gitTimeout = b, d }(maxFetchBytes, gitTimeout)
			maxFetchBytes, gitTimeout = c.size, c.time
			s := Store{Root: t.TempDir()}
			most, done := int64(0), make(chan error, 1)
			began := time.Now()
			go func() { _, err := s.AddMarketplace(context.Background(), address, s.Root); done <- err }()
			var err error
			for wait := true; wait; {
				select {
				case err = <-done:
					wait = false
				case <-time.After(5 * time.Millisecond):
					most = max(most, sizeOf(s.Root))
				}
			}
			took := time.Since(began).Round(time.Millisecond)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("it says %v", err)
			}
			if n := sizeOf(s.Root); n > 1<<10 {
				t.Errorf("%d bytes are left", n)
			}
			_ = filepath.WalkDir(s.Root, func(p string, d fs.DirEntry, _ error) error {
				if d != nil && strings.HasPrefix(d.Name(), "git-") {
					t.Errorf("%s is left", p)
				}
				return nil
			})
			after := sent.Load()
			for end := time.Now().Add(5 * time.Second); open.Load() > 0 && time.Now().Before(end); {
				time.Sleep(20 * time.Millisecond)
			}
			if open.Load() > 0 {
				t.Errorf("git goes on reading: %d MiB more since the error", (sent.Load()-after)>>20)
			}
			t.Logf("%s, at most %d MiB on disk, %d MiB sent: %v", took, most>>20, sent.Load()>>20, err)
		})
	}
}

// A download whose process was killed is gone soon; what waits for an answer
// of the person stays.
func TestSweepsKilledDownloads(t *testing.T) {
	s := Store{Root: t.TempDir()}
	old := time.Now().Add(-time.Hour)
	for _, name := range []string{"git-1", "git-2", "p-1"} {
		dir := filepath.Join(s.Root, "staging", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if name != "git-2" {
			_ = os.Chtimes(dir, old, old)
		}
	}
	if _, err := s.stagingDir(); err != nil {
		t.Fatal(err)
	}
	for name, stays := range map[string]bool{"git-1": false, "git-2": true, "p-1": true} {
		if _, err := os.Stat(filepath.Join(s.Root, "staging", name)); (err == nil) != stays {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// What is written here has the limit that the documentation names.
func TestFetchLimits(t *testing.T) {
	if maxFetchBytes != 512<<20 || gitTimeout != 2*time.Minute {
		t.Errorf("%d bytes, %s", maxFetchBytes, gitTimeout)
	}
	data, err := os.ReadFile("../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("512 MB on disk or two minutes")) {
		t.Error("docs/configuration.md does not name it")
	}
}
