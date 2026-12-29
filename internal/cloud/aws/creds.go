package aws

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/cloud"
	"github.com/jymchng/onlybash/internal/envvar"
)

// Chain finds credentials as AWS's own tools do and keeps them until shortly
// before they expire. It may be used by many turns at once.
type Chain struct {
	// Export is a command that prints credentials (awsCredentialExport). It
	// goes before everything else.
	Export string
	// Refresh is a command that signs in again (awsAuthRefresh).
	Refresh cloud.Command

	keep cloud.Keeper[Credentials]
}

const (
	// before is how long before their end credentials are renewed, and
	// keepFor how long those without an end are kept; both as Claude Code.
	before  = 5 * time.Minute
	keepFor = time.Hour
)

// ResolveTimeout is how long finding credentials may take.
func ResolveTimeout() time.Duration {
	if d, ok := envvar.Millis("ONLYBASH_AWS_CHAIN_RESOLVE_TIMEOUT_MS"); ok && d > 0 {
		return d
	}
	return time.Minute
}

// Credentials returns credentials to sign with.
func (c *Chain) Credentials(ctx context.Context) (Credentials, error) {
	return c.keep.Get(ctx, envvar.Truthy("ONLYBASH_SKIP_AWS_CRED_CACHE"), c.search)
}

func (c *Chain) search() (got Credentials, until time.Time, err error) {
	limit := ResolveTimeout()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	got, err = c.resolve(ctx)
	if err != nil && ctx.Err() != nil {
		err = &cloud.CredentialError{What: "Finding AWS credentials took longer than " + limit.String(),
			Do: "A command in ~/.aws/config may wait for an answer that it cannot get here: run it in a terminal first. To wait longer, set ONLYBASH_AWS_CHAIN_RESOLVE_TIMEOUT_MS."}
	}
	if got.Expires.IsZero() {
		return got, time.Now().Add(keepFor), err
	}
	return got, got.Expires.Add(-before), err
}

// Forget drops used after AWS refused them.
func (c *Chain) Forget(used Credentials) { c.keep.Forget(used) }

var errNone = errors.New("no credentials here")

func expired(what, do string) error {
	return &cloud.CredentialError{What: what, Do: do, SignIn: true}
}

func (c *Chain) resolve(ctx context.Context) (Credentials, error) {
	if c.Export != "" {
		return fromCommand(ctx, c.Export, "awsCredentialExport")
	}
	r := resolver{files: readShared()}
	for _, from := range []func(context.Context) (Credentials, error){r.environment, r.webIdentity, r.profileInUse, r.container, r.machine} {
		got, err := from(ctx)
		if err == nil && !got.Expires.IsZero() && time.Until(got.Expires) <= 0 {
			err = expired("The AWS credentials of "+got.Source+" expired at "+got.Expires.Local().Format("15:04 on 2 January"), SignInAgain(""))
		}
		if !errors.Is(err, errNone) {
			return got, err
		}
	}
	return Credentials{}, expired("There are no AWS credentials",
		"Sign in with AWS's own tool, for example: aws configure sso · or aws configure · or set AWS_BEARER_TOKEN_BEDROCK to a Bedrock API key. If a variable holds them, run from that shell: onlybash restart")
}

// SignInAgain is what to do about a session that is over.
func SignInAgain(profile string) string {
	cmd := "aws sso login"
	if profile != "" && profile != "default" {
		cmd += " --profile " + shellWord(profile)
	}
	return "Sign in again: " + cmd + " · or have it done for you: onlybash config set awsAuthRefresh \"" + cmd + "\""
}

// shellWord is s when it can stand in a command as it is.
func shellWord(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-+@") == "" {
		return s
	}
	return "PROFILE"
}

func (r resolver) environment(context.Context) (Credentials, error) {
	id, secret := envvar.Get("AWS_ACCESS_KEY_ID"), envvar.Get("AWS_SECRET_ACCESS_KEY")
	switch {
	case id == "" && secret == "":
		return Credentials{}, errNone
	case id == "" || secret == "":
		return Credentials{}, &cloud.CredentialError{What: "Only one of AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY is set", Do: "Set both, then run: onlybash restart"}
	}
	c := Credentials{AccessKeyID: id, SecretAccessKey: secret, SessionToken: envvar.Get("AWS_SESSION_TOKEN"), Source: "the environment"}
	c.Expires, _ = time.Parse(time.RFC3339, envvar.Get("AWS_CREDENTIAL_EXPIRATION"))
	return c, nil
}

// printed is what a credential command prints: AWS's credential_process
// format, or the same inside "Credentials" as sts prints it.
type printed struct {
	Version                                    int
	AccessKeyId, SecretAccessKey, SessionToken string
	Expiration                                 string
	Credentials                                *printed
}

func fromCommand(ctx context.Context, line, source string) (Credentials, error) {
	out, err := cloud.Command(line).Output(ctx)
	if err != nil {
		return Credentials{}, expired("The command of "+source+" failed ("+err.Error()+")", "Run it in a terminal to see why. If it needs you to sign in, do that first.")
	}
	var p printed
	err = json.Unmarshal(out, &p)
	if p.Credentials != nil {
		p = *p.Credentials
	}
	if err != nil || p.AccessKeyId == "" || p.SecretAccessKey == "" {
		return Credentials{}, &cloud.CredentialError{What: "The command of " + source + " prints no AWS credentials",
			Do: `It must print JSON with "AccessKeyId", "SecretAccessKey" and, for a session, "SessionToken" and "Expiration", as aws configure export-credentials --format process does.`}
	}
	c := Credentials{AccessKeyID: p.AccessKeyId, SecretAccessKey: p.SecretAccessKey, SessionToken: p.SessionToken, Source: source}
	c.Expires, _ = time.Parse(time.RFC3339, p.Expiration)
	return c, nil
}
