package model

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// A provider may know levels that EffortLevels does not have ("minimal",
// "turbo"). A person can ask for one by its name, which is sent word for word
// (card #539). It has no rank: nothing says whether it is above or below
// another, so a limit never lets it through (config.CappedEffort).

// EffortForms says what a level can be, for messages.
const EffortForms = "low, medium, high, xhigh, max or a level of your provider's own, one word"

var (
	effortWord = lazyregexp.New(`^[A-Za-z0-9._][A-Za-z0-9._-]{0,63}$`)
	// notEfforts mean something else where a level is read.
	notEfforts = []string{"auto", "default", "reset", "unset", "status", "ultracode", "on", "off"}
)

// KnownEffort reports whether level is one of EffortLevels, which have a rank.
func KnownEffort(level string) bool { return slices.Contains(EffortLevels, level) }

// ReadEffort reads a level that a person or a file names: one of EffortLevels
// in any case, or a level of one's own as it is written. For a slip next to a
// known level ("hihg") level is "" and meant is that one; for what can be no
// level both are "".
func ReadEffort(word string) (level, meant string) {
	word = strings.TrimSpace(word)
	lower := strings.ToLower(word)
	switch {
	case KnownEffort(lower):
		return lower, ""
	case slices.Contains(notEfforts, lower) || !effortWord.MatchString(word):
		return "", ""
	}
	return slipOf(word)
}

// slipOf tells a level from one mistyped: with a stroke in it (x-high), its
// beginning, or one letter wrong, missing, too many or in the place of the
// next one. A digit is no slip.
func slipOf(word string) (level, meant string) {
	plain := strings.NewReplacer("-", "", "_", "", ".", "").Replace(strings.ToLower(word))
	if KnownEffort(plain) {
		return "", plain
	}
	for _, l := range EffortLevels {
		if !strings.ContainsAny(word, "0123456789") && (len(plain) > 1 && strings.HasPrefix(l, plain) || oneSlip(plain, l)) {
			return "", l
		}
	}
	return word, ""
}

func oneSlip(a, b string) bool {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	x, y := a[i:], b[i:]
	switch {
	case x == y:
		return true
	case len(x) == len(y):
		return x[1:] == y[1:] || len(x) > 1 && x[0] == y[1] && x[1] == y[0] && x[2:] == y[2:]
	case len(x) == len(y)+1:
		return x[1:] == y
	}
	return len(y) == len(x)+1 && y[1:] == x
}

// EffortProblem says why ReadEffort took no level from word.
func EffortProblem(word string) string {
	if _, meant := ReadEffort(word); meant != "" {
		return "did you mean " + meant + "? It is " + EffortForms
	}
	return "it is " + EffortForms
}
