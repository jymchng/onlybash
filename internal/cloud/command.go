// Package cloud has what the providers in the clouds share: the commands a
// person configures to sign in, and the errors that say what to do.
package cloud

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/shell"
)

// CredentialError is why there are no credentials, for a person.
type CredentialError struct {
	What, Do string
	// SignIn: signing in again may help, so the command for it is worth
	// running.
	SignIn bool
}

func (e *CredentialError) Error() string { return e.What + ". " + e.Do }

// Command is a line for the shell from the person's own settings.
type Command string

func (c Command) cmd(ctx context.Context) *exec.Cmd {
	cmd := shell.Native(ctx, string(c))
	// Not the project's folder: a program there could take another's name.
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	cmd.WaitDelay = time.Second
	return cmd
}

const maxOutput = 1 << 20

// Output is what the command prints. Its error never has the output in it:
// that may be a secret.
func (c Command) Output(ctx context.Context) ([]byte, error) {
	cmd := c.cmd(ctx)
	var out limited
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, plainExit(ctx, err)
	}
	return out.b, nil
}

type limited struct{ b []byte }

func (l *limited) Write(p []byte) (int, error) {
	if len(l.b)+len(p) > maxOutput {
		return 0, errors.New("it prints too much")
	}
	l.b = append(l.b, p...)
	return len(p), nil
}

func plainExit(ctx context.Context, err error) error {
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return errors.New("it took too long")
	case errors.As(err, &exit):
		return errors.New(exit.ProcessState.String())
	}
	return err
}

// SignInTimeout is how long a person has to sign in, as in Claude Code.
const SignInTimeout = 3 * time.Minute

var (
	signIns = map[Command]*signIn{}
	signMu  sync.Mutex
)

// signIn is one run of a sign-in command; whoever needs it meanwhile, or
// right after it, has the same result.
type signIn struct {
	done chan struct{}
	at   time.Time // of the end
	err  error
	mu   sync.Mutex
	said []string
	say  []func(string)
}

// signInAgainAfter keeps a sign-in that does not help from opening a window
// of the browser for each request.
var signInAgainAfter = 30 * time.Second

// SignIn runs the command. What it prints, such as an address and a code to
// type there, goes to say line by line; lines that hold a secret do not.
func (c Command) SignIn(ctx context.Context, say func(line string)) error {
	signMu.Lock()
	s := signIns[c]
	if s != nil {
		select {
		case <-s.done:
			if time.Since(s.at) >= signInAgainAfter {
				s = nil
			}
		default:
		}
	}
	if s == nil {
		s = &signIn{done: make(chan struct{})}
		signIns[c] = s
		go s.run(c)
	}
	signMu.Unlock()
	if say != nil {
		s.mu.Lock()
		for _, line := range s.said {
			say(line)
		}
		s.say = append(s.say, say)
		s.mu.Unlock()
	}
	select {
	case <-s.done:
		return s.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *signIn) run(c Command) {
	ctx, cancel := context.WithTimeout(context.Background(), SignInTimeout)
	defer cancel()
	cmd := c.cmd(ctx)
	r, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	read := make(chan struct{})
	go func() {
		defer close(read)
		sc := bufio.NewScanner(r)
		sc.Buffer(nil, maxOutput)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || HoldsSecret(line) {
				continue
			}
			s.mu.Lock()
			if s.said = append(s.said, line); len(s.said) > 20 {
				s.said = s.said[1:]
			}
			for _, say := range s.say {
				say(line)
			}
			s.mu.Unlock()
		}
		_, _ = io.Copy(io.Discard, r)
	}()
	err := cmd.Run()
	_ = w.Close()
	<-read
	signMu.Lock()
	defer signMu.Unlock()
	if err != nil {
		s.err = plainExit(ctx, err)
	}
	s.at = time.Now()
	s.mu.Lock()
	s.say = nil
	s.mu.Unlock()
	close(s.done)
}

var secretLine = lazyregexp.New(`(?i)(secret|token|password|passwd|private.?key|access.?key(.?id)?|api.?key|credential)\w*["']?\s*[:=]|\b(AKIA|ASIA)[0-9A-Z]{16}\b|eyJ[\w-]+\.eyJ|\bya29\.|-----BEGIN|(^|[\s"'])[A-Za-z0-9+/_=-]{40,}($|[\s"'])`)

// HoldsSecret reports whether a line that a command prints looks as if it had
// a secret in it.
func HoldsSecret(line string) bool { return secretLine.MatchString(line) }
