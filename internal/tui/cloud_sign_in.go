package tui

import (
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// cloudNeeds says what a provider in a cloud lacks, "" for any other.
func cloudNeeds(p *client.ProviderModels, short bool) string {
	few, all := config.CloudNeeds(p.Auth)
	if short {
		return few
	}
	return all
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
