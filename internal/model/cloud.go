package model

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/jymchng/onlybash/internal/cloud"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
)

// Cloud hosts a model API at addresses of its own, with credentials of its
// own: Amazon Bedrock. The API's bodies stay the ones of ProviderConfig.Wire.
type Cloud interface {
	// newAttempt starts one request; each has the credentials of its time.
	newAttempt() cloudAttempt
	// list asks the cloud which models there are for this account.
	list(ctx context.Context, cfg ProviderConfig) ([]ModelInfo, error)
	// signIn runs the person's command for signing in again; none is false.
	signIn(ctx context.Context, say func(string)) (ran bool, err error)
}

// cloudAttempt is a request with one set of credentials.
type cloudAttempt interface {
	// messages builds the request for the body of the Messages API.
	messages(ctx context.Context, cfg ProviderConfig, model string, body []byte) (*http.Request, error)
	// stream makes the answer one of server-sent events, or says why not.
	stream(cfg ProviderConfig, resp *http.Response) error
	// refused explains an answer that is not 200. renew: other credentials
	// may do, and the ones used are forgotten.
	refused(cfg ProviderConfig, model string, resp *http.Response, raw []byte) (err error, renew bool)
	// unreachable explains a request that got no answer.
	unreachable(cfg ProviderConfig, err error) error
}

// CloudSwitch reports whether one of Claude Code's switches for the clouds,
// such as USE_BEDROCK, is on: as ONLYBASH_USE_BEDROCK or, as companies set it
// for Claude Code, CLAUDE_CODE_USE_BEDROCK.
func CloudSwitch(name string) bool {
	if envvar.Set("ONLYBASH_" + name) {
		return envvar.Truthy("ONLYBASH_" + name)
	}
	return envvar.Truthy("CLAUDE_CODE_" + name)
}

// sendCloud is send for an API that a cloud hosts. Credentials that the cloud
// no longer takes are looked up again once, and then the person's own command
// signs in again, once.
func (a *Anthropic) sendCloud(ctx context.Context, modelName string, payload []byte, st *streamState) (*Response, error) {
	c := a.cfg.Cloud
	lookedUp, signedIn := false, false
	signIn := func() bool {
		if signedIn {
			return false
		}
		signedIn = true
		ran, err := c.signIn(ctx, signInNotice(ctx))
		return ran && err == nil
	}
	for {
		try := c.newAttempt()
		resp, gaveUp, err := doWithRetry(ctx, staying(streamClientOr(a.cfg.HTTPClient)), func() (*http.Request, error) {
			return try.messages(ctx, a.cfg, modelName, payload)
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			if no := (*cloud.CredentialError)(nil); errors.As(err, &no) {
				if no.SignIn && signIn() {
					continue
				}
				return nil, credentialProblem(a.cfg, no)
			}
			return nil, try.unreachable(a.cfg, err)
		}
		if resp.StatusCode != http.StatusOK {
			raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			if err != nil {
				return nil, errs.Errorf("%s: read response: %w", a.cfg.displayName(), err)
			}
			problem, renew := try.refused(a.cfg, modelName, resp, raw)
			if renew && !lookedUp {
				lookedUp = true
				continue
			}
			if renew && signIn() {
				continue
			}
			return nil, withGaveUp(problem, gaveUp)
		}
		defer resp.Body.Close()
		if err := try.stream(a.cfg, resp); err != nil {
			return nil, err
		}
		out, err := readAnthropicStream(ctx, resp, st)
		if err != nil {
			return nil, err
		}
		return a.response(out, modelName), nil
	}
}

// staying is c without redirects: net/http would take a session's token along
// to another host.
func staying(c *http.Client) *http.Client {
	out := *c
	out.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &out
}

func credentialProblem(cfg ProviderConfig, err *cloud.CredentialError) error {
	return &Problem{who: cfg.displayName(), What: err.What, Do: err.Do, cause: err, kind: ErrInvalidRequest, failure: "authentication_failed"}
}

// signInNotice shows what a sign-in command prints where a person sees that
// a request waits.
func signInNotice(ctx context.Context) func(string) {
	notify := retryNotifier(ctx)
	if notify == nil {
		return nil
	}
	return func(line string) {
		notify(RetryInfo{Attempt: 1, MaxAttempts: 2, Delay: cloud.SignInTimeout, SignIn: truncateForError(line)})
	}
}
