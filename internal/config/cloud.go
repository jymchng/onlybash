package config

import (
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/cloud/aws"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
)

// The providers in the clouds: how each finds credentials, and what they
// still need. They are ProviderSettings entries like every other; "auth" says
// that the cloud's own way of signing in is meant.

// AuthAWS is the "auth" of Amazon Bedrock: requests are signed with AWS
// credentials, or carry a Bedrock API key.
const AuthAWS = "aws-sigv4"

// hostedByEnv is the provider that Claude Code's switch for a cloud chooses,
// for a person who named none; "" without one.
func hostedByEnv() string {
	if model.CloudSwitch("USE_BEDROCK") {
		return "bedrock"
	}
	return ""
}

// inUse is the name of the provider that s leads to.
func (s *Settings) inUse() string {
	return firstNonEmpty(os.Getenv("ONLYBASH_PROVIDER"), s.Provider, hostedByEnv(), "anthropic")
}

// applyCloudEnv is applyEnvLayer for a provider in a cloud: its own address,
// and, when the person uses it, Claude Code's variables for every provider.
func (s *Settings) applyCloudEnv() {
	b, ok := s.Providers["bedrock"]
	if !ok {
		return
	}
	if v := envvar.Get("ANTHROPIC_BEDROCK_BASE_URL"); v != "" {
		b.BaseURL = v
	}
	if key, _, _ := s.LookupProvider(s.inUse()); key == "bedrock" {
		for name, value := range customHeaders() {
			b.setHeader(name, value)
		}
		if v := envvar.Get("ANTHROPIC_MODEL"); v != "" {
			b.Model, s.Model = v, v
		}
	}
	s.Providers["bedrock"] = b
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
func (p ProviderSettings) InCloud() bool { return strings.EqualFold(p.Auth, AuthAWS) }

// cloud is what the model layer needs for a provider in a cloud, or nil.
func (c *Config) cloud(ps ProviderSettings, baseURL string) model.Cloud {
	if !ps.InCloud() {
		return nil
	}
	region, _ := aws.Region()
	return model.NewBedrock(model.BedrockOptions{
		Region: region, BaseURL: baseURL, Profile: aws.Profile(),
		Export: c.Settings().AWSCredentialExport, Refresh: c.Settings().AWSAuthRefresh,
		NoAuth: model.CloudSwitch("SKIP_BEDROCK_AUTH"), Tier: model.BedrockTier(),
		Prefix: model.RegionPrefix(region, envvar.Get("ANTHROPIC_BEDROCK_REGION_PREFIX")),
	})
}

// cloudReady reports whether there is something to sign in with. No service is
// asked: a machine at AWS that gets its credentials from there counts once the
// person chose the provider.
func (c *Config) cloudReady(name string, ps ProviderSettings) bool {
	if name == c.Provider && !c.unchosen || hostedByEnv() == name ||
		model.CloudSwitch("SKIP_BEDROCK_AUTH") || c.Settings().AWSCredentialExport != "" || aws.Found() {
		return true
	}
	key, _ := c.resolveKey(name, ps)
	return key != ""
}

// CloudNeeds says what a provider in a cloud lacks: in a few words for a
// table, and as a sentence. "" for any other provider.
func CloudNeeds(auth string) (short, long string) {
	if strings.EqualFold(auth, AuthAWS) {
		return "AWS credentials or $AWS_BEARER_TOKEN_BEDROCK",
			"Amazon Bedrock needs AWS credentials. Sign in with AWS's own tool, for example: aws configure sso · or store a Bedrock API key: onlybash auth login bedrock"
	}
	return "", ""
}

// CloudPlace says where the requests of a provider in a cloud go and what they
// are signed with, "" for any other.
func (c *Config) CloudPlace(name string) string {
	key, ps, _ := c.LookupProvider(name)
	if !ps.InCloud() {
		return ""
	}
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
}
