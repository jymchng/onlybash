// Package account is the person's OnlyBash account: the sign-in at
// onlybash.uvwx.ai with Google or GitHub, the token that it gives, and where
// that is kept. It has nothing to do with the logins of model providers
// (package auth), whose file it shares.
//
// The token is a statement signed by the website, which is checked here
// without the network. It goes to that website alone, and only to be renewed.
// Nothing here logs it, and no error has it.
package account

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/termtext"
)

// A test build signs with a key of its own and talks to a stand-in: it sets
// these with -ldflags -X. Nothing changes them in a program that was built.
var (
	origin = "https://onlybash.uvwx.ai"
	// publicKeys are the keys that sign, "kid=base64url" with commas between:
	// more than one, so that a key can be changed. The new one goes out in a
	// release before the website signs with it, and the old one stays for 365
	// days after its last token: one for automation lasts so long.
	publicKeys = "0Nid8SVD=6XH5O1PWYr2-KR0yFT3ursu2VYVRoffFOsLeMxH7gFY"
)

// TokenVar has a token for automation (onlybash setup-token).
const TokenVar = "ONLYBASH_LOGIN_TOKEN"

// Kinds of token.
const (
	Person     = "person"
	Automation = "automation"
)

const (
	storeKey    = "account:onlybash"
	storeType   = "account"
	signedFirst = "onlybash-cli."
	maxToken    = 8 << 10
	renewAfter  = 7 * 24 * time.Hour
)

var (
	// ErrSignedOut says that there is no token.
	ErrSignedOut = errors.New("you are not signed in to OnlyBash")
	// ErrExpired says that the token was good once.
	ErrExpired = errors.New("your OnlyBash login has expired")
	errInvalid = errors.New("the stored OnlyBash login is not valid")
)

// Account is who signed in.
type Account struct {
	_         [0]func()
	ID        string // google:… or github:…
	Email     string
	Name      string
	Kind      string
	IssuedAt  time.Time
	ExpiresAt time.Time
	LastDay   time.Time // of a person: no renewal goes beyond, a year after signing in
	FromEnv   bool      // of TokenVar
	Note      string    // what the person should know after Save
}

// Method is how they signed in.
func (a *Account) Method() string {
	if strings.HasPrefix(a.ID, "github:") {
		return "GitHub account"
	}
	return "Google account"
}

// String is the person as they are shown.
func (a *Account) String() string {
	if a.Name == "" || a.Name == a.Email {
		return a.Email
	}
	return a.Name + " (" + a.Email + ")"
}

// read checks the signature of token and what it says, but not the time.
func read(token string) (*Account, error) {
	body, sig, ok := strings.Cut(token, ".")
	if !ok || len(token) > maxToken {
		return nil, errInvalid
	}
	raw, err1 := base64.RawURLEncoding.Strict().DecodeString(body)
	signature, err2 := base64.RawURLEncoding.Strict().DecodeString(sig)
	var c struct {
		V           int
		Kid, Sub    string
		Email, Name string
		Kind        string
		Iat, Exp    int64
		Auth        int64 `json:"auth_time"`
	}
	if err1 != nil || err2 != nil || json.Unmarshal(raw, &c) != nil {
		return nil, errInvalid
	}
	key := keyOf(c.Kid)
	if key == nil || !ed25519.Verify(key, []byte(signedFirst+body), signature) {
		return nil, errInvalid
	}
	if c.V != 1 || c.Kind != Person && c.Kind != Automation || c.Exp <= c.Iat || c.Email == "" ||
		!strings.HasPrefix(c.Sub, "google:") && !strings.HasPrefix(c.Sub, "github:") {
		return nil, errInvalid
	}
	return &Account{ID: c.Sub, Email: shown(c.Email), Name: shown(c.Name), Kind: c.Kind,
		IssuedAt: time.Unix(c.Iat, 0), ExpiresAt: time.Unix(c.Exp, 0),
		LastDay: time.Unix(c.Auth, 0).Add(365 * 24 * time.Hour)}, nil
}

func keyOf(kid string) ed25519.PublicKey {
	for _, k := range strings.Split(publicKeys, ",") {
		id, key, _ := strings.Cut(k, "=")
		if raw, err := base64.RawURLEncoding.DecodeString(key); id != "" && id == kid && err == nil && len(raw) == ed25519.PublicKeySize {
			return raw
		}
	}
	return nil
}

// shown is a name for the terminal: people choose theirs.
func shown(s string) string {
	s = termtext.Printable(strings.Join(strings.Fields(s), " "))
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100]) + "…"
	}
	return s
}

// at is the time that counts for a token: a clock that was set back does not
// make it last longer, and one that is behind does not make it too new.
func (a *Account) at(now, seen time.Time) time.Time {
	for _, t := range []time.Time{seen, a.IssuedAt} {
		if t.After(now) {
			now = t
		}
	}
	return now
}

var env struct {
	sync.Mutex
	token string
}

// TakeEnv takes the token of the environment out of it, so that no program
// started from here gets it: no command, hook, MCP server or status line.
func TakeEnv() {
	if v, ok := os.LookupEnv(TokenVar); ok {
		env.Lock()
		env.token = strings.TrimSpace(v)
		env.Unlock()
		_ = os.Unsetenv(TokenVar)
	}
}

// Env gives it on to OnlyBash's own daemon.
func Env() []string {
	if t := envToken(); t != "" {
		return []string{TokenVar + "=" + t}
	}
	return nil
}

func envToken() string {
	env.Lock()
	defer env.Unlock()
	return env.token
}

// Current is who is signed in, on this computer or through TokenVar. The error
// is ErrSignedOut, ErrExpired, or says what is wrong.
func Current(home string) (*Account, error) { return current(home, time.Now()) }

// A token of TokenVar that is no longer good does not hide a login that is.
func current(home string, now time.Time) (*Account, error) {
	a, envErr := ofEnv(now)
	if a != nil {
		return a, nil
	}
	a, err := ofFile(home, now)
	if err != nil && envErr != nil {
		return nil, envErr
	}
	return a, err
}

// EnvProblem is what is wrong with the token of TokenVar, if there is one.
func EnvProblem() error {
	_, err := ofEnv(time.Now())
	return err
}

func ofEnv(now time.Time) (*Account, error) {
	t := envToken()
	if t == "" {
		return nil, nil
	}
	a, err := read(t)
	if err != nil {
		return nil, errs.Errorf("%s is not a valid token: make a new one with `onlybash setup-token`", TokenVar)
	}
	a.FromEnv = true
	if !a.at(now, time.Time{}).Before(a.ExpiresAt) {
		return nil, errs.Errorf("%s has expired: make a new one with `onlybash setup-token`", TokenVar)
	}
	return a, nil
}

// The file is read each time: nothing about a file says for certain that it is
// still the same one, and the daemon and other sessions write it too.
func ofFile(home string, now time.Time) (*Account, error) {
	c, a, err := stored(auth.NewStore(home))
	if err != nil {
		return nil, err
	}
	// Not the latest time that this process saw: a clock can be wrong for a
	// moment, as after a virtual machine slept. renew writes down what stayed.
	if !a.at(now, c.Seen).Before(a.ExpiresAt) {
		return a, ErrExpired
	}
	return a, nil
}

func stored(store *auth.Store) (auth.Credential, *Account, error) {
	c, ok, err := store.Get(storeKey)
	if err != nil {
		return c, nil, err
	}
	if !ok || c.AccessToken == "" {
		return c, nil, ErrSignedOut
	}
	a, err := read(c.AccessToken)
	if err == nil && a.Kind != Person {
		err = errInvalid // one for automation does not belong into the file
	}
	return c, a, err
}

// save keeps token for home. A file that is damaged would hold up every
// sign-in: it is moved away, not lost, as other keys may be in it.
func save(home, token string, a *Account) error {
	store := auth.NewStore(home)
	aside, err := store.SetAside()
	if err != nil {
		return err
	}
	if aside != "" {
		a.Note = fmt.Sprintf("%s was damaged and is now %s. Keys of model providers that were in it have to be set again.", store.Path(), aside)
	}
	return store.Put(storeKey, auth.Credential{Type: storeType, AccessToken: token, Email: a.Email,
		ExpiresAt: a.ExpiresAt.UTC(), Seen: a.IssuedAt.UTC()})
}

// SignOut forgets the login of this computer and reports whether there was one.
func SignOut(home string) (bool, error) { return auth.NewStore(home).Delete(storeKey) }

// EndsSoon is a sentence for the last 14 days of a login, else "". One that
// can be renewed does not get there while the website answers.
func (a *Account) EndsSoon(now time.Time) string {
	return a.EndsSoonIn(now, func(text string) string { return text }, func(t time.Time) string { return t.Format("2 January 2006") })
}

// EndsSoonIn is EndsSoon with its formats passed through say, which may
// translate them, and its day through day.
func (a *Account) EndsSoonIn(now time.Time, say func(string) string, day func(time.Time) string) string {
	if a.ExpiresAt.Sub(now) >= 14*24*time.Hour {
		return ""
	}
	end := day(a.ExpiresAt.Local())
	if a.FromEnv {
		return fmt.Sprintf(say("The token in %s ends on %s: make a new one with `onlybash setup-token`."), TokenVar, end)
	}
	return fmt.Sprintf(say("Your OnlyBash login ends on %s: sign in again with /login or `onlybash login`."), end)
}

// Until is when a login ends, for a sentence.
func (a *Account) Until() string {
	return fmt.Sprintf("until %s", a.ExpiresAt.Local().Format("2 January 2006"))
}
