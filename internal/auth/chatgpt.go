package auth

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

// ChatGPT sign-in, as the Codex CLI performs it. Endpoints, client id and
// scope were measured against auth.openai.com on 2026-12-05/06 (see the
// chatgpt-oauth notes): the device-code paths are the Codex CLI's own, not
// RFC 8628, and only the Codex CLI client id is accepted.
const (
	ChatGPTProvider     = "chatgpt"
	chatgptClientID     = "app_EMoamEEZ73f0CkXaXp7hrann"
	chatgptAuthOrigin   = "https://auth.openai.com"
	chatgptScope        = "openid profile email offline_access"
	chatgptCallbackPort = 1455
	// ChatGPTDeviceVerifyURL is where the user types the device code.
	ChatGPTDeviceVerifyURL = chatgptAuthOrigin + "/codex/device"
	deviceRedirectURI      = chatgptAuthOrigin + "/deviceauth/callback"
)

// endpoints may be redirected in tests.
var chatgptOrigin = chatgptAuthOrigin

var httpClient = &http.Client{Transport: netenv.Default(), Timeout: 30 * time.Second}

// DeviceCode is a pending device-code sign-in.
type DeviceCode struct {
	_         [0]func()
	ID        string
	UserCode  string
	VerifyURL string
	Interval  time.Duration
	ExpiresAt time.Time
}

// StartDeviceLogin asks for a device code. The user opens VerifyURL, signs
// in and types UserCode; PollDeviceLogin then completes the sign-in.
func StartDeviceLogin(ctx context.Context) (*DeviceCode, error) {
	var out struct {
		DeviceAuthID string `json:"device_auth_id"`
		UserCode     string `json:"user_code"`
		Interval     any    `json:"interval"`
		ExpiresAt    string `json:"expires_at"`
	}
	status, err := postJSON(ctx, chatgptOrigin+"/api/accounts/deviceauth/usercode",
		map[string]string{"client_id": chatgptClientID}, &out)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK || out.DeviceAuthID == "" || out.UserCode == "" {
		return nil, errs.Errorf("device code: HTTP %d", status)
	}
	dc := &DeviceCode{ID: out.DeviceAuthID, UserCode: out.UserCode, VerifyURL: ChatGPTDeviceVerifyURL, Interval: 5 * time.Second}
	switch v := out.Interval.(type) {
	case string:
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			dc.Interval = time.Duration(n) * time.Second
		}
	case float64:
		if v > 0 {
			dc.Interval = time.Duration(v) * time.Second
		}
	}
	if t, err := time.Parse(time.RFC3339, out.ExpiresAt); err == nil {
		dc.ExpiresAt = t
	} else {
		dc.ExpiresAt = time.Now().Add(15 * time.Minute)
	}
	return dc, nil
}

// PollDeviceLogin waits for the user to approve dc, then exchanges the
// result for tokens. It returns when approved, expired or ctx ends.
func PollDeviceLogin(ctx context.Context, dc *DeviceCode) (Credential, error) {
	for {
		if time.Now().After(dc.ExpiresAt) {
			return Credential{}, errors.New("the device code expired; run the login again")
		}
		var out struct {
			AuthorizationCode string `json:"authorization_code"`
			CodeVerifier      string `json:"code_verifier"`
			errorCode
		}
		status, err := postJSON(ctx, chatgptOrigin+"/api/accounts/deviceauth/token",
			map[string]string{"device_auth_id": dc.ID, "user_code": dc.UserCode}, &out)
		if err != nil {
			return Credential{}, err
		}
		switch {
		case status == http.StatusOK && out.AuthorizationCode != "":
			return exchangeCode(ctx, out.AuthorizationCode, out.CodeVerifier, deviceRedirectURI)
		case status == http.StatusForbidden || out.code() == "deviceauth_authorization_pending":
			// pending: wait and poll again
		default:
			return Credential{}, errs.Errorf("device login: HTTP %d %s", status, out.code())
		}
		select {
		case <-ctx.Done():
			return Credential{}, ctx.Err()
		case <-time.After(dc.Interval):
		}
	}
}

// BrowserLogin runs the authorization-code + PKCE flow with a callback on
// localhost:1455 (the redirect registered for this client). open is called
// with the URL to visit; it may fail (no browser), and the URL is still
// usable by hand on this machine.
func BrowserLogin(ctx context.Context, open func(string)) (Credential, error) {
	verifier := randomString(64)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	state := randomString(24)
	redirect := fmt.Sprintf("http://localhost:%d/auth/callback", chatgptCallbackPort)

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", chatgptCallbackPort))
	if err != nil {
		return Credential{}, errs.Errorf("callback port %d is busy (%v); use the device-code login instead", chatgptCallbackPort, err)
	}
	type result struct {
		code string
		err  error
	}
	done := make(chan result, 1)
	var once sync.Once
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/callback" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		res := result{code: q.Get("code")}
		switch {
		case q.Get("state") != state:
			res = result{err: errors.New("state mismatch; start the login again")}
		case q.Get("error") != "":
			res = result{err: errs.Errorf("sign-in refused: %s", q.Get("error"))}
		case res.code == "":
			res = result{err: errors.New("callback without a code")}
		}
		if res.err != nil {
			http.Error(w, res.err.Error(), http.StatusBadRequest)
		} else {
			_, _ = io.WriteString(w, "Signed in to OnlyBash. You can close this tab.")
		}
		once.Do(func() { done <- res })
	})}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()

	q := url.Values{
		"response_type":              {"code"},
		"client_id":                  {chatgptClientID},
		"redirect_uri":               {redirect},
		"scope":                      {chatgptScope},
		"code_challenge":             {challenge},
		"code_challenge_method":      {"S256"},
		"state":                      {state},
		"id_token_add_organizations": {"true"},
		"codex_cli_simplified_flow":  {"true"},
	}
	open(chatgptOrigin + "/oauth/authorize?" + q.Encode())

	select {
	case <-ctx.Done():
		return Credential{}, ctx.Err()
	case res := <-done:
		if res.err != nil {
			return Credential{}, res.err
		}
		return exchangeCode(ctx, res.code, verifier, redirect)
	}
}

// tokenResponse is the token endpoint's answer.
type tokenResponse struct {
	_            [0]func()
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	ExpiresIn    int64  `json:"expires_in"`
	errorCode
}

// errorCode is where an answer of auth.openai.com names its error:
// {"error": {"code": …}} (measured 2026-12-25), and three older places.
type errorCode struct {
	Error     json.RawMessage `json:"error"`
	ErrorCode string          `json:"error_code"`
	Code      string          `json:"code"`
}

func (e errorCode) code() string {
	var object struct {
		Code string `json:"code"`
	}
	var text string
	_ = json.Unmarshal(e.Error, &object)
	_ = json.Unmarshal(e.Error, &text)
	return cmp.Or(object.Code, e.ErrorCode, text, e.Code)
}

func exchangeCode(ctx context.Context, code, verifier, redirect string) (Credential, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirect},
		"client_id":     {chatgptClientID},
		"code_verifier": {verifier},
	}
	return tokenRequest(ctx, form, "")
}

// RefreshChatGPT renews an OAuth credential. A dead refresh token returns
// ErrSignInAgain.
func RefreshChatGPT(ctx context.Context, c Credential) (Credential, error) {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {c.RefreshToken},
		"client_id":     {chatgptClientID},
		"scope":         {chatgptScope},
	}
	return tokenRequest(ctx, form, c.RefreshToken)
}

// ErrSignInAgain means the stored ChatGPT session can no longer be renewed.
var ErrSignInAgain = errors.New("the ChatGPT session expired; run `onlybash auth login codex`")

func tokenRequest(ctx context.Context, form url.Values, oldRefresh string) (Credential, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatgptOrigin+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return Credential{}, err
	}
	calls.SetHeader(req.Header, "Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return Credential{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	var tr tokenResponse
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tr)
	if resp.StatusCode != http.StatusOK || tr.AccessToken == "" {
		code := tr.code()
		if oldRefresh != "" && (resp.StatusCode == http.StatusUnauthorized || strings.Contains(code, "refresh_token") || code == "invalid_grant") {
			return Credential{}, ErrSignInAgain
		}
		// Never include the body: it may carry a credential.
		return Credential{}, errs.Errorf("token endpoint: HTTP %d %s", resp.StatusCode, code)
	}
	c := Credential{
		Type:         "oauth",
		AccessToken:  tr.AccessToken,
		RefreshToken: tr.RefreshToken,
		IDToken:      tr.IDToken,
	}
	if c.RefreshToken == "" {
		c.RefreshToken = oldRefresh
	}
	secs := tr.ExpiresIn
	if secs <= 0 {
		secs = 600
	}
	c.ExpiresAt = time.Now().Add(time.Duration(secs) * time.Second).UTC()
	claims := jwtClaims(c.IDToken)
	if a, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
		c.AccountID, _ = a["chatgpt_account_id"].(string)
		c.Plan, _ = a["chatgpt_plan_type"].(string)
	}
	c.Email, _ = claims["email"].(string)
	if c.AccountID == "" {
		return Credential{}, errors.New("the ChatGPT id token carried no chatgpt_account_id; this account may not have ChatGPT access")
	}
	return c, nil
}

// TokenSource returns a fresh ChatGPT access token and account id from the
// store, refreshing (and saving) it when it is about to expire.
func (s *Store) TokenSource() func(ctx context.Context) (string, string, error) {
	var mu sync.Mutex
	return func(ctx context.Context) (string, string, error) {
		mu.Lock()
		defer mu.Unlock()
		c, ok, err := s.Get(ChatGPTProvider)
		if err != nil {
			return "", "", err
		}
		if !ok || c.Type != "oauth" {
			return "", "", errors.New("not signed in to ChatGPT; run `onlybash auth login codex`")
		}
		if time.Until(c.ExpiresAt) < 2*time.Minute {
			fresh, err := RefreshChatGPT(ctx, c)
			if err != nil {
				return "", "", err
			}
			if err := s.Put(ChatGPTProvider, fresh); err != nil {
				return "", "", err
			}
			c = fresh
		}
		return c.AccessToken, c.AccountID, nil
	}
}

// jwtClaims decodes a JWT payload without verifying it; the claims are used
// for the account id and display only.
func jwtClaims(tok string) map[string]any {
	parts := strings.Split(tok, ".")
	if len(parts) < 2 {
		return map[string]any{}
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return map[string]any{}
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return map[string]any{}
	}
	return m
}

func postJSON(ctx context.Context, u string, body any, out any) (int, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	calls.SetHeader(req.Header, "Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
	return resp.StatusCode, nil
}

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)[:n]
}
