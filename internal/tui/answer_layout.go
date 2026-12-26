package tui

import "strings"

// answerIndent hangs an answer's lines under its first one.
const answerIndent = "  "

// addAnswer appends a streamed piece to the answer without copying what is
// there. m.answer stays a plain string: the builder only ever writes after
// it, and a different answer starts a new builder.
func (m *model) addAnswer(text string) {
	if m.answerBuf == nil || m.answerBuf.String() != m.answer {
		m.answerBuf = &strings.Builder{}
		m.answerBuf.WriteString(m.answer)
	}
	m.answerBuf.WriteString(text)
	m.answer = m.answerBuf.String()
}
