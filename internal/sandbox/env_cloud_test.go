package sandbox

import (
	"slices"
	"testing"
)

// The commands of an agent get no credentials of a cloud, whether or not the
// provider is in use.
func TestCommandsGetNoCloudCredentials(t *testing.T) {
	env := []string{"AWS_REGION=eu-west-1"}
	want := slices.Clone(env)
	for _, n := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_SECURITY_TOKEN",
		"AWS_BEARER_TOKEN_BEDROCK", "AWS_CONTAINER_AUTHORIZATION_TOKEN"} {
		env = append(env, n+"=value of "+n)
	}
	if got := inherited(env, nil); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
