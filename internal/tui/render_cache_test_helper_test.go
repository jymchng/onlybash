package tui

import "strings"

// legacyConversationBody reproduces the pre-PRD-001 conversationBody string
// concatenation for tests that check the cached paths against it.
func legacyConversationBody(m model) string {
	body := legacyHistoryBody(m)
	if m.running && m.fgShell != "" {
		body += "     " + m.styles.dim.Render(ctrlBHint()) + "\n"
	}
	if m.shellRunning {
		body += "  " + m.styles.dim.Render("⎿  Running…") + "\n"
	}
	if m.running && m.answer != "" {
		body += RenderAssistant(m.opts, m.answer, m.contentWidth())
	}
	if len(m.queued) > 0 || len(m.posted) > 0 {
		if body != "" && !strings.HasSuffix(body, "\n\n") {
			body += "\n"
		}
		for _, text := range m.queuedTexts() {
			body += strings.TrimRight(RenderUserTurn(m.opts, wrapPrompt(text, m.contentWidth())), "\n") + "\n"
		}
		body += m.styles.dim.Render("  ⎿  Queued · ctrl+x ctrl+s to send now") + "\n"
	}
	return body
}
