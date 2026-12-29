package cloud

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestSignIn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the commands are for sh")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	c := Command(`echo x >> runs; echo "Open https://device.example/start?code=ABCD-EFGH"; echo; echo "aws_secret_access_key = abc"; echo ABCD-EFGH >&2; sleep 0.3`)
	var mu sync.Mutex
	var said []string
	var wg sync.WaitGroup
	for range 5 { // five turns at once open one browser
		wg.Go(func() {
			if err := c.SignIn(context.Background(), func(l string) { mu.Lock(); said = append(said, l); mu.Unlock() }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if b, _ := os.ReadFile(home + "/runs"); string(b) != "x\n" {
		t.Errorf("ran %q", b)
	}
	all := strings.Join(said, "\n")
	if strings.Count(all, "https://device.example/start?code=ABCD-EFGH") != 5 || strings.Count(all, "\nABCD-EFGH") != 5 || strings.Contains(all, "secret") {
		t.Error(all)
	}
	bad := Command("echo no; exit 4")
	for range 3 {
		if err := bad.SignIn(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "exit status 4") {
			t.Error(err)
		}
	}
}

func TestHoldsSecret(t *testing.T) {
	for line, want := range map[string]bool{
		"Attempting to automatically open the SSO authorization page in your default browser.": false,
		"https://oidc.us-east-1.amazonaws.com/authorize?response_type=code&client_id=x":        false,
		"Then enter the code: ABCD-EFGH":                                   false,
		"export AWS_SECRET_ACCESS_KEY=abc":                                 true,
		`"SessionToken": "abc"`:                                            true,
		"AKIAIOSFODNN7EXAMPLE":                                             true,
		"FwoGZXIvYXdzEBYaDHhBTEVYQU1QTEUaDHhBTEVYQU1QTEUaDHhBTEVYQU1QTEU=": true,
		"token ya29.a0AfH6SMBx":                                            true,
	} {
		if HoldsSecret(line) != want {
			t.Errorf("%q: %t", line, !want)
		}
	}
}
