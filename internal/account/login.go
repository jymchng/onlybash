package account

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

var (
	// ErrCancelled says that the person chose Cancel on the page.
	ErrCancelled = errors.New("the sign-in was cancelled in the browser")
	errAnswer    = errors.New("the website gave an answer that is not a valid login; this OnlyBash may be too old: onlybash update")
)

var httpClient = &http.Client{Transport: netenv.Default(), Timeout: 30 * time.Second, CheckRedirect: noRedirect}

// Login is a sign-in that waits for the person's browser. The secret verifier
// never leaves this process before the code is exchanged, so a code alone is
// of no use to anybody.
type Login struct {
	_ [0]func()
	// BrowserURL comes back to this program by itself. PasteURL is for a
	// browser on another computer: its page shows a code to paste.
	BrowserURL, PasteURL string

	kind, verifier, state, host string
	server                      *http.Server
	back                        chan result // from the browser
	came                        atomic.Bool
	once                        sync.Once
}

type result struct {
	token string
	who   *Account
	err   error
}

// Start begins a sign-in for kind. Without a free port on this computer there
// is only the PasteURL.
func Start(kind string) *Login {
	l := &Login{kind: kind, verifier: random(), state: random(), back: make(chan result, 1)}
	sum := sha256.Sum256([]byte(l.verifier))
	q := url.Values{"challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "state": {l.state}}
	if kind != Person {
		q.Set("kind", kind)
	}
	l.PasteURL = origin + "/auth/cli?" + q.Encode()
	l.BrowserURL = l.PasteURL
	if ln, err := net.Listen("tcp4", "127.0.0.1:0"); err == nil {
		l.host = ln.Addr().String()
		q.Set("port", fmt.Sprint(ln.Addr().(*net.TCPAddr).Port))
		l.BrowserURL = origin + "/auth/cli?" + q.Encode()
		l.server = &http.Server{Handler: l, ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = l.server.Serve(ln) }()
	}
	return l
}

// Ready is why the website cannot take a sign-in now, before a browser opens a
// page that leads nowhere.
func (l *Login) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.PasteURL, nil)
	if err != nil {
		return err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return noAnswer(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 500 {
		return nil
	}
	if page, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10)); bytes.Contains(page, []byte("not set up yet")) {
		return errs.Errorf("%s has no sign-in yet: Google and GitHub are not set up there. Nothing was changed; try again later", origin)
	}
	return errs.Errorf("%s cannot sign you in now (HTTP %d); try again later", origin, resp.StatusCode)
}

func noAnswer(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return errs.Errorf("%s does not answer: %w", origin, err)
}

// Close ends it. It can be called more than once.
func (l *Login) Close() {
	l.once.Do(func() {
		if l.server != nil {
			go func() { // the browser gets its answer first
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = l.server.Shutdown(ctx)
				_ = l.server.Close()
			}()
		}
	})
}

// ServeHTTP takes the browser's way back. Any page can send a browser here, so
// what does not have this sign-in's state changes nothing.
func (l *Login) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	calls.SetHeader(w.Header(), "Cache-Control", "no-store")
	calls.SetHeader(w.Header(), "Referrer-Policy", "no-referrer")
	if r.Method != http.MethodGet || r.URL.Path != "/callback" || r.Host != l.host || !l.same(q.Get("state")) {
		http.Error(w, "This is not the sign-in that OnlyBash is waiting for.", http.StatusBadRequest)
		return
	}
	if !l.came.CompareAndSwap(false, true) { // the first one counts
		http.Error(w, "OnlyBash has this answer already. Go back to your terminal.", http.StatusConflict)
		return
	}
	res := result{err: ErrCancelled}
	if code := q.Get("code"); code != "" {
		// Not r's context: the person may close the page at once.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res.token, res.who, res.err = l.exchange(ctx, code)
	}
	if res.err != nil {
		http.Error(w, "Not signed in. Go back to your terminal.", http.StatusBadRequest)
	} else {
		http.Redirect(w, r, origin+"/auth/cli/done", http.StatusSeeOther)
	}
	l.back <- res
}

func (l *Login) same(state string) bool {
	return subtle.ConstantTimeCompare([]byte(state), []byte(l.state)) == 1
}

// Wait waits for the browser and gives the token it brought.
func (l *Login) Wait(ctx context.Context) (string, *Account, error) {
	select {
	case <-ctx.Done():
		return "", nil, ctx.Err()
	case r := <-l.back:
		return r.token, r.who, r.err
	}
}

// Paste takes the code that the page shows, or the whole address of a page
// that the browser could not open.
func (l *Login) Paste(ctx context.Context, text string) (string, *Account, error) {
	text = strings.Join(strings.Fields(text), "") // a terminal breaks lines
	if strings.Contains(text, "://") {
		u, err := url.Parse(text)
		if err != nil || !l.same(u.Query().Get("state")) {
			return "", nil, errors.New("this address is not of this sign-in: open the address above and try again")
		}
		text = u.Query().Get("code")
		if text == "" {
			return "", nil, ErrCancelled
		}
	}
	if text == "" {
		return "", nil, errors.New("there is no code in it")
	}
	return l.exchange(ctx, text)
}

func (l *Login) exchange(ctx context.Context, code string) (string, *Account, error) {
	body, _ := json.Marshal(map[string]string{"code": code, "verifier": l.verifier, "kind": l.kind})
	token, a, err := fetch(ctx, "/auth/cli/token", "", body)
	if err == nil && a.Kind != l.kind {
		err = errAnswer
	}
	if err != nil {
		return "", nil, err
	}
	return token, a, nil
}

// notSavedError is a sign-in that worked and could not be kept.
type notSavedError struct{ error }

func (e notSavedError) Unwrap() error { return e.error }

// NotSaved reports a sign-in that failed only when it was to be saved.
func NotSaved(err error) bool {
	var e notSavedError
	return errors.As(err, &e)
}

// Save makes token the login of this computer.
func Save(home, token string) (*Account, error) {
	a, err := read(token)
	if err != nil {
		return nil, err
	}
	if a.Kind != Person {
		return nil, errInvalid
	}
	if err := save(home, token, a); err != nil {
		return nil, notSavedError{errs.Errorf("the login could not be saved: %w", err)}
	}
	if now := time.Now(); !now.Before(a.ExpiresAt) {
		a.Note = strings.TrimSpace(a.Note + " This computer's clock says " + now.Format("2 January 2006") + ", when this login has ended already. Set the clock right.")
	}
	return a, nil
}

// fetch asks the website for a token and checks it. Errors have what the
// website says, never what was sent.
func fetch(ctx context.Context, path, bearer string, body []byte) (string, *Account, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, bytes.NewReader(body))
	if err != nil {
		return "", nil, err
	}
	calls.SetHeader(req.Header, "Content-Type", "application/json")
	if bearer != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+bearer)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", nil, noAnswer(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct{ Token, Error, Message string }
	err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out)
	if resp.StatusCode != http.StatusOK {
		why := shown(out.Message)
		if why == "" {
			why = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", nil, errs.Errorf("%s refused: %s", origin, why)
	}
	if err != nil {
		return "", nil, errAnswer
	}
	a, err := read(out.Token)
	if err != nil {
		return "", nil, errAnswer
	}
	return out.Token, a, nil
}

func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// CanOpenBrowser reports whether this looks like a desktop session rather than
// a headless or remote (SSH) one.
func CanOpenBrowser() bool {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return false
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return true
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	_, err := exec.LookPath("xdg-open")
	return err == nil
}
