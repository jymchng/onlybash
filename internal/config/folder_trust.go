package config

// Trust in a folder's own settings.local.json (PRD-070). In a git checkout
// git says whether that file came with the repository (committed.go). Of any
// other folder nothing says so: it may have been unpacked from an archive.
// The person is asked once, and the answer is kept here.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/pin"
)

// FolderTrustFile holds the answers. It is in the user's OnlyBash folder,
// never in a project.
const FolderTrustFile = "folder-trust.json"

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
}

type folderTrusts struct {
	Version int           `json:"version"`
	Folders []folderTrust `json:"folders"`
}

func (s *folderTrusts) find(folder string) *folderTrust {
	for i := range s.Folders {
		if s.Folders[i].Folder == folder {
			return &s.Folders[i]
		}
	}
	return nil
}

// readFolderTrusts reads the store. Anything but a readable file of a known
// version is an error, and trusts nothing.
func readFolderTrusts() (s folderTrusts, path string, err error) {
	home := Home()
	if !filepath.IsAbs(home) {
		return s, "", errors.New("the OnlyBash folder is not an absolute path (is HOME set?)")
	}
	path = filepath.Join(home, FolderTrustFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return folderTrusts{Version: folderTrustVersion}, path, nil
	}
	if err != nil {
		return s, path, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return folderTrusts{}, path, fmt.Errorf("%s: %w (delete it to start again)", path, err)
	}
	if s.Version != folderTrustVersion {
		return folderTrusts{}, path, fmt.Errorf("%s: version %d is not known to this OnlyBash", path, s.Version)
	}
	return s, path, nil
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
			f := s.find(folder)
			if f == nil {
				s.Folders = append(s.Folders, folderTrust{Folder: folder})
				f = &s.Folders[len(s.Folders)-1]
			}
			edit(f)
			f.At = time.Now().UTC().Truncate(time.Second)
			s.Folders = slices.DeleteFunc(s.Folders, func(f folderTrust) bool { return len(f.Hashes) == 0 && f.Refused == "" })
			return s, nil
		})
	}
	if err != nil {
		return fmt.Errorf("folder trust: %w", err)
	}
	return nil
}

func trustHash(folder, hash string) error {
	return changeFolderTrust(folder, func(f *folderTrust) {
		f.Hashes = append(slices.DeleteFunc(f.Hashes, func(h string) bool { return h == hash }), hash)
		f.Hashes = f.Hashes[max(0, len(f.Hashes)-maxFolderHashes):]
		f.Refused = ""
	})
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
	f := store.find(folderOf(path))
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
	Hash    string   // stands for exactly these settings
	Trusted bool
	Refused bool
}

// AskAboutFolder returns the question about projectDir's settings.local.json,
// or nil when there is nothing to decide: no such file, nothing risky in it,
// or a repository, where git says whose file it is.
func AskAboutFolder(projectDir string) (*FolderQuestion, error) {
	dir, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, err
	}
	path := LocalProjectSettingsPath(dir)
	s, err := readSettings(path)
	if err != nil {
		return nil, err
	}
	risky := s.risky()
	if len(risky) == 0 || notOwn(path) != untrusted {
		return nil, nil
	}
	q := &FolderQuestion{Folder: folderOf(path), Path: path}
	if q.Hash, err = riskyHash(risky); err != nil {
		return nil, err
	}
	if _, _, err := readFolderTrusts(); err != nil {
		return nil, fmt.Errorf("folder trust: %w", err)
	}
	why := distrusted(path, risky)
	q.Trusted, q.Refused = why == "", Dropped{why: why}.Refused()
	for _, k := range slices.Sorted(maps.Keys(risky)) {
		q.Lines = append(q.Lines, printable(k+" = "+shown(k, risky[k])))
	}
	return q, nil
}

// Answer records the person's decision on exactly what q showed.
func (q *FolderQuestion) Answer(trust bool) error {
	if trust {
		return trustHash(q.Folder, q.Hash)
	}
	return changeFolderTrust(q.Folder, func(f *folderTrust) { f.Hashes, f.Refused = nil, q.Hash })
}

// ForgetFolder removes the answer about a folder.
func ForgetFolder(projectDir string) error {
	return changeFolderTrust(folderOf(LocalProjectSettingsPath(projectDir)), func(f *folderTrust) { f.Hashes, f.Refused = nil, "" })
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

// printable is s with every character that could disturb a terminal, or hide
// what is there, written out.
func printable(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strconv.IsPrint(r) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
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
				return fmt.Errorf("nothing written: the settings already in %s do not count until you trust the folder: %s", plain(path), TrustCommand(folderOf(path)))
			}
		}
		return nil
	}
	hash, err := riskyHash(risky)
	if err != nil {
		return err
	}
	if err := trustHash(folderOf(path), hash); err != nil {
		return fmt.Errorf("nothing written: %w", err)
	}
	return nil
}
