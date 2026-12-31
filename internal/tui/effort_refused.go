package tui

import (
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// effortOther words the event model.effort_off when it is about one level and
// not about every one: the provider refused it, or maxEffortLevel keeps out a
// level of the person's own.
func effortOther(data map[string]any, name, id, effort string) string {
	text := effortWords(data)
	used := text("used")
	switch text("reason") {
	case "limit":
		if used == "" {
			return i18n.F("effort %s is not sent: maxEffortLevel is %s, and no level of your own passes a limit. The model runs at its default.", effort, text("limit"))
		}
		return i18n.F("effort %s is not sent: maxEffortLevel is %s, and no level of your own passes a limit. The model runs at %s.", effort, text("limit"), used)
	case "level":
		var takes []string
		switch list := data["takes"].(type) {
		case []string:
			takes = list
		case []any: // from the server
			for _, l := range list {
				takes = append(takes, termtext.Printable(fmt.Sprint(l)))
			}
		}
		out := i18n.F("%s does not take effort %s for %s.", name, effort, id)
		if len(takes) > 0 {
			out += i18n.F(" It takes %s.", strings.Join(takes, ", "))
		}
		if used == "" {
			return out + i18n.T(" So none is sent for now.") + overTheLimit(data)
		}
		return out + i18n.F(" So it runs at %s for now.", used)
	}
	return ""
}

func effortWords(data map[string]any) func(k string) string {
	return func(k string) string { s, _ := data[k].(string); return termtext.Printable(s) }
}

// overTheLimit warns that no level is sent though maxEffortLevel is set.
func overTheLimit(data map[string]any) string {
	if most := effortWords(data)("limit"); most != "" {
		return i18n.F(" The model runs at its default, which may be above maxEffortLevel (%s).", most)
	}
	return ""
}
