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

var httpClient = &http.Client{Transport: netenv.Default()}

// stall ends a request when nothing has come for so long. There is no limit for
// the whole of it: over a slow line a release takes more than some minutes.
var stall = time.Minute

// steady is a body that ends the request when nothing comes for a while.
type steady struct {
	io.ReadCloser
	quiet *time.Timer
	end   context.CancelCauseFunc
	ctx   context.Context
}

func (s *steady) Read(p []byte) (int, error) {
	n, err := s.ReadCloser.Read(p)
	if n > 0 {
		s.quiet.Reset(stall)
	}
	if err != nil && err != io.EOF && s.ctx.Err() != nil {
		err = context.Cause(s.ctx)
	}
	return n, err
}

func (s *steady) Close() error {
	s.quiet.Stop()
	s.end(nil)
	return s.ReadCloser.Close()
}

func send(req *http.Request) (*http.Response, error) {
	ctx, end := context.WithCancelCause(req.Context())
	quiet := time.AfterFunc(stall, func() {
		end(errs.Errorf("%s has sent nothing for %d s", req.URL.Host, int(stall.Seconds())))
	})
	resp, err := httpClient.Do(req.WithContext(ctx))
	if err != nil {
		quiet.Stop()
		if req.Context().Err() == nil && ctx.Err() != nil {
			err = errs.Errorf("%w; nothing was changed. Try again later", context.Cause(ctx))
		}
		end(nil)
		return nil, err
	}
	resp.Body = &steady{resp.Body, quiet, end, ctx}
	return resp, nil
}

// Release is the part of a GitHub release this package uses.
type Release struct {
	Tag    string    `json:"tag_name"`
	At     time.Time `json:"published_at"`
	Draft  bool      `json:"draft"`
	Early  bool      `json:"prerelease"`
	Assets []Asset   `json:"assets"`
}

// Asset is one release file.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

func latest(ctx context.Context) (*Release, error) {
	var r Release
	if err := ask(ctx, "/latest", &r); err != nil {
		return nil, err
	}
	if r.Tag == "" {
		return nil, notGitHub()
	}
	return &r, nil
}

func notGitHub() error {
	return errs.Errorf("something else answers in GitHub's place, such as a network's sign-in page; nothing was changed. Open https://github.com/%s/releases in a browser, then try again", Repo)
}

// ask reads GitHub's answer about the releases into v.
func ask(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/repos/"+Repo+"/releases"+path, nil)
	if err != nil {
		return err
	}
	calls.SetHeader(req.Header, "Accept", "application/vnd.github+json")
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+tok)
	}
	resp, err := send(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusTooManyRequests:
		return errs.Errorf("GitHub answers no more requests from this address for now (HTTP %d); nothing was changed. Wait an hour, or set GITHUB_TOKEN", resp.StatusCode)
	default:
		return errs.Errorf("GitHub's list of releases answers HTTP %d; nothing was changed. Try again later", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(v); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return notGitHub()
	}
	return nil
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
		return errs.Errorf("release %s has no %s; nothing was changed. If it was published only now, its files may still be on their way: try again in some minutes", rel.Tag, name)
	}
	if sumsURL == "" {
		return errs.Errorf("release %s has no checksums.txt; refusing an unverified binary", rel.Tag)
	}
	if err := writable(filepath.Dir(exe)); err != nil { // before 30 MB are loaded for nothing
		return err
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
		return errs.Errorf("checksum mismatch for %s: the download is damaged or was changed; nothing was installed. Try again", name)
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
	resp, err := send(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errs.Errorf("download %s: HTTP %d; nothing was changed. Try again later", filepath.Base(url), resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxArchive+1))
	if len(b) > maxArchive {
		return nil, errs.Errorf("%s is larger than %d MB, which no release is; nothing was changed", filepath.Base(url), maxArchive>>20)
	}
	if err != nil && ctx.Err() == nil {
		err = errs.Errorf("the download of %s broke off after %d KiB (%w); nothing was changed. Try again", filepath.Base(url), len(b)>>10, err)
	}
	return b, err
}

// writable reports why no new program can be put into dir.
func writable(dir string) error {
	f, err := os.CreateTemp(dir, ".onlybash-new-*")
	if err != nil {
		return cannotWrite(dir, err)
	}
	return errors.Join(f.Close(), os.Remove(f.Name()))
}

func cannotWrite(dir string, err error) error {
	if errors.Is(err, os.ErrPermission) {
		return errs.Errorf("cannot write to %s (%w); nothing was changed. Re-run the installer or use sudo", dir, err)
	}
	return errs.Errorf("cannot write to %s: %w; nothing was changed", dir, disk.Explain(err))
}

// errNoBinary: unpack found no onlybash in a release archive.
var errNoBinary = errors.New("onlybash is not in the archive")

// rename is os.Rename; tests stop at it.
var rename = os.Rename

// patience is how long an update waits for a program that has the file open:
// Windows itself and virus scanners read a program that has just started.
var patience = 10 * time.Second

func move(from, to string) error {
	return disk.PatientlyFor(patience, func() error { return rename(from, to) })
}

// replace swaps exe for bin. The new file is complete and on disk before it
// takes the name, in one step, so an update that is killed or finds the disk
// full leaves the old program. Windows cannot replace a running program: it
// is moved aside first, and back when the second step fails.
func replace(exe string, bin []byte) error {
	return replaceAs(exe, bin, runtime.GOOS == "windows")
}

// asideName is a free name for the program that runs. The one before may still
// run too, in a terminal that is open since then; its name is not free.
func asideName(exe string) string {
	old := exe + ".old"
	left, _ := filepath.Glob(old + "*")
	for _, p := range left {
		_ = os.Remove(p) // one that runs stays
	}
	for n := 2; ; n++ {
		if _, err := os.Lstat(old); err != nil {
			return old
		}
		old = fmt.Sprintf("%s.old%d", exe, n)
	}
}

func replaceAs(exe string, bin []byte, aside bool) error {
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
		return cannotWrite(dir, err)
	}
	_, err = tmp.Write(bin)
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o755)
	}
	old := ""
	if err == nil && aside {
		old = asideName(exe)
		err = move(exe, old)
	}
	if err == nil {
		if err = move(tmp.Name(), exe); err != nil && aside {
			if back := move(old, exe); back != nil {
				_ = os.Remove(tmp.Name())
				return errs.Errorf("%w; the program is now %s: rename it to %s", errors.Join(err, back), old, filepath.Base(exe))
			}
		}
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		if disk.IsHeld(err) {
			return errs.Errorf("another program, perhaps a virus scanner, has a file of OnlyBash open (%w); %s is unchanged. Run onlybash update again in a moment", err, exe)
		}
		return errs.Errorf("%w; %s is unchanged", disk.Explain(err), exe)
	}
	return nil
}

// The most that is taken of a release: ten times what one has.
const (
	maxArchive = 256 << 20
	maxProgram = 512 << 20
)

// readProgram reads the program out of an archive: a small one can unpack to
// any size.
func readProgram(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxProgram+1))
	if len(b) > maxProgram {
		return nil, errs.Errorf("the program in the archive is larger than %d MB; nothing was changed", maxProgram>>20)
	}
	return b, err
}
