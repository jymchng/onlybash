package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// Why a call did not run and why a turn ended, in the interface's language
// (card #534). The daemon speaks English: what it says is read by its codes,
// never by its words, and a code that has no words here shows the daemon's own.

// sentences writes a text whose formats all have a translation, or "" when
// one has none, and in English, where the daemon's own words stay.
func sentences(write func(say func(format string, args ...any) string) string) string {
	if i18n.Current() == "en" {
		return ""
	}
	whole := true
	text := write(func(format string, args ...any) string {
		whole = whole && i18n.Has(format)
		if len(args) == 0 {
			return i18n.Look(format)
		}
		return fmt.Sprintf(i18n.Look(format), args...)
	})
	if !whole {
		return ""
	}
	return strings.TrimSpace(text)
}

// refusalWords says why a tool call did not run, from the refusal of its
// tool.end.
func refusalWords(refusal map[string]any) string {
	part := func(name string) string { s, _ := refusal[name].(string); return shownText(s) }
	return sentences(func(say func(string, ...any) string) string {
		switch part("by") {
		case "rule":
			text := say(i18n.Mark("Not run: the rule %s in %s denies it. /permissions has the rules."), part("rule"), part("source"))
			if from := part("from"); from != "" {
				text = say(i18n.Mark("Not run: the rule %s denies it. Where it is from, in its own words: %s"), part("rule"), from)
			} else if part("source") == "" {
				text = say(i18n.Mark("Not run: the rule %s denies it. /permissions has the rules."), part("rule"))
			}
			if path := part("path"); path != "" { // the rule can be a pattern
				text += " " + say(i18n.Mark("It is about %s."), path)
			}
			return text
		case "hook":
			if file := part("path"); file != "" {
				return say(i18n.Mark("Not run: a hook refused it for the file %s. Its reason: %s"), file, part("reason"))
			}
			return say(i18n.Mark("Not run: a hook refused it. Its reason: %s"), part("reason"))
		case "auto_mode":
			text := say(i18n.Mark("Blocked by auto mode: it could be destructive or reach outside the project."))
			if why := part("reason"); why != "" {
				text = say(i18n.Mark("Blocked by auto mode after a model checked it: %s"), why)
			}
			writes, known := writesWords(refusal["writes"], say)
			if !known {
				return ""
			}
			if writes != "" {
				text += " " + say(i18n.Mark("It would write to %s."), writes)
			}
			return text + " " + say(i18n.Mark("/permissions can allow it."))
		case "auto_mode_unchecked":
			text := say(i18n.Mark("Not run: auto mode could not check it: %s"), part("reason"))
			if approval := part("approval"); approval != "" {
				text += "\n" + say(i18n.Mark("It needed your permission. In its own words: %s"), approval)
			}
			return text
		case "outside":
			return say(i18n.Mark("Not run: %s is outside the working folders, and the setting %s keeps OnlyBash in them. /add-dir adds one."), part("path"), part("setting"))
		case "plan_mode":
			return say(i18n.Mark("Not changed: plan mode is on."))
		}
		return ""
	})
}

// writesWords is the list of the files that a command would write, each with
// why it may not, and whether every code is known: a reason is not left out.
func writesWords(writes any, say func(string, ...any) string) (string, bool) {
	list, _ := writes.([]any)
	var out []string
	for _, w := range list {
		w, _ := w.(map[string]any)
		files, _ := w["files"].(string)
		files, why := shownText(files), ""
		switch w["why"] {
		case "outside":
			why = say(writesWhy[0])
		case "protected":
			why = say(writesWhy[1])
		case "mode":
			why = say(writesWhy[2])
		case "folder_unknown":
			why = say(writesWhy[3])
		case "name_unknown":
			files = say(writesUnknown)
		default:
			return "", false
		}
		if why != "" {
			files += " (" + why + ")"
		}
		if files != "" {
			out = append(out, files)
		}
	}
	return strings.Join(out, i18n.T(" and ")), true
}

// failureWords says why a turn failed, from the codes of its task.failed. The
// daemon's own words follow where they say more, marked as such.
func failureWords(ev *core.Event, msg string) string {
	code := func(name string) string { s, _ := ev.Data[name].(string); return s }
	if limit, _ := ev.Data["limit"].(map[string]any); limit != nil {
		if text := limitWords(limit); text != "" {
			return text
		}
		return msg
	}
	text := sentences(func(say func(string, ...any) string) string {
		switch code("reason") {
		case "prompt_too_long":
			return say(i18n.Mark("The conversation is too long for the model. /compact shortens it, /clear starts a new one."))
		case "api_error", "turn_setup_failed":
		default:
			return ""
		}
		if failure := code("failure"); code("partial_output") != "" && (failure == "server_error" || failure == "connection_failed") {
			return say(i18n.Mark("The provider's answer broke off.")) + " " + say(i18n.Mark("The answer above may be incomplete: send “continue” to go on."))
		}
		switch code("failure") {
		case "rate_limit":
			if ends, err := time.Parse(time.RFC3339, code("retry_at")); err == nil {
				return say(i18n.Mark("The provider's rate limit is reached. It ends at %s."), i18n.DayClock(ends.Local()))
			}
			return say(i18n.Mark("The provider's rate limit is reached. Wait a little, or choose another model with /model."))
		case "server_error":
			return say(i18n.Mark("The provider has a fault or is overloaded. Send your message again, or choose another model with /model."))
		case "connection_failed":
			return say(i18n.Mark("The provider cannot be reached. Check your network, then send your message again."))
		case "authentication_failed":
			return say(i18n.Mark("The provider did not accept the sign-in or the key."))
		case "billing_error":
			return say(i18n.Mark("The provider refused for a reason of payment, such as credit that is used up."))
		case "model_not_found":
			return say(i18n.Mark("The provider does not have this model, or not for you. /model shows the others."))
		}
		return ""
	})
	said := sentences(func(say func(string, ...any) string) string { return say(i18n.Mark("In its own words: %s"), msg) })
	if text == "" || said == "" {
		return msg
	}
	return text + "\n" + said
}

func limitWords(limit map[string]any) string {
	used, spent := limit["used"].(float64)
	most, capped := limit["max"].(float64)
	if kind := limit["kind"]; !capped || !spent && (kind == "cost" || kind == "tokens") {
		return ""
	}
	return sentences(func(say func(string, ...any) string) string {
		again := " " + say(i18n.Mark("“continue” starts a turn with the whole limit."))
		switch limit["kind"] {
		case "cost":
			if limit["session"] == true {
				return say(i18n.Mark("This conversation cost %s of its %s (setting defaultSessionBudgetUsd). To go on, raise it with “onlybash config set defaultSessionBudgetUsd AMOUNT”, or start a new conversation."),
					i18n.Dollars(used, 4), limitDollars(most))
			}
			return say(i18n.Mark("This turn cost %s, with its subagents, of its %s (--max-budget-usd, or the max_budget of the agent or task)."), i18n.Dollars(used, 4), limitDollars(most)) + again
		case "tokens":
			return say(i18n.Mark("This turn used %s of its %s tokens."), i18n.Number(used, 0), i18n.Number(most, 0)) + again
		case "time":
			return say(i18n.Mark("This turn reached its time limit of %s."), shortDuration(time.Duration(most)*time.Second)) + again
		case "turns":
			return say(i18n.Mark("This turn reached its limit of %s model requests."), i18n.Number(most, 0)) + again
		}
		return ""
	})
}

// limitDollars is an amount that a person set: in cents, unless it has parts
// of one, as runtime.LimitText.
func limitDollars(usd float64) string {
	if digits := i18n.Number(usd, 4); !strings.HasSuffix(digits, "00") {
		return i18n.Dollars(usd, 4)
	}
	return i18n.Dollars(usd, 2)
}
