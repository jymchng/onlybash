package tui

import (
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// cloudNeeds says what a provider in a cloud lacks, "" for any other.
func cloudNeeds(p *client.ProviderModels, short bool) string {
	few, all := config.CloudNeeds(p.Auth)
	if short {
		return i18n.Look(few)
	}
	return i18n.Look(all)
}

// The texts of config.CloudNeeds.
var _ = []string{
	i18n.Mark("AWS credentials or $AWS_BEARER_TOKEN_BEDROCK"),
	i18n.Mark("Amazon Bedrock needs AWS credentials. Sign in with AWS's own tool, for example: aws configure sso · or store a Bedrock API key: onlybash auth login bedrock"),
	i18n.Mark("$ANTHROPIC_VERTEX_PROJECT_ID and gcloud's sign-in"),
	i18n.Mark("Google Cloud needs your project and a sign-in. Set ANTHROPIC_VERTEX_PROJECT_ID, sign in with: gcloud auth application-default login · then run: onlybash restart"),
	i18n.Mark("the resource's address and key"),
	i18n.Mark("Azure needs the address of your resource and its key, or a sign-in with: az login. Set AZURE_OPENAI_ENDPOINT and AZURE_OPENAI_API_KEY, for Anthropic's models ANTHROPIC_FOUNDRY_RESOURCE and ANTHROPIC_FOUNDRY_API_KEY · then run: onlybash restart"),
}

// signInLines is what a model.retry event has of a command that signs in
// again (awsAuthRefresh), nil for any other.
func signInLines(ev *core.Event) []string {
	if line, _ := ev.Data["sign_in"].(string); line != "" {
		return []string{line}
	}
	return nil
}

// lastLines keeps what a person needs of a sign-in: the address and the code
// are printed last.
func lastLines(lines []string) []string { return lines[max(0, len(lines)-4):] }

// signInText shows them whole: an address cut off is of no use.
func (m *model) signInText(dim style) string {
	var b strings.Builder
	width := max(20, m.width-6)
	for _, line := range m.retry.signIn {
		for r := []rune(plainLine(line)); len(r) > 0; {
			n := min(width, len(r))
			b.WriteString("     " + dim.Render(string(r[:n])) + "\n")
			r = r[n:]
		}
	}
	return b.String()
}

// SignIn is the line of a command that signs in again, "" for another wait.
func SignIn(data map[string]any) string {
	line, _ := data["sign_in"].(string)
	return plainLine(line)
}
