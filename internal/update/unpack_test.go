package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUnpack(t *testing.T) {
	bin, err := unpack(releaseArchive(t, "README.md", "dir/"+binaryName))
	if err != nil || string(bin) != "dir/"+binaryName {
		t.Errorf("%q %v", bin, err)
	}
	if _, err := unpack(releaseArchive(t, "README.md")); !errors.Is(err, errNoBinary) {
		t.Errorf("no binary: %v", err)
	}
	if _, err := unpack([]byte("no archive")); err == nil {
		t.Error("junk was unpacked")
	}
}

// This system's archive is the one that is asked for, checked and unpacked.
func TestInstall(t *testing.T) {
	archive, sum := releaseArchive(t, binaryName), ""
	name := ArchiveName("v1.2.3")
	if want := map[string]string{"windows": ".zip"}[runtime.GOOS]; !strings.HasSuffix(name, want) || want == "" && !strings.HasSuffix(name, ".tar.gz") {
		t.Fatal(name)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sums" {
			fmt.Fprintf(w, "%s  %s\n", sum, name)
			return
		}
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	rel := &Release{Tag: "v1.2.3", Assets: []Asset{{Name: name, URL: srv.URL + "/archive"}, {Name: "checksums.txt", URL: srv.URL + "/sums"}}}
	exe := filepath.Join(t.TempDir(), binaryName)
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum = strings.Repeat("0", 64)
	if err := Install(context.Background(), rel, exe); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("a wrong checksum: %v", err)
	}
	sum = fmt.Sprintf("%x", sha256.Sum256(archive))
	if err := Install(context.Background(), rel, exe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != binaryName {
		t.Errorf("installed %q", b)
	}
}
