package model

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// The names of the output limit in Chat Completions: the present one, and the
// one before it, which many servers still have.
const (
	newMax = "max_completion_tokens"
	oldMax = "max_tokens"
)

// maxNames are the names of the output limit that endpoints and models take
// instead of the one their dialect has, "" for none (card #539).
var maxNames Lessons[string]

var unknownField = lazyregexp.New(`(?i)(?:unsupported|unknown|unrecogni[sz]ed|unexpected|extra|additional) (?:request )?(?:parameter|argument|field|name|key|input|propert)|not (?:supported|permitted|allowed|recogni[sz]ed)|is not a field|does not (?:support|take|accept)`)

// refusesMax reports whether a refusal says that the server does not know the
// output limit by the name it was sent with. One that is about its size
// (OutputLimitFrom) is another matter.
func refusesMax(text, name string) bool {
	if name == "" || !unknownField.MatchString(text) {
		return false
	}
	for _, w := range fieldName.FindAllString(strings.ToLower(text), -1) {
		if w == name {
			return true
		}
	}
	return false
}

var fieldName = lazyregexp.New(`[a-z_]+`)

// withoutRefusedMax runs call with req, whose output limit has the name that
// the server is known to take. When it refuses that name the other one is
// tried, and then none: the reply is as long as the model makes it.
func withoutRefusedMax(ctx context.Context, cfg ProviderConfig, req Request, call func(Request) (*Response, error)) (*Response, error) {
	if req.MaxTokens <= 0 {
		return call(req)
	}
	model := firstNonEmpty(req.Model, cfg.Model)
	place := cfg.Name + "\x00" + cfg.BaseURL + "\x00" + model
	name := newMax
	if cfg.dialect().maxTokens {
		name = oldMax
	}
	if known, ok := maxNames.Of(ctx, place); ok {
		name = known
	}
	first, most := name, req.MaxTokens
	tried := map[string]bool{}
	for {
		if req.MaxTokens, req.oldMax = most, name == oldMax; name == "" {
			req.MaxTokens = 0
		}
		resp, err := call(req)
		refused := errors.Is(err, ErrInvalidRequest)
		if refused && refusesMax(err.Error(), name) {
			if _, size := OutputLimitFrom(err, most); !size {
				tried[name] = true
				switch {
				case !tried[newMax]:
					name = newMax
				case !tried[oldMax]:
					name = oldMax
				default:
					name = ""
				}
				continue
			}
		}
		// An answer, or a refusal for something else: the name was not it.
		if name != first && (err == nil || refused) {
			var says *Lesson
			if name == "" {
				says = &Lesson{Kind: LessonNoLimit, Provider: cfg.displayName(), Model: model}
			}
			slog.Info("the provider refused the name of the output limit", "provider", cfg.displayName(), "model", model, "refused", first, "used", name)
			maxNames.Learn(ctx, place, name, says)
		}
		return resp, err
	}
}
