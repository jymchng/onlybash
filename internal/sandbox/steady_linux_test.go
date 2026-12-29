//go:build linux && (amd64 || arm64)

package sandbox

import (
	"context"
	"errors"
	"os"
	"strings"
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

// Only a computer whose system says so has no sandbox, and only as long as
// none has worked. That is known at the first try; another failure is tried
// again, but not for long.
func TestWhenTheSandboxIsMissing(t *testing.T) {
	root := tree(t, "ws/", "home/")
	conf := write(root + "/ws")
	conf.Private = []string{root + "/home"}
	none := missing{errors.New("not allowed")}
	busy := errors.New("the probe did not finish")
	for name, c := range map[string]struct {
		fails   []error // of the tries, the last for all that follow
		missing bool
		tries   int
	}{
		"not allowed":              {[]error{none}, true, 1},
		"busy":                     {[]error{busy}, false, 5},
		"busy once":                {[]error{busy, nil}, false, 2},
		"worked, then not allowed": {[]error{nil, none}, false, 6},
	} {
		tries := 0
		p := NewProber([]string{"/bin/false"})
		p.probe = func(context.Context, []string, *Plan) error {
			tries++
			return c.fails[min(tries, len(c.fails))-1]
		}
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
