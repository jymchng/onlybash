package runtime

// A question beside a conversation: the next prompt that a person may want to
// send, or a recap for someone who comes back. It goes at the end of the last
// request as that was sent, so the provider reads all but the newest messages
// from its cache. Nothing of it joins the conversation.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// AsideKind is what is asked.
type AsideKind string

const (
	AsideSuggestion AsideKind = "suggestion"
	AsideRecap      AsideKind = "recap"
)

// RecapMax is the most characters of a recap, as in Claude Code.
const RecapMax = 400

const (
	// suggestionMax is the longest suggestion shown: one more is no prompt
	// that a person would have typed.
	suggestionMax = 200
	// asideTokens caps the reply, reasoning included.
	asideTokens = 2048
)

const asideDirective = "\n\nThis question is not part of the conversation. No tool will run: a tool call in this reply is ignored. Reply with text only."

var asidePrompts = map[AsideKind]string{
	AsideSuggestion: "Predict the message that the user is most likely to send next in this conversation, in their words and language, on one line of at most twelve words. Reply with that message only, without quotes. Reply NONE when nothing in the conversation points to one.",
	AsideRecap:      "In one or two sentences, at most 60 words, recap this conversation for someone returning to it: what the task is and where it stands now. Reply with the recap only.",
}

// Ended is the last request of a run that ended well with what came after it.
type Ended struct {
	Request model.Request
	// Entries is how many the transcript had: another number is another
	// conversation (/rewind, /compact).
	Entries int
	At      time.Time // when the provider answered
	Cached  int64     // tokens it read from its cache or wrote to it
	Plan    bool      // in plan mode
}

// Warm reports whether the provider should still have the request.
func (r *Ended) Warm(now time.Time) bool { return now.Sub(r.At) < CacheLife(r.Request.Cache.TTL) }

// CacheLife is how long a provider keeps a prompt for the setting ttl.
func CacheLife(ttl string) time.Duration {
	if ttl == "1h" || ttl == "24h" {
		return time.Hour
	}
	return 5 * time.Minute
}

// sentRequest is the newest request that was answered.
type sentRequest struct {
	req     model.Request
	entries int // of the transcript then
	at      time.Time
	cached  int64
}

// reportEnded hands the last request to cfg.Ended, unless most of the budget
// is spent: nobody asked for what would be paid with it.
func (e *EngineImpl) reportEnded(cfg *Config, st *runState) {
	if cfg.Ended == nil || st.sent.at.IsZero() {
		return
	}
	if used, limit := st.meter.budget(); limit > 0 && used >= 0.8*limit {
		return
	}
	msgs := st.tr.ModelMessages()
	if n := st.sent.entries; n >= len(msgs) || msgs[n].Role != model.RoleAssistant {
		return // rewritten since
	}
	req := st.sent.req
	req.Messages = slices.Concat(req.Messages, msgs[st.sent.entries:])
	cfg.Ended(&Ended{Request: req, Entries: len(msgs), At: st.sent.at, Cached: st.sent.cached,
		Plan: effectiveMode(cfg) == core.PermPlan})
}

// Aside asks kind at the end of r's request. "" is no answer worth showing.
func Aside(ctx context.Context, complete CompleteFunc, r *Ended, kind AsideKind) (string, error) {
	req := r.Request
	req.Messages = append(slices.Clip(req.Messages), model.Message{Role: model.RoleUser, Content: asidePrompts[kind] + asideDirective})
	if req.MaxTokens <= 0 || req.MaxTokens > asideTokens {
		req.MaxTokens = asideTokens
	}
	resp, err := complete(ctx, req)
	if err != nil {
		return "", err
	}
	if resp == nil {
		return "", errors.New("no reply")
	}
	text := resp.Message.Content
	if kind == AsideRecap {
		return ClipRecap(text), nil
	}
	if resp.StopReason == model.StopMaxTokens {
		return "", nil
	}
	return suggestion(text), nil
}

// ClipRecap is text on one line of at most RecapMax characters.
func ClipRecap(text string) string {
	text = oneLine(text)
	if r := []rune(text); len(r) > RecapMax {
		text = strings.TrimRightFunc(string(r[:RecapMax-1]), unicode.IsSpace) + "…"
	}
	return text
}

// suggestion is the prompt in a reply, "" when there is none.
func suggestion(text string) string {
	if text = strings.TrimSpace(text); strings.Contains(text, "\n") {
		return "" // an explanation, or the work itself
	}
	text = oneLine(text)
	if n := len(text); n > 1 && strings.ContainsRune("\"'`", rune(text[0])) && text[n-1] == text[0] {
		text = strings.TrimSpace(text[1 : n-1])
	}
	if len([]rune(text)) > suggestionMax || strings.EqualFold(strings.Trim(text, ".*"), "none") {
		return ""
	}
	return text
}

// oneLine leaves out what is no visible character: the text goes to a
// terminal, and a suggestion into the prompt.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r) && r != '\u200d':
			return -1
		}
		return r
	}, s)), " ")
}
