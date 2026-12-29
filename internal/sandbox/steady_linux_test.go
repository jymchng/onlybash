//go:build linux && (amd64 || arm64)

package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// OnlyBash replaces its own files while a sandbox starts: the daemon notes
// itself, an answer is saved. The probe must not take that for a way out, and
// a command that starts then is confined as any other.
func TestConfinedWhileFilesAreReplaced(t *testing.T) {
	for name, home := range map[string]string{"home in a writable folder": "tmp/home", "home elsewhere": "home"} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t, 0, func(r string, c *Confinement) {
				c.Private = []string{r + "/" + home}
				if err := os.MkdirAll(c.Private[0], 0o755); err != nil {
					t.Fatal(err)
				}
				c.Secrets, c.Shown = []string{c.Private[0] + "/key"}, []string{"daemon.lock", "settings.json"}
				for _, f := range []string{"key", "daemon.lock", "settings.json"} {
					if err := os.WriteFile(c.Private[0]+"/"+f, []byte("secret"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			})
			dir := b.root + "/" + home
			stop, done := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(done)
				for n := 0; ; n++ {
					select {
					case <-stop:
						return
					default:
					}
					f := dir + "/" + []string{"daemon.lock", "settings.json", "key"}[n%3]
					_ = os.WriteFile(f+".new", []byte("secret"), 0o600)
					_ = os.Rename(f+".new", f)
					time.Sleep(200 * time.Microsecond)
				}
			}()
			defer func() { close(stop); <-done }()
			bad := map[string]int{}
			for range 60 {
				if _, err := NewConfined(context.Background(), Policy{Workspace: b.ws}, b.Confinement(), NewProber(HelperCommand())); err != nil {
					text, _, _ := strings.Cut(strings.ReplaceAll(err.Error(), b.root, ""), "Choices")
					bad[text]++
				}
				res, err := b.Exec(context.Background(), ExecRequest{Command: "cat " + dir + "/key; echo open > " + dir + "/daemon.lock; echo open > " + dir + "/settings.json; echo open > " + b.other + "/file"})
				if err != nil {
					text, _, _ := strings.Cut(strings.ReplaceAll(err.Error(), b.root, ""), "Choices")
					bad["command: "+text]++
				} else if strings.Contains(res.Stdout, "secret") {
					bad["the key was read"]++
				}
				for _, f := range []string{"daemon.lock", "settings.json"} {
					if data, _ := os.ReadFile(dir + "/" + f); strings.Contains(string(data), "open") {
						bad[f+" was written"]++
					}
				}
			}
			b.unchanged()
			for what, n := range bad {
				t.Errorf("%d of 60: %s", n, what)
			}
		})
	}
}

// Only a computer whose system lets not even the smallest sandbox start has
// none, and only as long as none has worked. That is known at the first try; another failure is tried
// again, but not for long.
func TestWhenTheSandboxIsMissing(t *testing.T) {
	root := tree(t, "ws/", "home/")
	conf := write(root + "/ws")
	conf.Private = []string{root + "/home"}
	none := missing{errors.New("not allowed")}
	busy := errors.New("the probe did not finish")
	for name, c := range map[string]struct {
		fails   []error // of the tries, the last for all that follow
		least   error   // of the smallest sandbox
		missing bool
		tries   int
	}{
		"not allowed":              {[]error{none}, none, true, 1},
		"busy":                     {[]error{busy}, nil, false, 5},
		"busy once":                {[]error{busy, nil}, nil, false, 2},
		"busy for the smallest":    {[]error{none}, busy, false, 5},
		"denied by a path of it":   {[]error{none}, nil, false, 5},
		"worked, then not allowed": {[]error{nil, none}, none, false, 6},
	} {
		tries := 0
		p := NewProber([]string{"/bin/false"})
		p.probe = func(context.Context, []string, *Plan) error {
			tries++
			return c.fails[min(tries, len(c.fails))-1]
		}
		p.least = func(context.Context, []string, *Plan) error { return c.least }
		start := time.Now()
		_, err := NewConfined(context.Background(), Policy{Workspace: root + "/ws"}, conf, p)
		if name == "worked, then not allowed" {
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(root+"/ws/.git/hooks", 0o755); err != nil { // another plan
				t.Fatal(err)
			}
			_, err = NewConfined(context.Background(), Policy{Workspace: root + "/ws"}, conf, p)
		}
		fails := c.fails[len(c.fails)-1] != nil
		if (err != nil) != fails || fails && !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrMissing) != c.missing || tries != c.tries || time.Since(start) > 10*time.Second {
			t.Errorf("%s: %v after %d tries in %s", name, err, tries, time.Since(start))
		}
	}
}

// Which failures of the start may say that the system has no sandbox.
func TestStartFailures(t *testing.T) {
	for err, gone := range map[error]bool{
		syscall.EPERM: true, syscall.EACCES: true, syscall.EINVAL: true, syscall.ENOSPC: noNamespaces(),
		syscall.EAGAIN: false, syscall.ENOMEM: false, syscall.EMFILE: false, os.ErrNotExist: false,
	} {
		got := (&guard{plan: &Plan{}, helper: "/bin/sh"}).startFailed(&os.PathError{Op: "fork/exec", Path: "helper", Err: err})
		if errors.Is(got, ErrMissing) != gone || !errors.Is(got, ErrUnavailable) || !errors.Is(got, err) {
			t.Errorf("%v: %v", err, got)
		}
	}
	if got := (&guard{plan: &Plan{}, helper: "/etc/passwd"}).startFailed(syscall.EACCES); errors.Is(got, ErrMissing) {
		t.Error(got) // the program lost its x
	}
	for f, gone := range map[failure]bool{
		{Stage: stageMounts, Errno: int(syscall.EPERM)}: true, {Stage: stageMounts, Errno: int(syscall.ENOSYS)}: true, {Stage: "landlock", Errno: int(syscall.EOPNOTSUPP)}: true,
		{Stage: stageMounts, Errno: int(syscall.ENOENT)}: false, {Stage: stageMounts, Errno: int(syscall.ENOMEM)}: false, {Stage: "landlock", Errno: int(syscall.ENOENT)}: false,
		{Stage: "landlock", Errno: int(syscall.EMFILE)}: false, {Stage: "proxy", Errno: int(syscall.ENFILE)}: false, {Stage: "landlock"}: false,
	} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(f)
		_ = w.Close()
		if got := (&guard{plan: &Plan{}, status: r}).started(); errors.Is(got, ErrMissing) != gone || !errors.Is(got, ErrUnavailable) {
			t.Errorf("%+v: %v", f, got)
		}
		_ = r.Close()
	}
}

// The smallest one that started once is proof enough: later denials are not
// asked of it again. That of another kind is.
func TestLeastIsProof(t *testing.T) {
	asked := 0
	p := NewProber([]string{"/bin/false"})
	p.probe = func(context.Context, []string, *Plan) error { return missing{errors.New("not allowed")} }
	p.least = func(context.Context, []string, *Plan) error {
		if asked++; asked == 1 {
			return nil
		}
		return missing{errors.New("not allowed")}
	}
	for i, c := range []struct{ network, missing bool }{{false, false}, {false, false}, {true, true}} {
		if err := p.Check(context.Background(), &Plan{Network: c.network}); err == nil || errors.Is(err, ErrMissing) != c.missing {
			t.Errorf("%d: %v", i, err)
		}
	}
	if asked != 2 {
		t.Errorf("asked %d times", asked)
	}
}

// The smallest sandbox starts here, with each kind of network.
func TestTryLeast(t *testing.T) {
	for _, p := range []*Plan{{}, {Proxy: true}, {Network: true}, {Backend: BackendLandlock}} {
		err := tryLeast(context.Background(), HelperCommand(), p)
		if err == nil {
			continue
		}
		if m := (missing{}); !errors.As(err, &m) || os.Getenv("ONLYBASH_TEST_REQUIRE_SANDBOX") == "1" && !p.Network && p.Backend == "" {
			t.Errorf("%+v: %v", p, err)
		}
	}
}

// A file that is replaced between its mount and the next step takes the mount
// along: the rule is applied again, but not for ever.
func TestWhileReplaced(t *testing.T) {
	for name, c := range map[string]struct {
		fails, tries int
		with         error
		ok           bool
	}{
		"replaced twice": {2, 3, syscall.EINVAL, true},
		"always":         {1000, 21, syscall.EINVAL, false},
		"another reason": {1000, 1, syscall.EPERM, false},
	} {
		tries := 0
		err := whileReplaced(func() error {
			if tries++; tries <= c.fails {
				return c.with
			}
			return nil
		})
		if (err == nil) != c.ok || tries != c.tries {
			t.Errorf("%s: %v after %d", name, err, tries)
		}
	}
}

// What a command meets after its plan was tried is no missing sandbox.
func TestForNow(t *testing.T) {
	err := forNow(&Plan{}, unavailable(&Plan{}, missing{errors.New("mounts: invalid argument")}))
	if errors.Is(err, ErrMissing) || !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "Try again") || !strings.Contains(err.Error(), "invalid argument") {
		t.Error(err)
	}
	if other := errors.New("x"); forNow(&Plan{}, other) != other || forNow(&Plan{}, nil) != nil {
		t.Error("another error is changed")
	}
}
