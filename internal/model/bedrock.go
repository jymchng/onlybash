package model

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/cloud"
	"github.com/jymchng/onlybash/internal/cloud/aws"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
)

// Bedrock is Amazon Bedrock for Anthropic's models: the InvokeModel API,
// whose bodies are the Messages API's. It is comparable by pointer:
// NewBedrock gives the same one for the same options.
type Bedrock struct {
	BedrockOptions
	creds *aws.Chain
}

// BedrockOptions is what a person can choose about it.
type BedrockOptions struct {
	Region string
	// BaseURL replaces Bedrock's own address, for a gateway or a private
	// endpoint.
	BaseURL string
	// Export and Refresh are awsCredentialExport and awsAuthRefresh.
	Export, Refresh string
	// NoAuth sends requests unsigned, to a gateway that signs them.
	NoAuth bool
	// Tier is the service tier, Prefix the first word of the inference
	// profiles that go before others in the list ("eu").
	Tier, Prefix string
	// who the credentials are of: another profile is another Bedrock.
	Profile string
}

var (
	bedrocksMu sync.Mutex
	bedrocks   = map[BedrockOptions]*Bedrock{}
)

// NewBedrock returns the Bedrock for o, which keeps its credentials.
func NewBedrock(o BedrockOptions) *Bedrock {
	bedrocksMu.Lock()
	defer bedrocksMu.Unlock()
	b := bedrocks[o]
	if b == nil {
		b = &Bedrock{BedrockOptions: o, creds: &aws.Chain{Export: o.Export, Refresh: cloud.Command(o.Refresh)}}
		bedrocks[o] = b
	}
	return b
}

func (b *Bedrock) signIn(ctx context.Context, say func(string)) (bool, error) {
	if b.Refresh == "" {
		return false, nil
	}
	return true, b.creds.Refresh.SignIn(ctx, say)
}

// runtimeURL and controlURL are where models answer and where they are listed.
func (b *Bedrock) runtimeURL() string {
	if b.BaseURL != "" {
		return strings.TrimRight(b.BaseURL, "/")
	}
	return aws.Endpoint("BEDROCK_RUNTIME", "https://bedrock-runtime."+b.Region+"."+aws.Domain(b.Region))
}

func (b *Bedrock) controlURL() string {
	if b.BaseURL != "" {
		// bedrock-runtime.… and vpce-….bedrock-runtime.… have a neighbour; a
		// gateway answers for both.
		u, err := url.Parse(strings.TrimRight(b.BaseURL, "/"))
		if err == nil && strings.HasSuffix(u.Hostname(), "."+aws.Domain(b.Region)) {
			u.Host = strings.Replace(u.Host, "bedrock-runtime", "bedrock", 1)
			return u.String()
		}
		return strings.TrimRight(b.BaseURL, "/")
	}
	return aws.Endpoint("BEDROCK", "https://bedrock."+b.Region+"."+aws.Domain(b.Region))
}

// authorize signs r, or gives it the Bedrock API key.
func (b *Bedrock) authorize(ctx context.Context, cfg ProviderConfig, r *http.Request, body []byte) (aws.Credentials, error) {
	switch {
	case b.NoAuth:
		return aws.Credentials{}, nil
	case cfg.APIKey != "":
		calls.SetHeader(r.Header, "Authorization", "Bearer "+cfg.APIKey)
		return aws.Credentials{}, nil
	}
	c, err := b.creds.Credentials(ctx)
	if err == nil {
		aws.Sign(r, body, c, b.Region, "bedrock", time.Now())
	}
	return c, err
}

func (b *Bedrock) newAttempt() cloudAttempt { return &bedrockAttempt{b: b} }

type bedrockAttempt struct {
	b    *Bedrock
	used aws.Credentials
	at   time.Time
	body []byte // for Bedrock, made once
}

const bedrockVersion = "bedrock-2023-05-31"

func (t *bedrockAttempt) messages(ctx context.Context, cfg ProviderConfig, model string, body []byte) (*http.Request, error) {
	if t.body == nil {
		betas := cfg.Headers["anthropic-beta"]
		if more, _ := ctx.Value(betasKey{}).(string); more != "" {
			betas += "," + more
		}
		var err error
		if t.body, err = hostedBody(body, bedrockVersion, betas); err != nil {
			return nil, err
		}
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, t.b.runtimeURL()+"/model/"+aws.Escape(model)+"/invoke-with-response-stream", bytes.NewReader(t.body))
	if err != nil {
		return nil, errs.Errorf("bedrock: build request: %w", err)
	}
	calls.SetHeader(r.Header, "Content-Type", "application/json")
	calls.SetHeader(r.Header, "Accept", aws.StreamType)
	if t.b.Tier != "" {
		calls.SetHeader(r.Header, "X-Amzn-Bedrock-Service-Tier", t.b.Tier)
	}
	for k, v := range cfg.Headers {
		if !strings.EqualFold(k, "anthropic-beta") {
			calls.SetHeader(r.Header, k, v)
		}
	}
	t.used, err = t.b.authorize(ctx, cfg, r, t.body)
	t.at = time.Now()
	return r, err
}

// hostedBody is a body of the Messages API as the clouds want it: the model
// is in the address, and the version and the betas are fields.
func hostedBody(body []byte, version, betas string) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, errs.Errorf("encode request: %w", err)
	}
	delete(m, "model")
	if version == bedrockVersion {
		delete(m, "stream") // the address says it
	}
	if m["anthropic_version"] == nil {
		m["anthropic_version"], _ = json.Marshal(version)
	}
	var list []string
	_ = json.Unmarshal(m["anthropic_beta"], &list)
	for _, beta := range strings.Split(betas, ",") {
		if beta = strings.TrimSpace(beta); beta != "" && !slices.Contains(list, beta) {
			list = append(list, beta)
		}
	}
	if len(list) > 0 {
		m["anthropic_beta"], _ = json.Marshal(list)
	}
	return json.Marshal(m)
}

func (t *bedrockAttempt) stream(cfg ProviderConfig, resp *http.Response) error {
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if kind != "" && kind != aws.StreamType {
		return &Problem{who: cfg.displayName(), What: "The answer has the content type " + strconv.Quote(kind) + " instead of Bedrock's " + aws.StreamType,
			Do: "A gateway or a proxy on the way changes it. Let it pass the body and its Content-Type through as they are. A gateway that speaks Anthropic's own API is a provider with \"api\": \"anthropic\"."}
	}
	resp.Body = &bedrockStream{events: aws.NewEventStream(resp.Body), Closer: resp.Body}
	return nil
}

// bedrockStream reads Bedrock's binary event stream as the server-sent events
// of the Messages API.
type bedrockStream struct {
	events *aws.EventStream
	io.Closer
	left []byte
	err  error
}

func (s *bedrockStream) Read(p []byte) (int, error) {
	for len(s.left) == 0 {
		if s.err != nil {
			return 0, s.err
		}
		var ev aws.Event
		if ev, s.err = s.events.Next(); s.err == nil {
			s.left, s.err = sseOf(ev)
		}
	}
	n := copy(p, s.left)
	s.left = s.left[n:]
	return n, nil
}

func sseOf(ev aws.Event) ([]byte, error) {
	if ev.Headers[":message-type"] == "event" || ev.Headers[":message-type"] == "" {
		if ev.Headers[":event-type"] != "chunk" {
			return []byte(":\n"), nil // a kind of a later version
		}
		var chunk struct {
			Bytes []byte `json:"bytes"` // base64
		}
		if err := json.Unmarshal(ev.Payload, &chunk); err != nil {
			var bad base64.CorruptInputError
			if errors.As(err, &bad) {
				return nil, errs.Errorf("bedrock: a part of the answer is damaged: %w", err)
			}
			return nil, errs.Errorf("bedrock: a part of the answer cannot be read: %w", err)
		}
		// One line: JSON has a line break only between its words.
		chunk.Bytes = bytes.ReplaceAll(bytes.ReplaceAll(chunk.Bytes, []byte("\r"), nil), []byte("\n"), nil)
		return append(append([]byte("data: "), chunk.Bytes...), '\n'), nil
	}
	code := firstNonEmpty(ev.Headers[":exception-type"], ev.Headers[":error-code"], "error")
	var e struct{ Message string }
	_ = json.Unmarshal(ev.Payload, &e)
	kind := "api_error"
	switch strings.ToLower(code) {
	case "throttlingexception":
		kind = "rate_limit_error"
	case "validationexception":
		kind = "invalid_request_error"
	}
	out, err := json.Marshal(map[string]any{"type": "error", "error": map[string]string{"type": kind, "message": firstNonEmpty(e.Message, ev.Headers[":error-message"], code)}})
	return append(append([]byte("data: "), out...), '\n'), err
}

// awsRefusal is AWS's error code and message.
func awsRefusal(h http.Header, raw []byte) (code, msg string) {
	var e struct {
		Type    string `json:"__type"`
		Message string // also "message"
		Code    string
	}
	if json.Unmarshal(raw, &e) != nil {
		_, e.Message = refusal(0, raw)
	}
	code = firstNonEmpty(h.Get("X-Amzn-Errortype"), e.Type, e.Code)
	code, _, _ = strings.Cut(code, ":")
	return code[strings.LastIndex(code, "#")+1:], e.Message
}

const toRegion = "Choose the region with AWS_REGION, in the shell or in the settings (\"env\": {\"AWS_REGION\": \"…\"}), then run: onlybash restart"

func (t *bedrockAttempt) refused(cfg ProviderConfig, model string, resp *http.Response, raw []byte) (error, bool) { //nolint:revive // the error is the result, renew is about it
	status := resp.StatusCode
	code, msg := awsRefusal(resp.Header, raw)
	msg = t.used.Hide(msg)
	if cfg.APIKey != "" {
		msg = strings.ReplaceAll(msg, cfg.APIKey, "[API key]")
	}
	// The general words first: limits, sizes and servers' problems are the
	// same everywhere.
	err := statusProblem(cfg, model, resp.Request.URL.String(), status, plainError(msg))
	p, ok := err.(*Problem) //nolint:errorlint // statusProblem's own
	if !ok || errors.Is(p.kind, ErrContextOverflow) {
		return err, false
	}
	lower := strings.ToLower(msg)
	h := fmt.Sprintf(" (HTTP %d%s)", status, strings.TrimSuffix(" "+code, " "))
	where := "in the region " + t.b.Region
	auth := func(what, do string) {
		p.What, p.Do, p.failure, p.noAPI, p.down = what, do, "authentication_failed", false, false
	}
	switch {
	case aws.Clock(code), strings.Contains(lower, "signature expired"), strings.Contains(lower, "not yet current"):
		auth(clockProblem(resp.Header.Get("Date"), t.at)+h, "Set this computer's clock to the right time, then send it again.")
		p.Says = ""
	case cfg.APIKey != "" && (status == http.StatusUnauthorized || strings.Contains(lower, "api key") || strings.Contains(lower, "bearer token")):
		what, do := keyRefused(cfg, cfg.displayName(), h)
		auth(what, do+" A short-term Bedrock API key ends after 12 hours at most: make a new one in the Bedrock console.")
	case aws.Expired(code):
		auth("AWS no longer takes the credentials of "+firstNonEmpty(t.used.Source, "this request")+h, signInDo(t.used.Source))
		t.b.creds.Forget(t.used)
		return p, true
	case code == "InvalidSignatureException", code == "SignatureDoesNotMatch", code == "IncompleteSignature":
		// AWS's message has the text to sign in it, with the session's token.
		p.Says = ""
		auth("The secret key and the access key of "+firstNonEmpty(t.used.Source, "this request")+" do not belong together"+h,
			"Give both again, for example with: aws configure · A gateway that changes the request on its way breaks the signature too.")
		t.b.creds.Forget(t.used)
	case strings.Contains(lower, "use case details"):
		p.down = true
		p.What, p.Do = "Anthropic's form about your use case has not been sent for this AWS account"+h,
			"Open the Bedrock console, choose an Anthropic model in the model catalog and fill the form in. It is asked for once per account."
	case code == "AccessDeniedException", status == http.StatusForbidden:
		if strings.Contains(lower, "not authorized to perform") {
			auth("Your AWS identity may not use "+orModels(model)+" "+where+h,
				"Ask whoever runs the account to allow bedrock:InvokeModelWithResponseStream, bedrock:ListInferenceProfiles and bedrock:ListFoundationModels, or pick another model with /model.")
			break
		}
		p.down = true
		p.What, p.Do = "This AWS account has no access to "+orModels(model)+" "+where+h,
			"Open the model in the model catalog of the Bedrock console, in that region, and ask for access. "+anotherModel
	case strings.Contains(lower, "on-demand throughput"):
		p.down = true
		p.What, p.Do = fmt.Sprintf("The model %q can only be called through an inference profile%s", model, h), "Its name has a region's word in front. "+anotherModel
	case status == http.StatusNotFound, strings.Contains(lower, "model identifier is invalid"), strings.Contains(lower, "model id"):
		p.down, p.noAPI, p.failure = true, false, "model_not_found"
		p.What, p.Do = fmt.Sprintf("Bedrock has no model %q %s%s", model, where, h), anotherModel+" "+toRegion
	case status == http.StatusTooManyRequests, code == "ServiceQuotaExceededException":
		p.What, p.Do = "The AWS quota for "+orModels(model)+" "+where+" is used up"+h,
			"Wait a little and send it again, pick another model with /model, or ask for more under Service Quotas in the AWS console."
	}
	return p, false
}

func orModels(model string) string {
	if model == "" {
		return "the list of models"
	}
	return "the model " + strconv.Quote(model)
}

func plainError(msg string) []byte {
	b, _ := json.Marshal(map[string]string{"message": msg})
	return b
}

func signInDo(source string) string {
	switch profile, ok := strings.CutPrefix(source, "profile "); {
	case ok:
		return aws.SignInAgain(profile)
	case source == "the environment":
		return "The variables AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY and AWS_SESSION_TOKEN hold a session that is over. Set new ones, then run from that shell: onlybash restart"
	case source == "awsCredentialExport":
		return "Check the command in awsCredentialExport: it printed these."
	}
	return aws.SignInAgain("")
}

// clockProblem says how far this computer's clock is from the server's.
func clockProblem(date string, here time.Time) string {
	there, err := http.ParseTime(date)
	off := here.Sub(there).Round(time.Minute)
	if err != nil || off.Abs() < time.Minute {
		return "The clock of this computer is wrong"
	}
	word := "ahead of"
	if off < 0 {
		word = "behind"
	}
	return "The clock of this computer is " + strings.TrimSuffix(off.Abs().String(), "0s") + " " + word + " AWS's"
}

func (t *bedrockAttempt) unreachable(cfg ProviderConfig, err error) error {
	p, ok := connectionProblem(cfg, err).(*Problem) //nolint:errorlint // connectionProblem's own
	if !ok {
		return err
	}
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.IsNotFound && t.b.BaseURL == "" {
		p.What = "There is no address of Bedrock for the region " + t.b.Region
		p.Do = "Check the network. If the region is wrong: " + strings.ToLower(toRegion[:1]) + toRegion[1:]
	} else {
		p.Do = strings.ReplaceAll(p.Do, "onlybash config set providers."+cfg.displayName()+".baseUrl URL", "ANTHROPIC_BEDROCK_BASE_URL")
	}
	return p
}

// get asks Bedrock's control plane.
func (b *Bedrock) get(ctx context.Context, cfg ProviderConfig, path string, out any) error {
	for renewed := false; ; renewed = true {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, b.controlURL()+path, nil)
		if err != nil {
			return err
		}
		calls.SetHeader(r.Header, "Accept", "application/json")
		t := &bedrockAttempt{b: b, at: time.Now()}
		if t.used, err = b.authorize(ctx, cfg, r, nil); err != nil {
			if no := (*cloud.CredentialError)(nil); errors.As(err, &no) {
				return credentialProblem(cfg, no)
			}
			return err
		}
		resp, err := staying(clientOr(cfg.HTTPClient)).Do(r)
		if err != nil {
			return t.unreachable(cfg, err)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		if err != nil {
			return connectionProblem(cfg, err)
		}
		if resp.StatusCode == http.StatusOK {
			if err := json.Unmarshal(raw, out); err != nil {
				return notAPIProblem(cfg, r.URL.String(), raw, err)
			}
			return nil
		}
		problem, renew := t.refused(cfg, "", resp, raw)
		if !renew || renewed {
			return problem
		}
	}
}

type inferenceProfile struct {
	ID     string `json:"inferenceProfileId"`
	ARN    string `json:"inferenceProfileArn"`
	Status string `json:"status"`
	Type   string `json:"type"`
	Models []struct {
		ARN string `json:"modelArn"`
	} `json:"models"`
}

type foundationModel struct {
	ID        string   `json:"modelId"`
	Input     []string `json:"inputModalities"`
	Types     []string `json:"inferenceTypesSupported"`
	Streams   *bool    `json:"responseStreamingSupported"`
	Lifecycle struct {
		Start any `json:"startOfLifeTime"`
		End   any `json:"endOfLifeTime"`
	} `json:"modelLifecycle"`
}

// vendor is what the ids of Anthropic's models at Bedrock begin with; the
// others do not take the Messages API.
const vendor = "anthropic."

// list is the inference profiles and the models that this region offers the
// account, newest model first, as AWS dates them. One that may not be listed
// is left out when the others can be.
func (b *Bedrock) list(ctx context.Context, cfg ProviderConfig) ([]ModelInfo, error) {
	var system, own []inferenceProfile
	var models struct {
		Models []foundationModel `json:"modelSummaries"`
	}
	fails := make([]error, 3)
	var wg sync.WaitGroup
	wg.Go(func() { system, fails[0] = b.profiles(ctx, cfg, "SYSTEM_DEFINED") })
	wg.Go(func() { fails[1] = b.get(ctx, cfg, "/foundation-models?byProvider=anthropic", &models) })
	wg.Go(func() { own, fails[2] = b.profiles(ctx, cfg, "APPLICATION") })
	wg.Wait()
	if fails[0] != nil && (fails[1] != nil || len(models.Models) == 0) {
		return nil, fails[0]
	}
	known := map[string]foundationModel{}
	for _, m := range models.Models {
		known[m.ID] = m
	}
	type entry struct {
		id, model string
		rank      int
	}
	var all []entry
	prefix := b.Prefix + "."
	for _, p := range append(system, own...) {
		if p.Status != "" && p.Status != "ACTIVE" || len(p.Models) == 0 {
			continue
		}
		id := p.Models[0].ARN
		id = id[strings.LastIndex(id, "/")+1:]
		e := entry{p.ID, id, 1}
		switch {
		case p.Type == "APPLICATION":
			e.id, e.rank = p.ARN, 3 // only the whole name works
		case strings.HasPrefix(p.ID, prefix):
			e.rank = 0
		}
		if strings.HasPrefix(id, vendor) && e.id != "" {
			all = append(all, e)
		}
	}
	for _, m := range models.Models {
		if strings.HasPrefix(m.ID, vendor) && slices.Contains(m.Types, "ON_DEMAND") {
			all = append(all, entry{m.ID, m.ID, 2})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		x, y := all[i], all[j]
		if c := awsTime(known[x.model].Lifecycle.Start).Compare(awsTime(known[y.model].Lifecycle.Start)); c != 0 {
			return c > 0
		}
		if x.model != y.model {
			return x.model > y.model
		}
		return x.rank < y.rank
	})
	var out []ModelInfo
	for _, e := range all {
		m := known[e.model]
		if m.Streams != nil && !*m.Streams {
			continue
		}
		if end := awsTime(m.Lifecycle.End); !end.IsZero() && end.Before(time.Now()) {
			continue // a request for it fails
		}
		if !slices.ContainsFunc(out, func(i ModelInfo) bool { return i.ID == e.id }) {
			out = append(out, ModelInfo{ID: e.id, NoVision: len(m.Input) > 0 && !slices.Contains(m.Input, "IMAGE")})
		}
	}
	return out, nil
}

// awsTime reads a time that a JSON API of AWS sends: text, or seconds.
func awsTime(v any) time.Time {
	switch v := v.(type) {
	case string:
		t, _ := time.Parse(time.RFC3339, v)
		return t
	case float64:
		sec, part := math.Modf(v)
		return time.Unix(int64(sec), int64(part*1e9))
	}
	return time.Time{}
}

func (b *Bedrock) profiles(ctx context.Context, cfg ProviderConfig, kind string) (all []inferenceProfile, err error) {
	next := ""
	for range 20 {
		q := url.Values{"maxResults": {"1000"}, "type": {kind}}
		if next != "" {
			q.Set("nextToken", next)
		}
		var page struct {
			Profiles []inferenceProfile `json:"inferenceProfileSummaries"`
			Next     string             `json:"nextToken"`
		}
		if err := b.get(ctx, cfg, "/inference-profiles?"+q.Encode(), &page); err != nil {
			return all, err
		}
		all = append(all, page.Profiles...)
		if next = page.Next; next == "" {
			break
		}
	}
	return all, nil
}

// RegionPrefix is the word that the inference profiles of a region's part of
// the world begin with, as in Claude Code; want is the person's own choice.
func RegionPrefix(region, want string) string {
	if strings.HasPrefix(region, "us-gov-") {
		return "us-gov"
	}
	if want = strings.ToLower(strings.TrimSuffix(want, ".")); slices.Contains([]string{"us", "eu", "apac", "jp", "au", "global"}, want) {
		return want
	}
	for _, p := range [][2]string{{"us-", "us"}, {"eu-", "eu"}, {"ap-", "apac"}} {
		if strings.HasPrefix(region, p[0]) {
			return p[1]
		}
	}
	return "global"
}

// BedrockTier is ANTHROPIC_BEDROCK_SERVICE_TIER when Bedrock knows it.
func BedrockTier() string {
	if t := strings.ToLower(envvar.Get("ANTHROPIC_BEDROCK_SERVICE_TIER")); slices.Contains([]string{"default", "flex", "priority"}, t) {
		return t
	}
	return ""
}
