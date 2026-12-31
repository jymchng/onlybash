package config

// Trust in a folder (PRD-070). A git repository is asked about as a whole,
// before git runs in it; after that git says whether a settings.local.json
// came with it (committed.go). Of a file in any other folder nothing says
// so: it may have been unpacked from an archive, and the answer is about
// exactly its settings. The answers are kept here.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/pin"
	"github.com/jymchng/onlybash/internal/termtext"
)

// FolderTrustFile holds the answers. It is in the user's OnlyBash folder,
// never in a project.
const FolderTrustFile = "folder-trust.json"

// WebFolder, in the user's OnlyBash folder, has WebDevicesFile: the browsers
// that `onlybash web` lets in. Both are the person's to change, as the files
// with approvals; the name of the file is one that no project has.
const (
	WebFolder      = "web"
	WebDevicesFile = "web-devices.json"
)

const (
	folderTrustVersion = 1
	maxFolderHashes    = 20

	// untrusted starts the reason why a folder's file is not used in full.
	untrusted = "you have not trusted this folder"
)

type folderTrust struct {
	Folder  string    `json:"folder"`            // absolute, links resolved
	Hashes  []string  `json:"hashes,omitempty"`  // trusted settings, newest last
	Refused string    `json:"refused,omitempty"` // settings the person said no to
	At      time.Time `json:"at"`

	Repository bool `json:"repository,omitempty"` // trusted as a git repository, whatever its settings

	OutsideImports *bool `json:"outside_imports,omitempty"` // whether its instruction files may import files from outside

	Sandbox Choice `json:"sandbox,omitempty"` // for commands of the project (/sandbox)
}

type folderTrusts struct {
	Version int           `json:"version"`
	Folders []folderTrust `json:"folders"`
}

//go:noinline
func (s *folderTrusts) find(folder string) *folderTrust {
	for i := range s.Folders {
		if s.Folders[i].Folder == folder {
			return &s.Folders[i]
		}
	}
	return nil
}

// decodedTrusts is the last content of the store and what it means. A turn
// reads the store about sixty times, so that a change counts at once, and it
// grows with every folder a person trusts.
var decodedTrusts atomic.Pointer[struct {
	data []byte
	s    folderTrusts
}]

// readFolderTrusts reads the store. Anything but a readable file of a known
// version is an error, and trusts nothing. Others have the same answer: who
// changes it takes a clone.
func readFolderTrusts() (s folderTrusts, path string, err error) {
	home := Home()
	if !filepath.IsAbs(home) {
		return s, "", errors.New("the OnlyBash folder is not an absolute path (is HOME set?)")
	}
	path = filepath.Join(home, FolderTrustFile)
	data, err := disk.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return folderTrusts{Version: folderTrustVersion}, path, nil
	}
	if err != nil {
		return s, path, err
	}
	if known := decodedTrusts.Load(); known != nil && bytes.Equal(known.data, data) {
		return known.s, path, nil
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return folderTrusts{}, path, errs.Errorf("%s: %w (delete it to start again)", path, err)
	}
	if s.Version != folderTrustVersion {
		return folderTrusts{}, path, errs.Errorf("%s: version %d is not known to this OnlyBash", path, s.Version)
	}
	decodedTrusts.Store(&struct {
		data []byte
		s    folderTrusts
	}{data, s})
	return s, path, nil
}

func (s *folderTrusts) clone() folderTrusts {
	c := folderTrusts{Version: s.Version, Folders: slices.Clone(s.Folders)}
	for i := range c.Folders {
		c.Folders[i].Hashes = slices.Clone(c.Folders[i].Hashes)
	}
	return c
}

// changeFolderTrust applies edit to a folder's entry; one left without an
// answer is removed.
func changeFolderTrust(folder string, edit func(*folderTrust)) error {
	_, path, err := readFolderTrusts()
	if err == nil {
		err = updateStore(path, func() (any, error) {
			s, _, err := readFolderTrusts()
			if err != nil {
				return nil, err
			}
			s = s.clone()
			f := s.find(folder)
			if f == nil {
				s.Folders = append(s.Folders, folderTrust{Folder: folder})
				f = &s.Folders[len(s.Folders)-1]
			}
			edit(f)
			f.At = time.Now().UTC().Truncate(time.Second)
			s.Folders = slices.DeleteFunc(s.Folders, func(f folderTrust) bool {
				return len(f.Hashes) == 0 && f.Refused == "" && !f.Repository && f.OutsideImports == nil && f.Sandbox == ""
			})
			return s, nil
		})
	}
	if err != nil {
		return errs.Errorf("folder trust: %w", err)
	}
	return nil
}

func trustHash(folder, hash string) error {
	return changeFolderTrust(folder, func(f *folderTrust) { f.add(hash) })
}

func (f *folderTrust) add(hash string) {
	f.Hashes = append(slices.DeleteFunc(f.Hashes, func(h string) bool { return h == hash }), hash)
	f.Hashes = f.Hashes[max(0, len(f.Hashes)-maxFolderHashes):]
	f.Refused = ""
}

// repository is what an answer about a folder in a git repository is about.
type repository struct {
	root    string // the top of the checkout; "" outside git
	folder  string // what the answer is kept under
	session bool   // the home folder: the answer is not kept
	whole   bool   // the answer covers every folder of the repository
}

// repositoryOf finds the repository around dir by looking at files: git must
// not run in a folder nobody has trusted. A worktree counts as its main
// checkout; a nested repository or a submodule is one of its own. A home
// folder kept in git does not vouch for what lies below it, so there the
// answer is about dir alone.
func repositoryOf(dir string) (r repository) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return r
	}
	dir = pin.Resolved(dir)
	for r.root = dir; !isThere(filepath.Join(r.root, ".git")) && !bareRepository(r.root); r.root = filepath.Dir(r.root) {
		if filepath.Dir(r.root) == r.root {
			return repository{}
		}
	}
	r.folder, r.whole = r.root, true
	gitFile := filepath.Join(r.root, ".git")
	if data, err := disk.ReadRegular(gitFile, maxGitPointer); err == nil {
		if main := mainCheckout(r.root, string(data)); main != "" {
			r.folder = main
		}
	}
	if isHomeFolder(r.folder) {
		switch {
		case r.folder != r.root: // a worktree of it
			r.folder = r.root
		case isHomeFolder(dir):
			r.session = true
		default:
			r.folder, r.whole = dir, false
		}
	}
	return r
}

// ProjectFolders are the folders whose skills and commands a session in dir
// gets, the nearest first: dir and those above it up to the top of its
// repository, never beyond. They are the folders the person's answer about
// the repository covers, so in a home folder kept in git it is dir alone.
func ProjectFolders(dir string) []string {
	if dir == "" {
		return nil
	}
	folders := []string{dir}
	r := repositoryOf(dir)
	abs, err := filepath.Abs(dir)
	if err != nil || !r.whole {
		return folders
	}
	for d := pin.Resolved(abs); d != r.root && d != filepath.Dir(d); {
		d = filepath.Dir(d)
		folders = append(folders, d)
	}
	return folders
}

// InFolders reports whether dir is one of these folders, by whatever name.
func InFolders(folders []string, dir string) bool {
	return slices.ContainsFunc(folders, func(f string) bool { return samePath(f, dir) || pin.Resolved(f) == pin.Resolved(dir) })
}

func isHomeFolder(dir string) bool {
	home, err := os.UserHomeDir()
	return err == nil && filepath.IsAbs(home) && samePath(dir, home)
}

func (s *folderTrusts) trustsRepository(r repository) bool {
	f := s.find(r.folder)
	return r.folder != "" && !r.session && f != nil && f.Repository
}

// folderOf is the project folder of the settings file at path, as the store
// names it. A folder that was moved or copied is another one.
func folderOf(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	return pin.Resolved(filepath.Dir(filepath.Dir(abs)))
}

// risky are the settings of s that need the person's trust, by dotted key:
// what a committed file may not set, and what it may set only compared with
// the person's own settings or after an approval. Hooks and plugins are left
// out, having approvals of their own, and so are keys that never count in a
// project's file.
func (s *Settings) risky() map[string]any {
	t := *s
	t.RemoteHosts, t.Fabric, t.Sandbox, t.AgentDefinitions, t.AgentModels = nil, nil, nil, nil, nil
	t.VimInsertModeRemaps, t.BudgetExceededCommand, t.Spellcheck = nil, "", nil
	t.FooterLinksRegexes, t.ExternalEditorContext, t.SpinnerTipsOverride = nil, nil, t.SpinnerTipsOverride.texts()
	safe := t.narrowed()
	safe.MCPServers, safe.AvailableModels, safe.SkillOverrides = nil, nil, nil
	if autonomy(t.Mode) > 0 {
		safe.Mode = ""
	}
	t.SkillOverrides = maps.Clone(t.SkillOverrides)
	maps.DeleteFunc(t.SkillOverrides, func(_, mode string) bool { return narrowerSkill(mode, "") })
	return droppedValues(&t, safe)
}

func riskyHash(risky map[string]any) (string, error) {
	data, err := json.Marshal(risky)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(append([]byte("onlybash-folder-v1\n"), data...))
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// distrusted says why the risky settings of the file at path do not count,
// or "" when the person trusts them.
func distrusted(path string, risky map[string]any) string {
	hash, err := riskyHash(risky)
	if err != nil {
		return untrusted + ": " + err.Error()
	}
	store, _, err := readFolderTrusts()
	if err != nil {
		return untrusted + ": " + err.Error()
	}
	folder := folderOf(path)
	if r := repositoryOf(folder); r.whole && store.trustsRepository(r) {
		return ""
	}
	f := store.find(folder)
	switch {
	case f == nil:
		return untrusted
	case slices.Contains(f.Hashes, hash):
		return ""
	case f.Refused == hash:
		return untrusted + ": you said no when you were asked"
	case len(f.Hashes) > 0:
		return untrusted + " since these settings changed"
	}
	return untrusted
}

// Untrusted reports whether the keys are not used only because the person
// has not trusted the folder, and Refused whether they said no.
func (d Dropped) Untrusted() bool { return strings.HasPrefix(d.why, untrusted) }
func (d Dropped) Refused() bool   { return strings.HasPrefix(d.why, untrusted+": you said no") }

// TrustCommand is the command that asks about a folder.
func TrustCommand(folder string) string {
	quote := `'`
	if runtime.GOOS == "windows" {
		quote = `"`
	} else {
		folder = strings.ReplaceAll(folder, `'`, `'\''`)
	}
	return "onlybash trust " + quote + plain(folder) + quote
}

// UntrustedSettings is what the settings.local.json of a project folder asks
// for and does not get until the person trusts the folder.
func UntrustedSettings(projectDir string) (Dropped, bool) {
	if projectDir == "" {
		return Dropped{}, false
	}
	s, err := readLayer(LocalProjectSettingsPath(projectDir))
	if err != nil {
		return Dropped{}, false // reported where the settings are needed
	}
	for _, d := range s.Dropped {
		if d.Untrusted() {
			return d, true
		}
	}
	return Dropped{}, false
}

// FolderQuestion is what a person is asked about a folder.
type FolderQuestion struct {
	Folder  string
	Path    string   // the settings file
	Lines   []string // what it sets, one printable line per key
	Unread  []string // settings files that cannot be read, printable
	Hash    string   // stands for exactly these settings
	Trusted bool
	Refused bool

	Files []FolderFile // the settings files that count after a yes

	Repository bool   // about a git repository, whatever its settings
	Session    bool   // about the home folder: a yes holds for one session
	own        string // the hash of Folder's settings, where they need one too
}

// AskAboutFolder returns the question about projectDir, or nil when there is
// nothing to decide. In a git repository nobody has trusted yet it is about
// the repository, and git is not run. Elsewhere it is about the folder's
// settings.local.json, if that has anything risky in it. A question that
// comes with an error is one that cannot be decided.
func AskAboutFolder(projectDir string) (*FolderQuestion, error) {
	dir, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, err
	}
	if r := repositoryOf(dir); r.folder != "" {
		store, _, err := readFolderTrusts()
		if err != nil && !r.session {
			return &FolderQuestion{Folder: r.folder, Repository: true}, errs.Errorf("folder trust: %w", err)
		}
		if !store.trustsRepository(r) {
			return askAboutRepository(dir, r)
		}
	}
	path := LocalProjectSettingsPath(dir)
	s, err := readKnown(path)
	if err != nil {
		return nil, err
	}
	risky := s.risky()
	if len(risky) == 0 || notOwn(path) != untrusted {
		return nil, nil
	}
	q := &FolderQuestion{Folder: folderOf(path), Path: path, Session: isHomeFolder(folderOf(path))}
	if q.Hash, err = riskyHash(risky); err != nil {
		return nil, err
	}
	if _, _, err := readFolderTrusts(); err != nil {
		return nil, errs.Errorf("folder trust: %w", err)
	}
	why := distrusted(path, risky)
	q.Trusted, q.Refused = why == "", Dropped{why: why}.Refused()
	for _, k := range slices.Sorted(maps.Keys(risky)) {
		q.Lines = append(q.Lines, termtext.Printable(k+" = "+shown(k, risky[k])))
	}
	q.Files = folderFiles(q.Folder, path)
	return q, nil
}

// askAboutRepository is the question about r, with what the local settings
// of dir and of the top of the checkout would turn on.
func askAboutRepository(dir string, r repository) (*FolderQuestion, error) {
	q := &FolderQuestion{Folder: r.folder, Repository: true, Session: r.session}
	dir = pin.Resolved(dir)
	all := map[string]any{}
	dirs := slices.Compact([]string{dir, r.root})
	for _, d := range dirs {
		q.Files = append(q.Files, folderFiles(r.root, settingsFiles(d)...)...)
	}
	for _, d := range dirs {
		path := LocalProjectSettingsPath(d)
		s, err := readKnown(path)
		if err != nil {
			all[path] = err.Error()
			q.Unread = append(q.Unread, termtext.Printable(path))
			continue
		}
		risky := s.risky()
		if len(risky) == 0 {
			continue
		}
		all[path] = risky
		for _, k := range slices.Sorted(maps.Keys(risky)) {
			q.Lines = append(q.Lines, termtext.Printable(path+": "+k+" = "+shown(k, risky[k])))
		}
		if !r.whole && d == dir {
			if q.own, err = riskyHash(risky); err != nil {
				return q, err
			}
		}
	}
	var err error
	q.Hash, err = riskyHash(all)
	return q, err
}

// Answer records the person's decision on exactly what q showed. A no about
// a repository is not kept: nothing starts there, and the next start asks.
func (q *FolderQuestion) Answer(trust bool) error {
	if q.Repository {
		if !trust || q.Session {
			return nil
		}
		return changeFolderTrust(q.Folder, func(f *folderTrust) {
			f.Repository = true
			if q.own != "" {
				f.add(q.own)
			}
		})
	}
	if trust {
		return trustHash(q.Folder, q.Hash)
	}
	return changeFolderTrust(q.Folder, func(f *folderTrust) { f.Hashes, f.Refused = nil, q.Hash })
}

// TrustedRepository reports whether dir is in a git repository the person
// trusts as a whole.
func TrustedRepository(dir string) bool {
	store, _, err := readFolderTrusts()
	return err == nil && store.trustsRepository(repositoryOf(dir))
}

// UntrustedRepository reports whether dir is in a git repository that the
// person has not trusted, which TrustedRepository also says of a folder in none.
func UntrustedRepository(dir string) bool {
	return dir != "" && repositoryOf(dir).folder != "" && !TrustedRepository(dir)
}

// ForgetFolder removes the answers about a folder and the repository it is in.
func ForgetFolder(projectDir string) error {
	forget := func(f *folderTrust) { f.Hashes, f.Refused, f.Repository, f.OutsideImports = nil, "", false, nil }
	folder := folderOf(LocalProjectSettingsPath(projectDir))
	if r := repositoryOf(projectDir); r.folder != "" && r.folder != folder {
		if err := changeFolderTrust(r.folder, forget); err != nil {
			return err
		}
	}
	return changeFolderTrust(folder, forget)
}

// secretKey matches names whose values are not put on a screen. A helper is
// a command and "…Env" names a variable: those are shown.
var (
	secretKey = lazyregexp.New(`(?i)key|token|secret|pass|auth|cred|dbUrl|natsUrl`)
	shownKey  = lazyregexp.New(`(Helper|Env)$`)
)

// shown is a value as JSON, in full, without secrets.
func shown(key string, v any) string {
	var hide func(key string, v any) any
	hide = func(key string, v any) any {
		switch v := v.(type) {
		case map[string]any:
			out := map[string]any{}
			for k, x := range v {
				if key == "headers" {
					x = "(hidden)"
				}
				out[k] = hide(k, x)
			}
			return out
		case string:
			if secretKey.MatchString(key) && !shownKey.MatchString(key) {
				return "(hidden)"
			}
		}
		return v
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(hide(key[strings.LastIndex(key, ".")+1:], v)); err != nil {
		return "(cannot be shown)"
	}
	return strings.TrimSpace(b.String())
}

// keepTrust is called before OnlyBash itself writes after to the file at
// path, for the person: a file that was trusted, or had nothing risky, stays
// trusted. A setting that would not count until the folder is trusted is
// refused, so that nobody takes it for saved.
func keepTrust(path string, before, after *Settings) error {
	if filepath.Base(path) != LocalSettingsFile {
		return nil
	}
	risky := after.risky()
	if len(risky) == 0 {
		return nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if askOwn(abs) != untrusted {
		return nil
	}
	old := before.risky()
	if len(old) > 0 && distrusted(path, old) != "" {
		for k, v := range risky {
			if !reflect.DeepEqual(v, old[k]) {
				return errs.Errorf("nothing written: the settings already in %s do not count until you trust the folder: %s", plain(path), TrustCommand(folderOf(path)))
			}
		}
		return nil
	}
	hash, err := riskyHash(risky)
	if err != nil {
		return err
	}
	if err := trustHash(folderOf(path), hash); err != nil {
		return errs.Errorf("nothing written: %w", err)
	}
	return nil
}
