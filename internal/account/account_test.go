package account

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/account/accounttest"
	"github.com/jymchng/onlybash/internal/auth"
)

func site(t *testing.T) *accounttest.Site {
	t.Helper()
	s := accounttest.Start()
	o, k := origin, publicKeys
	origin, publicKeys = s.URL, accounttest.PublicKeys
	t.Cleanup(func() { origin, publicKeys = o, k; s.Close() })
	return s
}

func get(t *testing.T, address string) (int, string) {
	t.Helper()
	resp, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func signIn(t *testing.T, home string) *Account {
	t.Helper()
	l := Start(Person)
	defer l.Close()
	if status, page := get(t, l.BrowserURL); status != 200 || !strings.Contains(page, "close this page") {
		t.Fatal(status, page)
	}
	token, _, err := l.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a, err := Save(home, token)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSignInAndOut(t *testing.T) {
	site(t)
	home := t.TempDir()
	if _, err := Current(home); !errors.Is(err, ErrSignedOut) {
		t.Fatal(err)
	}
	if a := signIn(t, home); a.String() != "Test Person (person@example.com)" || a.Method() != "GitHub account" {
		t.Errorf("%+v", a)
	}
	if a, err := Current(home); err != nil || a.ID != "github:1" {
		t.Error(a, err)
	}
	file := filepath.Join(home, auth.FileName)
	if info, _ := os.Stat(file); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Error(info.Mode())
	}
	if _, names, _ := auth.NewStore(home).List(); len(names) != 0 {
		t.Error("shown as a provider:", names)
	}
	if was, err := SignOut(home); !was || err != nil {
		t.Error(was, err)
	}
	if _, err := Current(home); !errors.Is(err, ErrSignedOut) {
		t.Error(err)
	}
}

// Any page can send the browser to the port: that neither signs in nor ends
// the sign-in that waits.
func TestForeignCallbacks(t *testing.T) {
	site(t)
	l := Start(Person)
	defer l.Close()
	back := "http://" + l.host + "/callback?code=evil&state="
	for _, u := range []string{back, back + "x", back + url.QueryEscape(l.state) + "x",
		"http://" + l.host + "/other?code=evil&state=" + l.state,
		"http://" + l.host + "/callback?error=access_denied&state=x"} {
		if status, _ := get(t, u); status != http.StatusBadRequest {
			t.Errorf("%s: %d", u, status)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, back+l.state, nil)
	req.Host = "evil.example" // a name that was pointed to 127.0.0.1
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Error(resp, err)
	}
	if l.came.Load() {
		t.Fatal("a foreign callback was taken")
	}
	get(t, l.BrowserURL)
	if _, _, err := l.Wait(t.Context()); err != nil {
		t.Error(err)
	}
}

// A code that another program caught, on whatever port, is of no use without
// the verifier; and one of another sign-in is not taken here.
func TestCodeOfAnotherSignIn(t *testing.T) {
	s := site(t)
	one, two := Start(Person), Start(Person)
	defer one.Close()
	defer two.Close()
	_, code := get(t, one.PasteURL)
	if _, _, err := two.Paste(t.Context(), code); err == nil || !strings.Contains(err.Error(), "invalid_code") {
		t.Error(err)
	}
	if _, _, err := two.Paste(t.Context(), "http://127.0.0.1:1/callback?code="+code+"&state="+one.state); err == nil {
		t.Error("an address of another sign-in was taken")
	}
	posts := len(s.Posts)
	// The terminal broke the line; a whole address is good too.
	if _, a, err := one.Paste(t.Context(), " "+code[:3]+"\n "+code[3:]+"\n"); err != nil || a.Kind != Person {
		t.Error(err)
	}
	_, code = get(t, one.PasteURL)
	if _, _, err := one.Paste(t.Context(), "http://127.0.0.1:1/callback?code="+code+"&state="+one.state); err != nil {
		t.Error(err)
	}
	if len(s.Posts) != posts+2 {
		t.Error(s.Posts)
	}
}

func TestCancelledInTheBrowser(t *testing.T) {
	site(t)
	l := Start(Person)
	defer l.Close()
	if _, page := get(t, "http://"+l.host+"/callback?error=access_denied&state="+l.state); !strings.Contains(page, "Not signed in") {
		t.Error(page)
	}
	if _, _, err := l.Wait(t.Context()); !errors.Is(err, ErrCancelled) {
		t.Error(err)
	}
}

// The page says "signed in" only when it is so.
func TestFailedTrade(t *testing.T) {
	s := site(t)
	s.Set(func(s *accounttest.Site) { s.Refuse = 503 })
	l := Start(Person)
	defer l.Close()
	if _, page := get(t, l.BrowserURL); !strings.Contains(page, "Not signed in") {
		t.Error(page)
	}
	if _, _, err := l.Wait(t.Context()); err == nil || !strings.Contains(err.Error(), "not_set_up") {
		t.Error(err)
	}
}

func TestBadTokens(t *testing.T) {
	site(t)
	now := time.Now()
	good := accounttest.New(Person, now)
	token := accounttest.Sign(good)
	if _, err := read(token); err != nil {
		t.Fatal(err)
	}
	body, sig, _ := strings.Cut(token, ".")
	raw, _ := base64.RawURLEncoding.DecodeString(body)
	other := strings.Replace(string(raw), "person@example.com", "admin@example.com", 1)
	_, foreign, _ := ed25519.GenerateKey(nil)
	with := func(change func(*accounttest.Claims)) string {
		c := good
		change(&c)
		return accounttest.Sign(c)
	}
	for name, bad := range map[string]string{
		"changed":      base64.RawURLEncoding.EncodeToString([]byte(other)) + "." + sig,
		"wrong key":    accounttest.SignWith(good, foreign),
		"unknown kid":  with(func(c *accounttest.Claims) { c.Kid = "other" }),
		"no kid":       with(func(c *accounttest.Claims) { c.Kid = "" }),
		"version":      with(func(c *accounttest.Claims) { c.V = 2 }),
		"kind":         with(func(c *accounttest.Claims) { c.Kind = "root" }),
		"no end":       with(func(c *accounttest.Claims) { c.Exp = 0 }),
		"provider":     with(func(c *accounttest.Claims) { c.Sub = "evil:1" }),
		"no signature": body + ".",
		"no parts":     body,
		"more":         token + ".x",
		"padding":      body + "." + sig + "=",
		"too long":     strings.Repeat("a", maxToken) + "." + sig,
		"empty":        "",
	} {
		if a, err := read(bad); err == nil {
			t.Errorf("%s: taken as %v", name, a)
		} else if strings.Contains(err.Error(), sig) {
			t.Errorf("%s: the error has the token", name)
		}
	}
	a, err := read(with(func(c *accounttest.Claims) { c.Name = "\x1b[2J\nEvil\u202e" }))
	if err != nil || strings.ContainsAny(a.Name, "\x1b\n\u202e") {
		t.Errorf("%q %v", a.Name, err)
	}
}

// The website and the program read the same bytes: a token that its code
// signed, with a key that is not the real one.
func TestTokenOfTheWebsite(t *testing.T) {
	defer func(k string) { publicKeys = k }(publicKeys)
	const token = "eyJ2IjoxLCJraWQiOiI5TU9VRTJkaiIsInN1YiI6ImdpdGh1YjoxMjM0NTY3IiwiZW1haWwiOiJ0ZXN0QGV4YW1wbGUuY29tIiwibmFtZSI6IlRlc3Qgw5xuw69jb2RlIiwia2luZCI6InBlcnNvbiIsImlhdCI6MTgwMDAwMDAwMCwiZXhwIjoxODAyNTkyMDAwLCJhdXRoX3RpbWUiOjE4MDAwMDAwMDB9.rAavkFDZV4DIGoQox_aV85rIEVYUKCgiYIhiMf9GBCfLdzzYsZDf-wz7zFjfL9SS6JyRax4uaFJFVoPuanYcDg"
	if _, err := read(token); err == nil {
		t.Error("the built-in key took a token of a test key")
	}
	publicKeys += ",9MOUE2dj=7B5WmaA5lIcOXxQQYeo-IKfWSLcM5MkEEejrTe2notM"
	a, err := read(token)
	if err != nil || a.ID != "github:1234567" || a.Name != "Test Ünïcode" || a.ExpiresAt.Unix() != 1802592000 || a.LastDay.Unix() != 1800000000+365*24*3600 {
		t.Error(a, err)
	}
	// The key that is built in can be read.
	if keyOf("0Nid8SVD") == nil {
		t.Error("the website's key is not a key")
	}
}

// The end of a login counts from the latest time that was seen.
func TestExpiryAndClocks(t *testing.T) {
	site(t)
	home, now := t.TempDir(), time.Now()
	signIn(t, home)
	day := 24 * time.Hour
	for _, c := range []struct {
		at      time.Duration
		expired bool
	}{{-400 * day, false}, {29 * day, false}, {31 * day, true}, {day, false}} { // the last: wrong for a moment
		if _, err := current(home, now.Add(c.at)); errors.Is(err, ErrExpired) != c.expired || err != nil && !c.expired {
			t.Errorf("after %v: %v", c.at, err)
		}
	}
	// What the daemon wrote down holds for the next program too.
	signIn(t, home)
	s := auth.NewStore(home)
	_ = s.Change(storeKey, func(c *auth.Credential) bool { c.Seen = now.Add(31 * day); return true })
	if _, err := current(home, now.Add(day)); !errors.Is(err, ErrExpired) {
		t.Error("a clock that was set back brought the login back:", err)
	}
	if signIn(t, home); func() error { _, err := current(home, now.Add(day)); return err }() != nil {
		t.Error("signing in again did not help")
	}
}

// Another process replaced the login within one tick of the file system's
// clock: the file has the same time and length, on Windows often.
func TestLoginReplacedAtOnce(t *testing.T) {
	site(t)
	home := t.TempDir()
	path := auth.NewStore(home).Path()
	when := time.Now().Add(-time.Minute)
	put := func(email string) {
		t.Helper()
		c := accounttest.New(Person, time.Now())
		c.Email = email
		if _, err := Save(home, accounttest.Sign(c)); err != nil {
			t.Fatal(err)
		}
		// A time in the file ends without its zeros, so its length varies.
		raw, err := os.ReadFile(path)
		if err != nil || len(raw) > 1000 {
			t.Fatal(len(raw), err)
		}
		if err := os.WriteFile(path, append(raw, bytes.Repeat([]byte("\n"), 1000-len(raw))...), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	put("one@example.com")
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	put("two@example.com")
	if a, err := Current(home); err != nil || a.Email != "two@example.com" {
		t.Fatal(a, err)
	}
	second, err := os.ReadFile(path)
	if err != nil || len(first) != len(second) {
		t.Fatal("not the same length:", len(first), len(second), err)
	}
	// Into the same file, so that not even its identity changes.
	if err := os.WriteFile(path, first, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
	if a, err := Current(home); err != nil || a.Email != "one@example.com" {
		t.Error("the login before is still remembered:", a, err)
	}
}

func TestRenew(t *testing.T) {
	s := site(t)
	home, now := t.TempDir(), time.Now()
	a := signIn(t, home)
	s.Posts = nil
	day := 24 * time.Hour
	if err := renew(t.Context(), home, now.Add(6*day), true); err != nil || len(s.Posts) != 0 {
		t.Error("renewed too early:", s.Posts, err)
	}
	later := now.Add(8 * day)
	s.Set(func(s *accounttest.Site) { s.Now = func() time.Time { return later }; s.Refuse = 503 })
	if err := renew(t.Context(), home, later, true); err == nil {
		t.Error("no error")
	}
	if b, err := current(home, later); err != nil || !b.ExpiresAt.Equal(a.ExpiresAt) {
		t.Error("a website that is down took the login away:", err)
	}
	s.Set(func(s *accounttest.Site) { s.Refuse = 0 })
	if err := renew(t.Context(), home, later, true); err != nil {
		t.Error(err)
	}
	if b, err := current(home, now.Add(35*day)); err != nil || !b.ExpiresAt.After(a.ExpiresAt) {
		t.Error(b, err)
	}
	// Signed out while the answer was on its way.
	store := auth.NewStore(home)
	c, _, _ := store.Get(storeKey)
	_, _ = SignOut(home)
	if err := replace(store, c.AccessToken, func(c *auth.Credential) {}); err != nil {
		t.Error(err)
	}
	if _, err := Current(home); !errors.Is(err, ErrSignedOut) {
		t.Error("renewing signed in again:", err)
	}
}

// The token goes to no other address, and no error has it.
func TestTokenStaysHere(t *testing.T) {
	s := site(t)
	home := t.TempDir()
	signIn(t, home)
	c, _, _ := auth.NewStore(home).Get(storeKey)
	reached := false
	mux := http.NewServeMux()
	mux.HandleFunc("/elsewhere", func(http.ResponseWriter, *http.Request) { reached = true })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	})
	s.Config.Handler = mux
	err := renew(t.Context(), home, time.Now().Add(8*24*time.Hour), true)
	if err == nil || reached || strings.Contains(err.Error(), c.AccessToken) {
		t.Error(reached, err)
	}
	s.Close()
	if err = renew(t.Context(), home, time.Now().Add(8*24*time.Hour), true); err == nil || strings.Contains(err.Error(), c.AccessToken) {
		t.Error(err)
	}
}

func TestTokenOfTheEnvironment(t *testing.T) {
	site(t)
	defer func() { env.token = "" }()
	home := t.TempDir()
	t.Setenv(TokenVar, accounttest.Token(Automation))
	TakeEnv()
	if _, there := os.LookupEnv(TokenVar); there || slices.ContainsFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, TokenVar) }) {
		t.Error("a command would get the token")
	}
	if a, err := Current(home); err != nil || !a.FromEnv || len(Env()) != 1 {
		t.Error(a, err)
	}
	if _, err := Save(home, env.token); err == nil {
		t.Error("a token for automation was stored as a person's login")
	}
	if _, err := current(home, time.Now().AddDate(1, 0, 1)); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Error(err)
	}
	env.token = "nonsense-secret"
	if _, err := Current(home); err == nil || !strings.Contains(err.Error(), TokenVar) || strings.Contains(err.Error(), "nonsense") {
		t.Error(err)
	}
}

// A file that others can read is closed again.
func TestOpenFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no modes")
	}
	site(t)
	home := t.TempDir()
	signIn(t, home)
	file := filepath.Join(home, auth.FileName)
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Current(home); err != nil {
		t.Error(err)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 {
		t.Error(info.Mode())
	}
}

// A person who does nothing blocks nobody.
func TestWaitEnds(t *testing.T) {
	site(t)
	l := Start(Automation)
	defer l.Close()
	if !strings.Contains(l.PasteURL, "kind=automation") || strings.Contains(l.PasteURL, "port=") || strings.Contains(l.BrowserURL, l.verifier) {
		t.Error(l.PasteURL)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := l.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
}

// A clock that is wrong for a moment, with the website there and without.
func TestClockJump(t *testing.T) {
	s := site(t)
	home, now, day := t.TempDir(), time.Now(), 24*time.Hour
	signIn(t, home)
	s.Set(func(s *accounttest.Site) { s.Refuse = 503 })
	if err := renew(t.Context(), home, now.Add(60*day), false); err == nil {
		t.Error("no error")
	}
	if _, err := current(home, now.Add(time.Minute)); err != nil {
		t.Error("signed out by a clock that was wrong for a moment:", err)
	}
	// It stayed: that is the time, and setting it back does not help.
	_ = renew(t.Context(), home, now.Add(31*day), true)
	if _, err := current(home, now.Add(day)); !errors.Is(err, ErrExpired) {
		t.Error("the clock was set back:", err)
	}
	s.Set(func(s *accounttest.Site) { s.Refuse = 0; s.Now = func() time.Time { return now.Add(2 * day) } })
	if err := renew(t.Context(), home, now.Add(2*day), true); err != nil {
		t.Error(err)
	}
	if _, err := current(home, now.Add(2*day)); err != nil {
		t.Error("the website's word does not count:", err)
	}
	if !steady(now, now.Add(time.Hour), time.Hour) || steady(now, now.Add(60*day), time.Hour) || steady(now, now.Add(-day), time.Hour) || steady(time.Time{}, now, 0) {
		t.Error("steady")
	}
}

func TestWebsiteWithAWrongClock(t *testing.T) {
	s := site(t)
	home, now := t.TempDir(), time.Now()
	signIn(t, home)
	s.Set(func(s *accounttest.Site) { s.Now = func() time.Time { return now.AddDate(0, 0, -60) } })
	later := now.AddDate(0, 0, 8)
	if err := renew(t.Context(), home, later, true); err != nil {
		t.Error(err)
	}
	if _, err := current(home, later); err != nil {
		t.Error("the website signed the person out:", err)
	}
}

func TestEndedTokenOfTheEnvironment(t *testing.T) {
	site(t)
	home := t.TempDir()
	t.Setenv(TokenVar, accounttest.Sign(accounttest.New(Automation, time.Now().AddDate(-2, 0, 0))))
	TakeEnv()
	defer func() { env.token = "" }()
	if _, err := Current(home); err == nil || !strings.Contains(err.Error(), TokenVar+" has expired") {
		t.Error(err)
	}
	signIn(t, home)
	if a, err := Current(home); err != nil || a.FromEnv {
		t.Error("it hides the stored login:", a, err)
	}
	if EnvProblem() == nil {
		t.Error("nobody is told")
	}
}

func TestDamagedFile(t *testing.T) {
	site(t)
	for _, was := range []string{"", `{"credentials":{"codex":{"key":"keep-me"`, `{"credentials":3}`} {
		home := t.TempDir()
		path := auth.NewStore(home).Path()
		if err := os.WriteFile(path, []byte(was), 0o600); err != nil {
			t.Fatal(err)
		}
		a := signIn(t, home)
		aside, _ := filepath.Glob(path + ".damaged-*")
		if len(aside) != 1 || !strings.Contains(a.Note, aside[0]) {
			t.Fatalf("%q: %q %q", was, aside, a.Note)
		}
		if b, _ := os.ReadFile(aside[0]); string(b) != was {
			t.Errorf("%q became %q", was, b)
		}
		if _, err := Current(home); err != nil {
			t.Error(err)
		}
	}
}

func TestClockAheadAtSignIn(t *testing.T) {
	site(t)
	a, err := Save(t.TempDir(), accounttest.Sign(accounttest.New(Person, time.Now().AddDate(0, 0, -40))))
	if err != nil || !strings.Contains(a.Note, "Set the clock right") {
		t.Error(a, err)
	}
}

// Renewed for a year, then the person signs in again, and is told before.
func TestLastDayOfRenewing(t *testing.T) {
	s := site(t)
	home, start, day := t.TempDir(), time.Now(), 24*time.Hour
	first := signIn(t, home)
	at := start
	s.Set(func(s *accounttest.Site) { s.Now = func() time.Time { return at } })
	for d := range 365 {
		s.Set(func(*accounttest.Site) { at = start.Add(time.Duration(d) * day) })
		if err := renew(t.Context(), home, at, true); err != nil {
			t.Fatalf("day %d: %v", d, err)
		}
		a, err := current(home, at)
		if err != nil {
			t.Fatalf("day %d: %v", d, err)
		}
		if soon := a.EndsSoon(at) != ""; soon != (d >= 352) && d != 351 { // 351 is one second or none too early
			t.Fatalf("day %d: told: %v, ends %v", d, soon, a.ExpiresAt)
		}
	}
	if n := len(s.Posts); n > 60 {
		t.Errorf("the website was asked %d times", n)
	}
	if _, err := current(home, first.LastDay.Add(time.Second)); !errors.Is(err, ErrExpired) {
		t.Error(err)
	}
}

// Before somebody signs in, the website is asked nothing.
func TestNothingSentWithoutALogin(t *testing.T) {
	s := site(t)
	var asked atomic.Int32
	s.Config.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) })
	home := t.TempDir()
	_, _ = Current(home)
	if err := renew(t.Context(), home, time.Now(), true); err != nil || asked.Load() != 0 {
		t.Error(asked.Load(), err)
	}
	if _, err := os.Stat(auth.NewStore(home).Path()); err == nil {
		t.Error("a file was written")
	}
}

// The website gets its providers while this program runs.
func TestReadyWithoutANewRelease(t *testing.T) {
	s := site(t)
	for _, down := range []bool{true, false} {
		s.Set(func(s *accounttest.Site) { s.NotSetUp = down })
		l := Start(Person)
		if err := l.Ready(t.Context()); (err != nil) != down {
			t.Errorf("not set up: %v, says %v", down, err)
		}
		l.Close()
	}
}
