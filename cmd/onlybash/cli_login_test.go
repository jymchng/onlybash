package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/account/accounttest"
	"github.com/jymchng/onlybash/internal/account/accounttest/standin"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// visitor opens the address that a sign-in prints and pastes what it shows.
type visitor struct {
	mu    sync.Mutex
	out   bytes.Buffer
	in    *io.PipeWriter
	first string // pasted before
}

func (v *visitor) Write(p []byte) (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.out.Write(p)
	if strings.Contains(string(p), "Paste code here") {
		text := v.first
		if v.first = ""; text == "" {
			for _, line := range strings.Split(v.out.String(), "\n") {
				if strings.HasPrefix(line, "http") {
					if resp, err := http.Get(line); err == nil {
						b, _ := io.ReadAll(resp.Body)
						resp.Body.Close()
						text = string(b)
					}
				}
			}
		}
		go func() { _, _ = io.WriteString(v.in, text+"\n") }()
	}
	return len(p), nil
}

func TestLoginWithACode(t *testing.T) {
	_, stop := standin.Start()
	defer stop()
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	r, w := io.Pipe()
	defer w.Close()
	v := &visitor{in: w, first: "wrong"}
	token, a, err := signIn(account.Person, true, r, true, v)
	if err != nil || a.Email != "person@example.com" {
		t.Fatal(a, err)
	}
	if out := v.out.String(); !strings.Contains(out, "invalid_code") || strings.Contains(out, token) || strings.Contains(out, "port=") {
		t.Errorf("shown:\n%s", out)
	}
	if _, err := account.Save(home, token); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := runCLI([]string{"auth"}, &out, &errb); code != 0 || strings.Contains(out.String(), "account") {
		t.Errorf("auth lists it as a provider:\n%s", out.String())
	}
	out.Reset()
	if code := runCLI([]string{"logout"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "Successfully logged out") {
		t.Errorf("%d %s%s", code, out.String(), errb.String())
	}
	if data, _ := os.ReadFile(filepath.Join(home, "auth.json")); strings.Contains(string(data), token) {
		t.Error("the token is still in the file")
	}
}

// A command of the agent cannot sign in, sign out or print a token.
func TestLoginIsThePersons(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv(sandbox.InCommand, "1")
	for _, cmd := range []string{"login", "logout", "setup-token"} {
		var out, errb bytes.Buffer
		if code := runCLI([]string{cmd}, &out, &errb); code != exitError || !strings.Contains(errb.String(), "only you can do this") {
			t.Errorf("%s: %d %s", cmd, code, errb.String())
		}
	}
}

func TestLoginOfAProviderIsElsewhere(t *testing.T) {
	var out, errb bytes.Buffer
	if code := runCLI([]string{"login", "sk-fake"}, &out, &errb); code != exitUsage || !strings.Contains(errb.String(), "onlybash auth login PROVIDER") || strings.Contains(errb.String(), "sk-fake") {
		t.Errorf("%d %s", code, errb.String())
	}
}

func TestLoginNotSetUp(t *testing.T) {
	site, stop := standin.Start()
	defer stop()
	site.Set(func(s *accounttest.Site) { s.NotSetUp = true })
	var out bytes.Buffer
	_, _, err := signIn(account.Person, false, nil, false, &out)
	if err == nil || !strings.Contains(err.Error(), "Google and GitHub are not set up there") || out.Len() != 0 {
		t.Errorf("%v\n%s", err, out.String())
	}
}

func TestLoginNotice(t *testing.T) {
	_, stop := standin.Start()
	defer stop()
	t.Setenv(account.TokenVar, "") // the one of TestMain
	account.TakeEnv()
	defer standin.SignIn()
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	if n := loginNotice(true); !strings.Contains(n, "onlybash setup-token") || !strings.Contains(n, account.TokenVar) || loginNotice(false) != "" {
		t.Error(n, loginNotice(false))
	}
	for days, soon := range map[int]bool{1: false, 20: true} {
		if _, err := account.Save(home, accounttest.Sign(accounttest.New("person", time.Now().AddDate(0, 0, -days)))); err != nil {
			t.Fatal(err)
		}
		if n := loginNotice(false); soon != strings.Contains(n, "ends on") {
			t.Errorf("%d days: %q", days, n)
		}
	}
}

func TestFirstToday(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	if !firstToday("x") || firstToday("x") {
		t.Error("not once")
	}
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(filepath.Join(home, "x"), old, old); err != nil {
		t.Fatal(err)
	}
	if !firstToday("x") || firstToday("x") {
		t.Error("not once on the next day")
	}
}
