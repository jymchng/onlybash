package model

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jymchng/onlybash/internal/cloud"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
)

// Cloud hosts a model API at addresses of its own, with credentials of its
// own: Amazon Bedrock, Google Cloud, Azure. The API's bodies stay the ones of ProviderConfig.Wire.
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
	// messages builds the request for a body of the provider's API.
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

// sendCloud is send for an API that a cloud hosts.
func (a *Anthropic) sendCloud(ctx context.Context, modelName string, payload []byte, st *streamState) (*Response, error) {
	resp, err := cloudAnswer(ctx, a.cfg, streamClientOr(a.cfg.HTTPClient), modelName, payload)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := readAnthropicStream(ctx, resp, st)
	if err != nil {
		return nil, err
	}
	return a.response(out, modelName), nil
}

// cloudAnswer sends payload and returns the answer once there is a good one.
// Credentials that the cloud no longer takes are looked up again once, and
// then the person's own command signs in again, once.
func cloudAnswer(ctx context.Context, cfg ProviderConfig, client *http.Client, modelName string, payload []byte) (*http.Response, error) {
	c := cfg.Cloud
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
		resp, gaveUp, err := doWithRetry(ctx, modelName, staying(client), func() (*http.Request, error) {
			return try.messages(ctx, cfg, modelName, payload)
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			if no := (*cloud.CredentialError)(nil); errors.As(err, &no) {
				if no.SignIn && signIn() {
					continue
				}
				return nil, credentialProblem(cfg, no)
			}
			return nil, try.unreachable(cfg, err)
		}
		if resp.StatusCode != http.StatusOK {
			raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			if err != nil {
				return nil, errs.Errorf("%s: read response: %w", cfg.displayName(), err)
			}
			problem, renew := try.refused(cfg, modelName, resp, raw)
			if renew && !lookedUp {
				lookedUp = true
				continue
			}
			if renew && signIn() {
				continue
			}
			return nil, withGaveUp(problem, gaveUp)
		}
		if err := try.stream(cfg, resp); err != nil {
			_ = resp.Body.Close()
			return nil, err
		}
		return resp, nil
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
	// The packages of the clouds do not know the provider's name.
	do := strings.Replace(err.Do, "onlybash auth login ·", "onlybash auth login "+cfg.Name+" ·", 1)
	return &Problem{who: cfg.displayName(), What: err.What, Do: do, cause: err, kind: ErrInvalidRequest, failure: "authentication_failed"}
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
