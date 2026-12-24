// Package update replaces the running onlybash binary with the latest
// GitHub release, verifying the archive against the release's checksums.txt.
package update

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

// Repo is the GitHub repository releases come from.
const Repo = "jymchng/onlybash"

// apiBase may be redirected in tests.
var apiBase = "https://api.github.com"

var httpClient = &http.Client{Transport: netenv.Default(), Timeout: 5 * time.Minute}

// Release is the part of a GitHub release this package uses.
type Release struct {
	Tag    string  `json:"tag_name"`
	Assets []Asset `json:"assets"`
}

// Asset is one release file.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// Latest returns the newest release.
func Latest(ctx context.Context) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	calls.SetHeader(req.Header, "Accept", "application/vnd.github+json")
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+tok)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errs.Errorf("GitHub releases: HTTP %d", resp.StatusCode)
	}
	var r Release
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Newer reports whether tag is a newer version than current ("dev" and
// unparsable versions are always older).
func Newer(tag, current string) bool {
	a, okA := parse(tag)
	b, okB := parse(current)
	if !okA {
		return false
	}
	if !okB {
		return true
	}
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func parse(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// ArchiveName is the release archive for this platform.
func ArchiveName(tag string) string {
	return fmt.Sprintf("onlybash_%s_%s_%s.%s", strings.TrimPrefix(tag, "v"), runtime.GOOS, runtime.GOARCH, archiveExt)
}

// Install downloads rel for this platform, verifies it and replaces exe.
func Install(ctx context.Context, rel *Release, exe string) error {
	name := ArchiveName(rel.Tag)
	var archiveURL, sumsURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case name:
			archiveURL = a.URL
		case "checksums.txt":
			sumsURL = a.URL
		}
	}
	if archiveURL == "" {
		return errs.Errorf("release %s has no %s", rel.Tag, name)
	}
	if sumsURL == "" {
		return errs.Errorf("release %s has no checksums.txt; refusing an unverified binary", rel.Tag)
	}
	archive, err := download(ctx, archiveURL)
	if err != nil {
		return err
	}
	sums, err := download(ctx, sumsURL)
	if err != nil {
		return err
	}
	want := ""
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && f[1] == name {
			want = f[0]
		}
	}
	got := sha256.Sum256(archive)
	if want == "" || !strings.EqualFold(want, hex.EncodeToString(got[:])) {
		return errs.Errorf("checksum mismatch for %s; not installing", name)
	}
	bin, err := unpack(archive)
	if err != nil {
		return err
	}
	return replace(exe, bin)
}

func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errs.Errorf("download %s: HTTP %d", filepath.Base(url), resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256<<20))
}

// errNoBinary: unpack found no onlybash in a release archive.
var errNoBinary = errors.New("onlybash is not in the archive")

// rename is os.Rename; tests stop at it.
var rename = os.Rename

// replace swaps exe for bin. The new file is complete and on disk before it
// takes the name, in one step, so an update that is killed or finds the disk
// full leaves the old program. Windows cannot replace a running program: it
// is moved aside to exe.old first, and back when the second step fails.
func replace(exe string, bin []byte) error {
	dir := filepath.Dir(exe)
	if left, err := filepath.Glob(filepath.Join(dir, ".onlybash-new-*")); err == nil {
		for _, p := range left { // of updates that were killed
			if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > time.Hour {
				_ = os.Remove(p)
			}
		}
	}
	tmp, err := os.CreateTemp(dir, ".onlybash-new-*")
	if err != nil {
		return errs.Errorf("cannot write to %s (%w); re-run the installer or use sudo", dir, err)
	}
	_, err = tmp.Write(bin)
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o755)
	}
	old := exe + ".old"
	if err == nil && runtime.GOOS == "windows" {
		_ = os.Remove(old)
		err = rename(exe, old)
	}
	if err == nil {
		if err = rename(tmp.Name(), exe); err != nil && runtime.GOOS == "windows" {
			_ = rename(old, exe)
		}
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return errs.Errorf("%w; %s is unchanged", disk.Explain(err), exe)
	}
	return nil
}
