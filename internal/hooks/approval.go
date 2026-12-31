package hooks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/rogpeppe/go-internal/lockedfile"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// StoreFile is the approval store, in the user's OnlyBash folder and never
// in a project.
const StoreFile = "hook-approvals.json"

const storeVersion = 1

// Decisions a person can record.
const (
	Approved = "approved"
	Denied   = "denied"
)

// userProject is how the user's own settings file is named in the store.
const userProject = "~"

type approval struct {
	Project   string            `json:"project"`
	File      string            `json:"file"`
	Hash      string            `json:"hash"`
	Files     map[string]string `json:"files,omitempty"`
	Decision  string            `json:"decision"`
	DecidedAt time.Time         `json:"decided_at"`
}

type approvals struct {
	Version   int        `json:"version"`
	Approvals []approval `json:"approvals"`
}

// storePath is the approval store. A home that is not absolute depends on
// the working directory, which can be a stranger's repository.
func storePath() (string, error) {
	home := config.Home()
	if !filepath.IsAbs(home) {
		return "", errors.New("hook approvals: the OnlyBash folder is not an absolute path (is HOME set?)")
	}
	return filepath.Join(home, StoreFile), nil
}

// readStore reads the store. Anything but a readable file of a known
// version is an error, and approves nothing.
func readStore() (approvals, error) {
	path, err := storePath()
	if err != nil {
		return approvals{}, err
	}
	data, err := disk.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return approvals{Version: storeVersion}, nil
	}
	if err != nil {
		return approvals{}, errs.Errorf("hook approvals: %w", err)
	}
	var s approvals
	if err := json.Unmarshal(data, &s); err != nil {
		return approvals{}, errs.Errorf("hook approvals %s: %w (delete it to start again)", path, err)
	}
	if s.Version != storeVersion {
		return approvals{}, errs.Errorf("hook approvals %s: version %d is not known to this OnlyBash", path, s.Version)
	}
	return s, nil
}

func (s approvals) find(project, file string) (approval, bool) {
	for _, a := range s.Approvals {
		if a.Project == project && a.File == file {
			return a, true
		}
	}
	return approval{}, false
}

// changeStore applies edit to the store under its lock.
func changeStore(edit func(*approvals)) error {
	path, err := storePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return errs.Errorf("hook approvals: %w", err)
	}
	unlock, err := lockedfile.MutexAt(path + ".lock").Lock()
	if err != nil {
		return errs.Errorf("lock hook approvals: %w", disk.Explain(err))
	}
	defer unlock()
	s, err := readStore()
	if err != nil {
		return err
	}
	edit(&s)
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return errs.Errorf("hook approvals: %w", err)
	}
	if err := disk.Replace(path, append(data, '\n'), 0o600); err != nil {
		return errs.Errorf("hook approvals: %w", err)
	}
	return nil
}

// Decide records a person's decision about exactly the content src holds:
// what they were shown, not what the file says by now.
func Decide(src Source, decision string) error {
	if decision != Approved && decision != Denied {
		return errs.Errorf("decision %q: use %s or %s", decision, Approved, Denied)
	}
	if src.Project == "" || src.File == "" || src.Hash == "" {
		return errors.New("these hooks take no approval")
	}
	return changeStore(func(s *approvals) {
		s.remove(src.Project, src.File)
		s.Approvals = append(s.Approvals, approval{Project: src.Project, File: src.File, Hash: src.Hash,
			Files: src.Files, Decision: decision, DecidedAt: time.Now().UTC().Truncate(time.Second)})
	})
}

// ProjectDecisions counts the decisions about the files of a project, and with
// forget removes them, so that its hooks wait for a person again. in says
// whether a folder belongs to it.
func ProjectDecisions(in func(dir string) bool, forget bool) (n int, err error) {
	s, err := readStore()
	if err != nil {
		return 0, err
	}
	for _, a := range s.Approvals {
		if in(a.Project) {
			n++
		}
	}
	if n > 0 && forget {
		err = changeStore(func(s *approvals) {
			s.Approvals = slices.DeleteFunc(s.Approvals, func(a approval) bool { return in(a.Project) })
		})
	}
	return n, err
}

// Revoke forgets the decision about src's file.
func Revoke(src Source) error {
	if src.Project == "" || src.File == "" {
		return errors.New("these hooks take no approval")
	}
	return changeStore(func(s *approvals) { s.remove(src.Project, src.File) })
}

func (s *approvals) remove(project, file string) {
	s.Approvals = slices.DeleteFunc(s.Approvals, func(a approval) bool { return a.Project == project && a.File == file })
}

// contentHash is the pinned hash of a file's hooks. The file's name is part
// of it, so an approval of one file never covers another. version is 2 for a
// file with session events and 3 for one with StopFailure (eventVersion): who
// approved it before OnlyBash had them was told that they do not run.
func contentHash(version int, file string, canon []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "onlybash-hooks-v%d\n%s\n", version, file)
	h.Write(canon)
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// approvalHash covers the definitions and the scripts: the one value a
// person passes to `onlybash hooks approve --hash`.
func approvalHash(hash string, files map[string]string) string {
	h := sha256.New()
	fmt.Fprintf(h, "onlybash-hooks-approval-v1\n%q\n", hash)
	for _, w := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(h, "%q %q\n", w, files[w])
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// changes says what differs between an earlier decision and src.
func (a approval) changes(src Source) []string {
	var out []string
	if a.Hash != src.Hash {
		out = append(out, "the hook definitions changed")
	}
	words := map[string]bool{}
	for w := range a.Files {
		words[w] = true
	}
	for w := range src.Files {
		words[w] = true
	}
	for _, w := range slices.Sorted(maps.Keys(words)) {
		was, now := a.Files[w], src.Files[w]
		switch {
		case was == now:
		case now == "":
			out = append(out, w+" is gone")
		case was == "":
			out = append(out, w+" is new")
		default:
			out = append(out, w+" changed")
		}
	}
	return out
}

// WasApproved reports whether the person approved exactly what src holds. An
// approval store that cannot be read approves nothing.
func WasApproved(src Source) bool {
	s, err := readStore()
	a, ok := s.find(src.Project, src.File)
	return err == nil && ok && a.Decision == Approved && a.Hash == src.Hash
}

// WasDecided reports whether there is a decision about src's file, whatever it
// held then.
func WasDecided(src Source) bool {
	s, _ := readStore()
	_, ok := s.find(src.Project, src.File)
	return ok
}
