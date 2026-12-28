package config

import (
	"os"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/cloud/aws"
	"github.com/jymchng/onlybash/internal/cloud/google"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
)

// The providers in the clouds: how each finds credentials, and what they
// still need. They are ProviderSettings entries like every other; "auth" says
// that the cloud's own way of signing in is meant.

const (
	// AuthAWS is the "auth" of Amazon Bedrock: requests are signed with AWS
	// credentials, or carry a Bedrock API key.
	AuthAWS = "aws-sigv4"
	// AuthGoogle is the one of Google Cloud's Agent Platform (Vertex AI): a
	// token from Google's Application Default Credentials.
	AuthGoogle = "google-oauth"
)

// clouds are the built-in providers in a cloud, with Claude Code's word in
// CLAUDE_CODE_USE_… and its variable for another address.
var clouds = []cloudName{
	{"bedrock", "BEDROCK", "ANTHROPIC_BEDROCK_BASE_URL"},
	{"vertex", "VERTEX", "ANTHROPIC_VERTEX_BASE_URL"},
}

type cloudName struct{ name, word, baseURL string }

// hostedByEnv is the provider that Claude Code's switch for a cloud chooses,
// for a person who named none; "" without one.
func hostedByEnv() string {
	for _, c := range clouds {
		if model.CloudSwitch("USE_" + c.word) {
			return c.name
		}
	}
	return ""
}

// inUse is the name of the provider that s leads to.
func (s *Settings) inUse() string {
	return firstNonEmpty(os.Getenv("ONLYBASH_PROVIDER"), s.Provider, hostedByEnv(), "anthropic")
}

// applyCloudEnv is applyEnvLayer for the providers in a cloud: their own
// addresses, and, for the one in use, Claude Code's variables for every
// provider. It runs each time the settings are read, so it looks up little.
func (s *Settings) applyCloudEnv() {
	for _, c := range clouds {
		s.setBaseURL(c.name, envvar.Get(c.baseURL))
	}
	headers, name := customHeaders(), envvar.Get("ANTHROPIC_MODEL")
	if len(headers) == 0 && name == "" {
		return
	}
	used, p, ok := s.LookupProvider(s.inUse())
	if !ok || !p.InCloud() || !slices.ContainsFunc(clouds, func(c cloudName) bool { return c.name == used }) {
		return
	}
	p = s.Providers[used]
	for header, value := range headers {
		p.setHeader(header, value)
	}
	if name != "" {
		p.Model, s.Model = name, name
	}
	s.Providers[used] = p
}

func (s *Settings) setBaseURL(provider, address string) {
	if p, ok := s.Providers[provider]; ok && address != "" {
		p.BaseURL = address
		s.Providers[provider] = p
	}
}

// customHeaders are ANTHROPIC_CUSTOM_HEADERS and ANTHROPIC_BETAS.
func customHeaders() map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(envvar.Get("ANTHROPIC_CUSTOM_HEADERS"), "\n") {
		if name, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(name) != "" {
			out[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	if v := envvar.Get("ANTHROPIC_BETAS"); v != "" {
		out["anthropic-beta"] = v
	}
	return out
}

func (p *ProviderSettings) setHeader(name, value string) {
	if p.Headers == nil {
		p.Headers = map[string]string{}
	}
	p.Headers[name] = value
}

// InCloud reports whether the provider signs in the way of a cloud.
func (p ProviderSettings) InCloud() bool { short, _ := CloudNeeds(p.Auth); return short != "" }

func (p ProviderSettings) signsIn(auth string) bool { return strings.EqualFold(p.Auth, auth) }

// cloud is what the model layer needs for a provider in a cloud, or nil.
func (c *Config) cloud(ps ProviderSettings, baseURL string) model.Cloud {
	switch {
	case ps.signsIn(AuthAWS):
		region, _ := aws.Region()
		return model.NewBedrock(model.BedrockOptions{
			Region: region, BaseURL: baseURL, Profile: aws.Profile(),
			Export: c.Settings().AWSCredentialExport, Refresh: c.Settings().AWSAuthRefresh,
			NoAuth: model.CloudSwitch("SKIP_BEDROCK_AUTH"), Tier: model.BedrockTier(),
			Prefix: model.RegionPrefix(region, envvar.Get("ANTHROPIC_BEDROCK_REGION_PREFIX")),
		})
	case ps.signsIn(AuthGoogle):
		project, _ := google.Project()
		return model.NewVertex(model.VertexOptions{
			Project: project, Region: model.VertexRegion(), BaseURL: baseURL,
			Refresh: c.Settings().GCPAuthRefresh, NoAuth: model.CloudSwitch("SKIP_VERTEX_AUTH"),
			File: envvar.Get("GOOGLE_APPLICATION_CREDENTIALS"),
		})
	}
	return nil
}

// cloudReady reports whether there is something to sign in with. No service is
// asked: a machine in the cloud that gets its credentials from there counts
// once the person chose the provider.
func (c *Config) cloudReady(name string, ps ProviderSettings) bool {
	chosen := name == c.Provider && !c.unchosen
	if ps.signsIn(AuthGoogle) {
		project, _ := google.Project()
		return project != "" && (chosen || model.CloudSwitch("SKIP_VERTEX_AUTH") || google.Found())
	}
	if chosen || model.CloudSwitch("SKIP_BEDROCK_AUTH") || c.Settings().AWSCredentialExport != "" || aws.Found() {
		return true
	}
	key, _ := c.resolveKey(name, ps)
	return key != ""
}

// CloudNeeds says what a provider in a cloud lacks: in a few words for a
// table, and as a sentence. "" for any other provider.
func CloudNeeds(auth string) (short, long string) {
	switch strings.ToLower(auth) {
	case AuthAWS:
		return "AWS credentials or $AWS_BEARER_TOKEN_BEDROCK",
			"Amazon Bedrock needs AWS credentials. Sign in with AWS's own tool, for example: aws configure sso · or store a Bedrock API key: onlybash auth login bedrock"
	case AuthGoogle:
		return "$ANTHROPIC_VERTEX_PROJECT_ID and gcloud's sign-in",
			"Google Cloud needs your project and a sign-in. Set ANTHROPIC_VERTEX_PROJECT_ID, sign in with: gcloud auth application-default login · then run: onlybash restart"
	}
	return "", ""
}

// CloudPlace says where the requests of a provider in a cloud go and whose
// credentials they carry, "" for any other.
func (c *Config) CloudPlace(name string) string {
	key, ps, _ := c.LookupProvider(name)
	switch {
	case ps.signsIn(AuthAWS):
		region, from := aws.Region()
		with := "AWS profile " + aws.Profile()
		if v, src := c.resolveKey(key, ps); v != "" {
			with = "Bedrock API key (" + src + ")"
		} else if envvar.Set("AWS_ACCESS_KEY_ID") {
			with = "the AWS keys in the environment"
		} else if c.Settings().AWSCredentialExport != "" {
			with = "awsCredentialExport"
		}
		return "region " + region + " (" + from + ") · " + with
	case ps.signsIn(AuthGoogle):
		project, from := google.Project()
		if project == "" {
			return "no project: set ANTHROPIC_VERTEX_PROJECT_ID"
		}
		return "project " + project + " (" + from + ") · location " + model.VertexRegion() + " · Google's Application Default Credentials"
	}
	return ""
}
