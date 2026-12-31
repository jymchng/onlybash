package tui

import (
	"time"

	"github.com/jymchng/onlybash/internal/i18n"
	llm "github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Learned words the event model.learned: what a provider's refusal said about
// a model, and until when OnlyBash goes by it.
func Learned(data map[string]any) string {
	text := func(k string) string { s, _ := data[k].(string); return termtext.Printable(s) }
	who, name := text("provider"), text("model")
	limit, _ := data["limit"].(float64)
	if n, ok := data["limit"].(int); ok {
		limit = float64(n)
	}
	most := humanTokens(int64(limit))
	until := ""
	if at, err := time.Parse(time.RFC3339, text("until")); err == nil {
		until = at.Local().Format("15:04")
	}
	switch text("kind") {
	case llm.LessonOutput:
		return i18n.F("%s says that %s writes at most %s tokens in one reply. OnlyBash asks for no more until %s, then it tries again.", who, name, most, until)
	case llm.LessonCredit:
		return i18n.F("Your credit at %s is enough for %s tokens in this reply of %s only, so it can end early. Add credit there, or pick another model with /model.", who, most, name)
	case llm.LessonImages:
		return i18n.F("%s says that %s takes no pictures. It gets a note in their place until %s, then it is tried again.", who, name, until)
	case llm.LessonTemperature:
		return i18n.F("%s takes no temperature for %s, so the one that is set is left out until %s.", who, name, until)
	case llm.LessonNoLimit:
		return i18n.F("%s takes no output limit for %s, so a reply can be as long as the model makes it until %s, then the limit is tried again.", who, name, until)
	case llm.LessonAPI:
		return i18n.F("%s wants another API for %s (%s). OnlyBash uses it until %s, then it tries again.", who, name, text("api"), until)
	}
	return ""
}
