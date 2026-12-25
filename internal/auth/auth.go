// Package auth stores credentials in ~/.onlybash/auth.json (mode 0600) and implements ChatGPT sign-in (OAuth, as the Codex CLI does it).
//
// Two kinds of credential live there: API keys pasted by the user
// (`onlybash auth login <provider>`), and ChatGPT OAuth sessions
// (`onlybash auth login codex`), which are refreshed on use. Nothing in
// this package logs or prints a secret.
package auth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// FileName is the credential store inside the OnlyBash home.
const FileName = "auth.json"

// Credential is one stored credential.
type Credential struct {
	_ [0]func()
	// Type is "api_key" or "oauth".
	Type string `json:"type"`
	// Key is the API key for Type "api_key".
	Key string `json:"key,omitempty"`

	// OAuth fields.
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	IDToken      string    `json:"id_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	AccountID    string    `json:"account_id,omitempty"`
	Email        string    `json:"email,omitempty"`
	Plan         string    `json:"plan,omitempty"`

	// Seen is, for the OnlyBash account, the latest time that a clock showed.
	Seen time.Time `json:"seen,omitzero"`

	UpdatedAt time.Time `json:"updated_at"`
}

// Store is the on-disk credential file. Methods are safe for concurrent use
// within one process; writes are atomic (temp file + rename).
type Store struct {
	path string
	mu   sync.Mutex
}

// NewStore opens the store in dir (the OnlyBash home).
//
//go:noinline
func NewStore(dir string) *Store { return &Store{path: filepath.Join(dir, FileName)} }

// Path is the file the store reads and writes.
func (s *Store) Path() string { return s.path }

type fileShape struct {
	Credentials map[string]Credential `json:"credentials"`
}

func (s *Store) read() (fileShape, error) {
	var f fileShape
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return fileShape{Credentials: map[string]Credential{}}, nil
	}
	if err != nil {
		return f, err
	}
	// Others could read it: a copy, or a umask of long ago.
	if info, err := os.Stat(s.path); err == nil && info.Mode()&0o077 != 0 && runtime.GOOS != "windows" {
		_ = os.Chmod(s.path, 0o600)
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return f, errs.Errorf("%s: %w", s.path, err)
	}
	if f.Credentials == nil {
		f.Credentials = map[string]Credential{}
	}
	return f, nil
}

func (s *Store) write(f fileShape) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return disk.Replace(s.path, append(data, '\n'), 0o600)
}

// Get returns the credential for provider, if any.
func (s *Store) Get(provider string) (Credential, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		return Credential{}, false, err
	}
	c, ok := f.Credentials[norm(provider)]
	return c, ok, nil
}

// Put saves the credential for provider.
func (s *Store) Put(provider string, c Credential) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	c.UpdatedAt = time.Now().UTC()
	f.Credentials[norm(provider)] = c
	return s.write(f)
}

// Change lets change edit the credential of provider, and saves it when that
// reports true. There is nothing to do without one.
func (s *Store) Change(provider string, change func(*Credential) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	c, ok := f.Credentials[norm(provider)]
	if !ok || !change(&c) {
		return nil
	}
	c.UpdatedAt = time.Now().UTC()
	f.Credentials[norm(provider)] = c
	return s.write(f)
}

// Delete removes provider's credential; it reports whether one existed.
func (s *Store) Delete(provider string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		return false, err
	}
	if _, ok := f.Credentials[norm(provider)]; !ok {
		return false, nil
	}
	delete(f.Credentials, norm(provider))
	return true, s.write(f)
}

// List returns stored provider names, sorted. The OnlyBash account is no
// provider.
func (s *Store) List() (map[string]Credential, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		return nil, nil, err
	}
	names := make([]string, 0, len(f.Credentials))
	for n, c := range f.Credentials {
		if c.Type == "account" {
			continue
		}
		names = append(names, n)
	}
	sort.Strings(names)
	return f.Credentials, names, nil
}

// APIKey returns the stored API key for provider, or "".
func (s *Store) APIKey(provider string) string {
	c, ok, err := s.Get(provider)
	if err != nil || !ok || c.Type != "api_key" {
		return ""
	}
	return c.Key
}

// Mask renders a secret for display: a short prefix and the last four.
func Mask(secret string) string {
	if len(secret) <= 8 {
		return strings.Repeat("•", len(secret))
	}
	pre := secret[:4]
	if i := strings.LastIndexAny(secret[:min(len(secret), 12)], "-_"); i > 0 {
		pre = secret[:i+1]
	}
	return pre + "…" + secret[len(secret)-4:]
}

func norm(p string) string { return strings.ToLower(strings.TrimSpace(p)) }
