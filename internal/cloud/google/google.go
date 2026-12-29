// Package google finds access tokens as Google's own libraries do
// (Application Default Credentials), from the public documentation.
package google

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/cloud"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Token is an access token. Nothing prints its value.
type Token struct {
	Value   string
	Expires time.Time
	// Source is where it came from, in a person's words.
	Source string
	// Quota is the project that pays for requests which name none.
	Quota string
}

// Format, LogValue and MarshalJSON keep the value out of every text.
func (t Token) Format(f fmt.State, _ rune) { _, _ = fmt.Fprint(f, "[Google token of "+t.Source+"]") }

// LogValue is Format for the log.
func (t Token) LogValue() slog.Value { return slog.StringValue(fmt.Sprint(t)) }

// MarshalJSON is Format for JSON.
func (t Token) MarshalJSON() ([]byte, error) { return json.Marshal(fmt.Sprint(t)) }

// Hide takes the value out of text.
func (t Token) Hide(text string) string {
	if t.Value == "" {
		return text
	}
	return strings.ReplaceAll(text, t.Value, "[token]")
}

// Chain finds tokens and keeps each until shortly before it ends.
type Chain struct {
	// Refresh is a command that signs in again (gcpAuthRefresh).
	Refresh cloud.Command

	keep cloud.Keeper[Token]
}

const (
	// before is how long before its end a token is renewed. Google's machines
	// give the same one until four minutes before.
	before  = 4 * time.Minute
	timeout = time.Minute
)

// Token returns a token to send.
func (c *Chain) Token(ctx context.Context) (Token, error) {
	return c.keep.Get(ctx, false, func() (Token, time.Time, error) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		t, err := find(ctx)
		if err != nil && ctx.Err() != nil {
			err = &cloud.CredentialError{What: "Finding Google credentials took longer than " + timeout.String(), Do: "Check the network, then send it again."}
		}
		return t, t.Expires.Add(-before), err
	})
}

// Forget drops used after Google refused it.
func (c *Chain) Forget(used Token) { c.keep.Forget(used) }

// SignInAgain is what to do about a sign-in that is over.
const SignInAgain = `Sign in again: gcloud auth application-default login · or have it done for you: onlybash config set gcpAuthRefresh "gcloud auth application-default login"`

func expired(what, do string) error {
	return &cloud.CredentialError{What: what, Do: do, SignIn: true}
}

// file is the credentials file that is used, and what a person calls it.
func file() (path, source string) {
	if p := envvar.Get("GOOGLE_APPLICATION_CREDENTIALS"); p != "" {
		return p, "the file in GOOGLE_APPLICATION_CREDENTIALS"
	}
	const name = "application_default_credentials.json"
	source = "gcloud's application-default login"
	if dir := envvar.Get("CLOUDSDK_CONFIG"); dir != "" {
		return filepath.Join(dir, name), source
	}
	if dir := os.Getenv("APPDATA"); runtime.GOOS == "windows" && dir != "" {
		return filepath.Join(dir, "gcloud", name), source
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", source
	}
	return filepath.Join(home, ".config", "gcloud", name), source
}

// Found reports whether there is a credentials file. No service is asked.
func Found() bool {
	path, _ := file()
	_, err := os.Stat(path)
	return err == nil
}

var projectID = lazyregexp.New(`^([a-z0-9.-]{1,60}:)?[a-z0-9][a-z0-9-]{1,61}$`)

// Project is the project that requests are addressed to, and what names it.
func Project() (id, source string) {
	for _, name := range []string{"ANTHROPIC_VERTEX_PROJECT_ID", "GOOGLE_CLOUD_PROJECT", "GCLOUD_PROJECT"} {
		if v := envvar.Get(name); projectID.MatchString(v) {
			return v, name
		}
	}
	path, from := file()
	if k, err := read(path); err == nil {
		for _, v := range []string{k.ProjectID, k.Quota} {
			if projectID.MatchString(v) {
				return v, from
			}
		}
	}
	return "", ""
}

var location = lazyregexp.New(`^[a-z]{2,20}(-[a-z]{2,20}[0-9]{1,2})?$`)

// ValidLocation reports whether s is shaped like a location: "global", "eu",
// "us-east5". It becomes part of a host's name.
func ValidLocation(s string) bool { return location.MatchString(s) }

func find(ctx context.Context) (Token, error) {
	path, source := file()
	k, err := read(path)
	switch {
	case err == nil:
		return k.token(ctx, source, 0)
	case !errors.Is(err, os.ErrNotExist):
		return Token{}, &cloud.CredentialError{What: "Google's credentials file cannot be read (" + path + ")", Do: "Check that it is the JSON that Google's tools write. " + SignInAgain}
	case envvar.Get("GOOGLE_APPLICATION_CREDENTIALS") != "":
		return Token{}, &cloud.CredentialError{What: "GOOGLE_APPLICATION_CREDENTIALS names a file that is not there (" + path + ")", Do: "Correct the variable, then run: onlybash restart"}
	}
	if t, err := machine(ctx); err == nil {
		return t, nil
	}
	return Token{}, expired("There are no Google credentials", "Sign in: gcloud auth application-default login · or set GOOGLE_APPLICATION_CREDENTIALS to a credentials file, then run: onlybash restart")
}
