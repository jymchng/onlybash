// Package auth stores provider credentials in ~/.onlybash/auth.json (mode
// 0600) and implements ChatGPT sign-in (OAuth, as the Codex CLI does it).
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
	"sort"
	"strconv"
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

// List returns stored provider names, sorted.
func (s *Store) List() (map[string]Credential, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		return nil, nil, err
	}
	names := make([]string, 0, len(f.Credentials))
	for n := range f.Credentials {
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

// Hidden stands for a secret, or for a word that could be one.
const Hidden = "(hidden)"

// Mask renders a secret for display: of a long one both ends, a quarter of it
// at most. Of a short one the ends would give too much away.
func Mask(secret string) string {
	if len(secret) < 20 {
		return Hidden
	}
	pre := secret[:4]
	if i := strings.LastIndexAny(secret[:12], "-_"); i > 0 {
		pre = secret[:i+1]
	}
	return pre[:min(len(pre), len(secret)/4-4)] + "…" + secret[len(secret)-4:]
}

// Shown quotes a word that somebody typed for a name nobody knows, unless it
// could be a key in the wrong place.
func Shown(word string) string {
	digit := strings.ContainsAny(word, "0123456789")
	switch {
	case len(word) >= 20, len(word) >= 12 && digit, digit && word != strings.ToLower(word),
		strings.HasPrefix(word, "sk-"), strings.HasPrefix(word, "sk_"):
		return Hidden
	}
	return strconv.Quote(word)
}

func norm(p string) string { return strings.ToLower(strings.TrimSpace(p)) }
