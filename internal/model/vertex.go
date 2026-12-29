package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/cloud"
	"github.com/jymchng/onlybash/internal/cloud/google"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
)

// Vertex is Google Cloud's Agent Platform (formerly Vertex AI) for Anthropic's
// models. It is comparable by pointer, as Bedrock is.
type Vertex struct {
	VertexOptions
	creds *google.Chain
}

// VertexOptions is what a person can choose about it.
type VertexOptions struct {
	// Project and Region are where requests go: a region, "us", "eu" or
	// "global".
	Project, Region string
	// BaseURL replaces Google's own address, "/v1" included.
	BaseURL string
	// Refresh is gcpAuthRefresh.
	Refresh string
	// NoAuth sends requests without a token, to a gateway that adds it.
	NoAuth bool
	// File is the credentials file: another one is another Vertex.
	File string
}

var (
	vertexesMu sync.Mutex
	vertexes   = map[VertexOptions]*Vertex{}
)

// NewVertex returns the Vertex for o, which keeps its token.
func NewVertex(o VertexOptions) *Vertex {
	vertexesMu.Lock()
	defer vertexesMu.Unlock()
	v := vertexes[o]
	if v == nil {
		v = &Vertex{VertexOptions: o, creds: &google.Chain{Refresh: cloud.Command(o.Refresh)}}
		vertexes[o] = v
	}
	return v
}

// VertexRegion is the region of CLOUD_ML_REGION, as in Claude Code: a value
// that is no region counts as not set.
func VertexRegion() string {
	if r := envvar.Get("CLOUD_ML_REGION"); google.ValidLocation(r) {
		return r
	}
	return "us-east5"
}

// regionOf is the region for a model: VERTEX_REGION_CLAUDE_HAIKU_4_5 or, for
// some, VERTEX_REGION_CLAUDE_4_6_OPUS, else the one for all.
func (v *Vertex) regionOf(model string) string {
	name, _, _ := strings.Cut(strings.ToUpper(model), "@")
	words := strings.Split(name, "-")
	if len(words) > 2 && words[0] == "CLAUDE" {
		rest := words[1:]
		var turned []string
		if i := slices.IndexFunc(rest, func(w string) bool { return strings.Trim(w, "0123456789") == "" }); i > 0 {
			turned = append(slices.Clone(rest[i:]), rest[:i]...)
		}
		for _, w := range [][]string{rest, turned} {
			if r := envvar.Get("VERTEX_REGION_CLAUDE_" + strings.Join(w, "_")); len(w) > 0 && google.ValidLocation(r) {
				return r
			}
		}
	}
	return v.Region
}

func (v *Vertex) signIn(ctx context.Context, say func(string)) (bool, error) {
	if v.Refresh == "" {
		return false, nil
	}
	return true, v.creds.Refresh.SignIn(ctx, say)
}

// root is the address of a region, "/v1" included.
func (v *Vertex) root(region string) string {
	switch {
	case v.BaseURL != "":
		return strings.TrimRight(v.BaseURL, "/")
	case region == "global":
		return "https://aiplatform.googleapis.com/v1"
	case region == "us", region == "eu":
		return "https://aiplatform." + region + ".rep.googleapis.com/v1"
	}
	return "https://" + region + "-aiplatform.googleapis.com/v1"
}

func (v *Vertex) authorize(ctx context.Context, r *http.Request) (google.Token, error) {
	if v.NoAuth {
		return google.Token{}, nil
	}
	t, err := v.creds.Token(ctx)
	if err == nil {
		calls.SetHeader(r.Header, "Authorization", "Bearer "+t.Value)
		if t.Quota != "" {
			calls.SetHeader(r.Header, "X-Goog-User-Project", t.Quota)
		}
	}
	return t, err
}

func (v *Vertex) newAttempt() cloudAttempt { return &vertexAttempt{v: v} }

type vertexAttempt struct {
	v    *Vertex
	used google.Token
	at   time.Time
	body []byte
}

const vertexVersion = "vertex-2023-10-16"

const toProject = "Set ANTHROPIC_VERTEX_PROJECT_ID, in the shell or in the settings (\"env\": {\"ANTHROPIC_VERTEX_PROJECT_ID\": \"…\"}), then run: onlybash restart"

func (t *vertexAttempt) messages(ctx context.Context, cfg ProviderConfig, model string, body []byte) (*http.Request, error) {
	if t.v.Project == "" {
		return nil, &cloud.CredentialError{What: "Nothing says which Google Cloud project the requests are for", Do: toProject}
	}
	if t.body == nil {
		var err error
		if t.body, err = hostedBody(body, vertexVersion, ""); err != nil {
			return nil, err
		}
	}
	region := t.v.regionOf(model)
	at := t.v.root(region) + "/projects/" + url.PathEscape(t.v.Project) + "/locations/" + region + "/publishers/anthropic/models/" + url.PathEscape(model) + ":streamRawPredict"
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, at, bytes.NewReader(t.body))
	if err != nil {
		return nil, errs.Errorf("vertex: build request: %w", err)
	}
	calls.SetHeader(r.Header, "Content-Type", "application/json")
	calls.SetHeader(r.Header, "Accept", "text/event-stream")
	for k, val := range cfg.Headers {
		calls.SetHeader(r.Header, k, val)
	}
	if more, _ := ctx.Value(betasKey{}).(string); more != "" {
		calls.SetHeader(r.Header, "Anthropic-Beta", strings.TrimPrefix(r.Header.Get("Anthropic-Beta")+","+more, ","))
	}
	t.used, err = t.v.authorize(ctx, r)
	t.at = time.Now()
	return r, err
}

func (t *vertexAttempt) stream(ProviderConfig, *http.Response) error { return nil } // server-sent events already

// googleRefusal is Google's error: its word for the kind, the reason in the
// details, and the message. A streaming address sends it in a list.
func googleRefusal(raw []byte) (status, reason, msg string) {
	type refusal struct {
		Error struct {
			Status, Message string
			Details         []struct{ Reason string }
		}
	}
	var one refusal
	var many []refusal
	if json.Unmarshal(raw, &many) == nil && len(many) > 0 {
		one = many[0]
	} else {
		_ = json.Unmarshal(raw, &one)
	}
	for _, d := range one.Error.Details {
		reason = firstNonEmpty(reason, d.Reason)
	}
	return one.Error.Status, reason, one.Error.Message
}

func (t *vertexAttempt) refused(cfg ProviderConfig, model string, resp *http.Response, raw []byte) (error, bool) { //nolint:revive // as Bedrock's
	code, reason, msg := googleRefusal(raw)
	if msg == "" {
		_, msg = refusal(resp.StatusCode, raw)
	}
	msg = t.used.Hide(msg)
	err := statusProblem(cfg, model, resp.Request.URL.String(), resp.StatusCode, plainError(msg))
	p, ok := err.(*Problem) //nolint:errorlint // statusProblem's own
	if !ok || errors.Is(p.kind, ErrContextOverflow) {
		return err, false
	}
	low := strings.ToLower(msg)
	h := fmt.Sprintf(" (HTTP %d%s)", resp.StatusCode, strings.TrimSuffix(" "+firstNonEmpty(reason, code), " "))
	region := t.v.regionOf(model)
	where := "in the location " + region + " of the project " + t.v.Project
	say := func(failure, what, do string) {
		p.What, p.Do, p.failure, p.noAPI, p.down = what+h, do, failure, false, false
	}
	const auth = "authentication_failed"
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		say(auth, "Google no longer takes the credentials of "+firstNonEmpty(t.used.Source, "this request"), google.SignInAgain)
		t.v.creds.Forget(t.used)
		return p, true
	case strings.Contains(low, "data sharing"):
		say("", "Google asks this project to turn data sharing on for "+orModels(model),
			"Open the model in the Model Garden of the Google Cloud console and follow its data sharing step for the location "+region+". "+anotherModel)
		p.down = true
	case reason == "SERVICE_DISABLED", strings.Contains(low, "has not been used in project"):
		say(auth, "The Agent Platform API (Vertex AI) is not switched on in the project "+t.v.Project, "Run: gcloud services enable aiplatform.googleapis.com --project "+t.v.Project+" · then wait a few minutes.")
	case reason == "CONSUMER_INVALID", reason == "USER_PROJECT_DENIED", strings.Contains(low, "invalid resource field value"), strings.Contains(low, "project not found"):
		say(auth, "Google does not know the project "+t.v.Project+", or you may not use it", toProject)
	case resp.StatusCode == http.StatusForbidden:
		say(auth, "Your Google identity ("+firstNonEmpty(t.used.Source, "of the gateway")+") may not use "+orModels(model)+" "+where,
			"Ask whoever runs the project for the role Agent Platform User (roles/aiplatform.user), and check the project's name in ANTHROPIC_VERTEX_PROJECT_ID.")
	case resp.StatusCode == http.StatusNotFound, code == "FAILED_PRECONDITION", strings.Contains(low, "not servable in region"), strings.Contains(low, "not supported in"):
		say("model_not_found", "Google has no "+strings.TrimPrefix(orModels(model), "the ")+" for you "+where,
			"Enable it in the Model Garden of the Google Cloud console. Newer models are only at global, us or eu: set CLOUD_ML_REGION, then run: onlybash restart · "+anotherModel)
		p.down = true
	case resp.StatusCode == http.StatusTooManyRequests:
		p.What, p.Do = "The Google Cloud quota for "+orModels(model)+" "+where+" is used up"+h,
			"Wait a little and send it again, pick another model with /model, set CLOUD_ML_REGION to global, or ask for more under Quotas in the Google Cloud console."
	}
	return p, false
}

func (t *vertexAttempt) unreachable(cfg ProviderConfig, err error) error {
	p, ok := connectionProblem(cfg, err).(*Problem) //nolint:errorlint // connectionProblem's own
	if !ok {
		return err
	}
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.IsNotFound && t.v.BaseURL == "" {
		p.What = "Google has no address for the location " + t.v.Region
		p.Do = "Check the network. If the location is wrong, set CLOUD_ML_REGION (such as global, us or eu), then run: onlybash restart"
	} else {
		p.Do = strings.ReplaceAll(p.Do, "onlybash config set providers."+cfg.displayName()+".baseUrl URL", "ANTHROPIC_VERTEX_BASE_URL")
	}
	return p
}

// list is Anthropic's models in Google's Model Garden, the newest versions
// first. The garden is the same for all: it does not say which ones the
// project has enabled.
func (v *Vertex) list(ctx context.Context, cfg ProviderConfig) ([]ModelInfo, error) {
	var ids []string
	next := ""
	for range 20 {
		var page struct {
			Models []struct {
				Name    string `json:"name"`
				Version string `json:"versionId"`
			} `json:"publisherModels"`
			Next string `json:"nextPageToken"`
		}
		q := url.Values{"pageSize": {"100"}}
		if next != "" {
			q.Set("pageToken", next)
		}
		if err := v.get(ctx, cfg, strings.TrimSuffix(v.root(v.Region), "/v1")+"/v1beta1/publishers/anthropic/models?"+q.Encode(), &page); err != nil {
			return nil, err
		}
		for _, m := range page.Models {
			id := m.Name[strings.LastIndex(m.Name, "/")+1:]
			if len(m.Version) == 8 && strings.Trim(m.Version, "0123456789") == "" && !strings.Contains(id, "@") {
				id += "@" + m.Version // a date is part of the id
			}
			if id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if next = page.Next; next == "" {
			break
		}
	}
	sort.SliceStable(ids, func(i, j int) bool {
		_, x := ClaudeVersion(ids[i])
		_, y := ClaudeVersion(ids[j])
		return x > y
	})
	out := make([]ModelInfo, len(ids))
	for i, id := range ids {
		out[i].ID = id
	}
	return out, nil
}

func (v *Vertex) get(ctx context.Context, cfg ProviderConfig, at string, out any) error {
	for renewed := false; ; renewed = true {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
		if err != nil {
			return err
		}
		t := &vertexAttempt{v: v, at: time.Now()}
		if t.used, err = v.authorize(ctx, r); err != nil {
			if no := (*cloud.CredentialError)(nil); errors.As(err, &no) {
				return credentialProblem(cfg, no)
			}
			return err
		}
		if t.used.Quota == "" && v.Project != "" {
			calls.SetHeader(r.Header, "X-Goog-User-Project", v.Project) // the address names none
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
				return notAPIProblem(cfg, at, raw, err)
			}
			return nil
		}
		problem, renew := t.refused(cfg, "", resp, raw)
		if !renew || renewed {
			return problem
		}
	}
}
