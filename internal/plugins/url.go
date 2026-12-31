package plugins

// --plugin-url: a .zip of a plugin, fetched for one conversation. What was
// unpacked is what a person approves, for this address, and the copy is
// compared with that before every use (URLTree).

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

// URLApprovalsFile, in OnlyBash's folder, holds the approvals.
const URLApprovalsFile = "plugin-urls.json"

const (
	urlFolder    = "urls" // below Store.Root
	urlTimeout   = 2 * time.Minute
	urlRedirects = 5
)

// urlApproval is one yes: for this address and this content.
type urlApproval struct {
	URL     string `json:"url"`      // without what follows a "?", which can be a key
	URLHash string `json:"url_hash"` // of the whole address
	Tree    string `json:"tree"`     // Tree.Hash of what was unpacked
	// HookVersion says which parts OnlyBash knew, and so showed.
	HookVersion int       `json:"hook_version"`
	Pinned      bool      `json:"pinned,omitempty"` // by a #sha256= and not by an answer
	ApprovedAt  time.Time `json:"approved_at"`
}

type urlApprovals struct {
	Approved []urlApproval `json:"approved"`
}

// FromURL is a fetched archive.
type FromURL struct {
	Shown    string   // the address without its query
	Dirs     []string // the plugins in it
	Pinned   bool     // the address had the archive's digest
	Approved bool

	store Store
	yes   urlApproval
	tree  *Tree
}

func hashText(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// pluginURL reads an address: https, and after "#sha256=" the archive's digest.
func pluginURL(given string) (u *url.URL, pin string, err error) {
	u, err = url.Parse(given)
	if err != nil {
		return nil, "", errors.New("this is not an address") // err has all of it
	}
	fragment := u.Fragment
	u.Fragment, u.RawFragment = "", ""
	switch {
	case u.Scheme != "https":
		return nil, "", errs.Errorf("%s: a plugin is only fetched from an https:// address", shownURL(u))
	case !hostRE.MatchString(u.Host):
		return nil, "", errs.Errorf("%s: the address has no valid host", shownURL(u))
	case u.User != nil:
		return nil, "", errs.Errorf("%s: do not put credentials in the address", shownURL(u))
	case fragment == "":
		return u, "", nil
	}
	pin, ok := strings.CutPrefix(fragment, "sha256=")
	if b, err := hex.DecodeString(pin); !ok || err != nil || len(b) != sha256.Size {
		return nil, "", errs.Errorf("%s: after the # comes sha256= and the 64 digits of the archive's digest, or nothing", shownURL(u))
	}
	return u, strings.ToLower(pin), nil
}

// shownURL is what is shown and stored of an address: a query or a password
// can be a key.
func shownURL(u *url.URL) string {
	return Clean((&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String())
}

func (s Store) urlAllowed(u *url.URL) error {
	return s.allowed(Source{Kind: "url", Location: (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()})
}

// FetchURL downloads and unpacks the archive at an address. It approves
// nothing.
func (s Store) FetchURL(ctx context.Context, given string) (*FromURL, error) {
	u, pin, err := pluginURL(given)
	if err != nil {
		return nil, err
	}
	shown := shownURL(u)
	if err := s.urlAllowed(u); err != nil {
		return nil, err
	}
	top := filepath.Join(s.Root, urlFolder)
	if err := os.MkdirAll(top, 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(top, ".new-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	data, err := s.download(ctx, u)
	if err != nil {
		return nil, errs.Errorf("%s: %w", shown, err)
	}
	if sum := hashText(data); pin != "" && sum != pin {
		return nil, errs.Errorf("%s: the archive is not the one of the digest after the #: it has sha256 %s", shown, sum)
	}
	name := path.Base(u.Path)
	if ext := path.Ext(name); strings.EqualFold(ext, ".zip") {
		name = strings.TrimSuffix(name, ext)
	}
	if !safePath(name) || folderName(name) != nil {
		name = "plugin"
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errs.Errorf("%s: this is no .zip archive: %w", shown, err)
	}
	unpacked := filepath.Join(tmp, "x")
	if err := unpackAll(zr, filepath.Join(unpacked, name)); err != nil {
		return nil, errs.Errorf("%s: %w", shown, err)
	}
	t, err := ScanDir(ctx, unpacked)
	if err != nil {
		return nil, errs.Errorf("%s: %w", shown, err)
	}
	dir := filepath.Join(top, strings.TrimPrefix(t.Hash(), "sha256:"))
	// A folder that is there is used only when it still has this content.
	if there, err := ScanDir(ctx, dir); err != nil || there.Hash() != t.Hash() {
		if err := os.RemoveAll(dir); err != nil {
			return nil, err
		}
		if err := disk.Rename(unpacked, dir); err != nil {
			if again, serr := ScanDir(ctx, dir); serr != nil || again.Hash() != t.Hash() {
				return nil, err // and not another start that was quicker
			}
		}
	}
	now := time.Now()
	_ = os.Chtimes(dir, now, now)
	dropOldArchives(top, now)
	t.Root = dir
	g := &FromURL{Shown: shown, Dirs: severalPlugins(onlyFolder(filepath.Join(dir, name))), Pinned: pin != "", store: s, tree: t,
		yes: urlApproval{URL: shown, URLHash: hashText([]byte(u.String())), Tree: t.Hash(), HookVersion: HookVersion}}
	list, err := s.urlApprovals()
	if err != nil {
		return nil, err
	}
	g.Approved = slices.ContainsFunc(list.Approved, func(a urlApproval) bool {
		return a.URLHash == g.yes.URLHash && a.Tree == g.yes.Tree && a.HookVersion >= HookVersion
	})
	return g, nil
}

// download reads the archive. Every address on the way is held to https and to
// the administrator's lists before anything is asked of it.
func (s Store) download(ctx context.Context, u *url.URL) ([]byte, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, urlTimeout, errs.Errorf("timed out after %s", urlTimeout))
	defer cancel()
	transport := s.Transport
	if transport == nil {
		transport = netenv.Default()
	}
	c := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		switch {
		case len(via) > urlRedirects:
			return errs.Errorf("more than %d redirects", urlRedirects)
		case req.URL.Scheme != "https" || req.URL.User != nil:
			return errs.Errorf("it leads to %s, and a plugin is only fetched from an https:// address without credentials", shownURL(req.URL))
		}
		req.Header.Del("Referer") // the address before, with its query
		if err := s.urlAllowed(req.URL); err != nil {
			return errs.Errorf("it leads to %s: %w", shownURL(req.URL), err)
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("invalid address")
	}
	resp, err := c.Do(req)
	if err != nil {
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err // without the address
		}
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		}
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errs.Errorf("the server answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, errs.Errorf("the archive is larger than %d MiB", MaxBytes>>20)
	}
	return data, nil
}

// notFromURL are the parts of a plugin that only an installed one may use.
const notFromURL = "Its hooks, monitors and the programs in bin/ are not used this way; install the plugin to use them."

// Text is what a person reads before the yes, all of it from the files that
// were unpacked.
func (g *FromURL) Text() ([]string, error) {
	out := []string{"A plugin from " + g.Shown + ", for this conversation:"}
	for _, d := range g.Dirs {
		t, err := g.tree.sub(d)
		if err != nil {
			return nil, err
		}
		p, err := LoadDir(t, "", "", nil)
		if err != nil {
			return nil, errs.Errorf("%s: %w", g.Shown, err)
		}
		if p.empty() {
			return nil, errs.Errorf("%s holds no plugin (no skills, commands, MCP servers, agents or hooks)", g.Shown)
		}
		unused := len(p.Hooks)+len(p.Monitors)+len(p.Programs) > 0
		p.Hooks, p.Monitors, p.Programs = nil, nil, nil
		out = append(out, "", Clean(p.Name))
		for _, l := range Review(p, t) {
			out = append(out, strings.TrimRight("  "+l, " "))
		}
		if unused {
			out = append(out, "  "+notFromURL)
		}
	}
	return out, nil
}

// Approve records the yes for this address and this content.
func (g *FromURL) Approve(ctx context.Context, pinned bool) error {
	s := g.store
	now, err := ScanDir(ctx, g.tree.Root)
	if err != nil {
		return err
	}
	if now.Hash() != g.yes.Tree {
		return errors.New("the fetched copy changed after it was shown; nothing was approved")
	}
	yes := g.yes
	yes.Pinned, yes.ApprovedAt = pinned, time.Now().UTC().Truncate(time.Second)
	err = s.locked(ctx, func() error {
		list, err := s.urlApprovals()
		if err != nil {
			return err
		}
		list.Approved = append(slices.DeleteFunc(list.Approved, func(a urlApproval) bool {
			return a.URLHash == yes.URLHash && a.Tree == yes.Tree
		}), yes)
		data, err := json.MarshalIndent(list, "", " ")
		if err != nil {
			return err
		}
		return disk.Replace(s.urlApprovalsPath(), append(data, '\n'), 0o600)
	})
	g.Approved = err == nil
	return err
}

func (s Store) urlApprovalsPath() string {
	return filepath.Join(filepath.Dir(s.Root), URLApprovalsFile)
}

func (s Store) urlApprovals() (list urlApprovals, err error) {
	p := s.urlApprovalsPath()
	data, err := disk.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return list, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &list)
	}
	if err != nil {
		return urlApprovals{}, disk.Damaged(p, err, "No plugin of a --plugin-url is used until then: correct it, or delete it and approve the plugins again")
	}
	return list, nil
}

// URLTree is the file list of a folder that came from an address, checked
// against what was approved; ours is false for any other folder. Whoever loads
// such a folder asks here every time, however its name was given.
func (s Store) URLTree(ctx context.Context, dir string) (t *Tree, shown string, ours bool, err error) {
	rel, ok := below(filepath.Join(s.Root, urlFolder), dir)
	if !ok {
		return nil, "", false, nil
	}
	name, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	list, err := s.urlApprovals()
	if err != nil {
		return nil, "", true, err
	}
	i := slices.IndexFunc(list.Approved, func(a urlApproval) bool {
		if a.Tree != "sha256:"+name || a.HookVersion < HookVersion {
			return false
		}
		u, err := url.Parse(a.URL)
		return err == nil && s.urlAllowed(u) == nil
	})
	if i < 0 {
		return nil, "", true, errors.New("nobody approved this copy, or its address is not allowed any more; give its --plugin-url again")
	}
	shown = Clean(list.Approved[i].URL)
	whole, err := ScanDir(ctx, filepath.Join(s.Root, urlFolder, name))
	if err != nil {
		return nil, shown, true, err
	}
	if whole.Hash() != list.Approved[i].Tree {
		return nil, shown, true, errors.New("its files changed after they were approved; give its --plugin-url again")
	}
	t, err = whole.sub(filepath.Join(s.Root, urlFolder, filepath.FromSlash(rel)))
	return t, shown, true, err
}

// below is dir relative to top, also when a link leads to one of them.
func below(top, dir string) (string, bool) {
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	for _, d := range []string{filepath.Clean(dir), real(dir)} {
		for _, t := range []string{filepath.Clean(top), real(top)} {
			if rel, err := filepath.Rel(t, d); err == nil && filepath.IsLocal(rel) {
				return rel, true
			}
		}
	}
	return "", false
}

// sub is the part of t in the folder dir below its root, with the hashes that
// t was read with.
func (t *Tree) sub(dir string) (*Tree, error) {
	rel, err := filepath.Rel(t.Root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, errs.Errorf("%s is not in %s", dir, t.Root)
	}
	if rel = filepath.ToSlash(rel); rel == "." {
		return t, nil
	}
	out := &Tree{Root: dir, Files: map[string]File{}}
	for p, f := range t.Files {
		if in, ok := strings.CutPrefix(p, rel+"/"); ok {
			out.Files[in] = f
		}
	}
	for _, p := range t.Skipped {
		if in, ok := strings.CutPrefix(p, rel+"/"); ok {
			out.Skipped = append(out.Skipped, in)
		}
	}
	return out, nil
}
