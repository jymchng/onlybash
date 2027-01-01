package model

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// EffortLevels are the reasoning effort levels, lowest first.
var EffortLevels = []string{"low", "medium", "high", "xhigh", "max"}

// TakenEffort is the level sent when want is asked of a model: want, or the
// nearest level below it that the model takes ("" for none). efforts are the
// provider's reasoning.efforts: set, it takes those besides low, medium and
// high; set but empty, it takes none; not set, nothing is known of it, and
// want is tried as it is (withoutRefusedEffort). A level of one's own goes to
// every model that takes one, unless efforts are set and do not have it.
func TakenEffort(wire Wire, efforts []string, id, want string) string {
	taken := takenEfforts(wire, efforts, id)
	if want == "" || len(taken) == 0 {
		return ""
	}
	if !KnownEffort(want) {
		if wire != WireAnthropic && efforts != nil && !slices.Contains(efforts, want) {
			return ""
		}
		return want
	}
	for i := slices.Index(EffortLevels, want); i >= 0; i-- {
		if slices.Contains(taken, EffortLevels[i]) {
			return EffortLevels[i]
		}
	}
	return ""
}

func takenEfforts(wire Wire, efforts []string, id string) []string {
	switch {
	case (ReasoningConfig{Efforts: efforts}).never():
		return nil
	case wire == WireAnthropic:
		return claudeEfforts(id)
	case efforts != nil:
		return append(slices.Clone(efforts), EffortLevels[:3]...)
	}
	return EffortLevels
}

// claudeEfforts are the levels a model of the Anthropic API takes. Sending
// one to a Claude that takes none is an error there; a model this does not
// know takes all.
func claudeEfforts(id string) []string {
	family, version := ClaudeVersion(id)
	switch {
	case family == "" && oldClaude.MatchString(id):
		return nil
	case family == "" || family == "fable", family == "haiku" && version >= 505,
		family == "opus" && version >= 407, family == "sonnet" && version >= 500:
		return EffortLevels
	case family != "haiku" && version == 406:
		return []string{"low", "medium", "high", "max"}
	case family == "opus" && version == 405:
		return EffortLevels[:3]
	}
	return nil
}

// ClaudeThinkingStops reports whether a Claude model takes a request with its
// thinking turned off. From 5.5 on, and in the Fable family, none does.
func ClaudeThinkingStops(id string) bool {
	family, version := ClaudeVersion(id)
	return family != "" && family != "fable" && version < 505
}

// claudeThinks reports whether a Claude model thinks when a request says
// nothing about it, and leaves the text of it out. For the others the same
// words would turn thinking on, and that costs.
func claudeThinks(id string) bool {
	family, version := ClaudeVersion(id)
	return family == "fable" || family == "haiku" && version >= 505 || (family == "opus" || family == "sonnet") && version >= 500
}

var (
	claudeName = lazyregexp.New(`(?i)claude-(opus|sonnet|haiku|fable)-(\d{1,2})(?:[-.](\d{1,2}))?(?:\D|$)`)
	oldClaude  = lazyregexp.New(`(?i)claude-(\d|instant|v\d)`)
	nameSuffix = lazyregexp.New(`(?i)(-\d{8})?(\[1m\])?$`)
)

// AliasFamily is the Claude family that a model's alias stands for, "" for a
// model's own name. plan is about opusplan, which is another model in plan mode.
func AliasFamily(name string, plan bool) string {
	switch name = strings.ToLower(name); name {
	case "opus", "sonnet", "haiku", "fable":
		return name
	case "best":
		return "opus"
	case PlanAlias:
		if plan {
			return "opus"
		}
		return "sonnet"
	}
	return ""
}

// PlanAlias is the alias for opus in plan mode and sonnet in every other.
const PlanAlias = "opusplan"

// ClaudeVersion is the family of a Claude model and its version as major*100
// + minor (opus, 406 for claude-opus-4-6), or "" for any other model.
func ClaudeVersion(id string) (family string, version int) {
	m := claudeName.FindStringSubmatch(id)
	if m == nil {
		return "", 0
	}
	major, _ := strconv.Atoi(m[2])
	minor, _ := strconv.Atoi(m[3])
	return strings.ToLower(m[1]), major*100 + minor
}

// CanonicalName is the name a model's own settings are kept under, the same
// for every spelling of one Claude model: with a date, [1m], or a provider's
// prefix.
func CanonicalName(id string) string {
	if family, v := ClaudeVersion(id); family != "" {
		name := "claude-" + family + "-" + strconv.Itoa(v/100)
		if v%100 > 0 {
			name += "-" + strconv.Itoa(v%100)
		}
		return name
	}
	return nameSuffix.ReplaceAllString(strings.TrimSpace(id), "")
}

// noEffort are the endpoints and models that refused a request for its effort
// field (card #321), otherEffort what those run at that refused only the level.
var (
	noEffort    Lessons[bool]
	otherEffort Lessons[EffortRefusal]
)

var (
	// effortNamed are the words a refusal of the effort uses. The request's own
	// text may say "effort", so that word alone does not count.
	effortNamed = lazyregexp.New(`(?i)output_config|reasoning_effort|reasoning\.effort|reasoningeffort|effort parameter|(?:invalid|unsupported|unknown|unrecogni[sz]ed|unexpected|supports?|accepts?|takes?)(?: value for)?(?: the| an?)? (?:reasoning effort|effort level)|reasoning effort (?:is |level )?(?:invalid|unsupported|unknown|not |must |should )`)
	// valueRefused is a value that a refusal quotes; it may be any field's.
	valueRefused = lazyregexp.New("(?i)\\b(?:unsupported|invalid) value: ['\"`\u2018\u201c]([^'\"`\u2019\u201d]{1,64})['\"`\u2019\u201d]")
	// contentParam is the conversation itself, which can say anything.
	contentParam = lazyregexp.New(`(?i)^(?:messages|input|instructions|system|tools|contents)\b`)
)

// refusesEffort reports whether a refusal of a request at level is about the
// effort: by the parameter it names, by its words, or, when it names no
// parameter, by quoting just that level as the wrong value.
func (f errorField) refusesEffort(level string) bool {
	param := strings.ToLower(f.param)
	switch {
	case strings.Contains(param, "effort") || strings.HasPrefix(param, "output_config"):
		return true
	case contentParam.MatchString(param):
		return false
	case effortNamed.MatchString(f.says):
		return true
	}
	m := valueRefused.FindStringSubmatch(f.says)
	return param == "" && level != "" && m != nil && m[1] == level
}

// maybeEffort is refusesEffort where the level that was sent is not known.
func (f errorField) maybeEffort() bool {
	m := valueRefused.FindStringSubmatch(f.says)
	return f.refusesEffort("") || m != nil && f.code != "model_not_found" && f.refusesEffort(m[1])
}

var (
	// levelRefused is a refusal that says which values there are, or that the
	// value is wrong; fieldRefused one that does not know the field.
	levelRefused = lazyregexp.New(`(?i)(?:supported|allowed|valid|accepted|possible) (?:values?|levels?|efforts?)(?: are| is)?|(?:must|should) be|one of|\b(?:unsupported|invalid|unknown|unexpected) (?:value|reasoning effort|effort)`)
	fieldRefused = lazyregexp.New(`(?i)(?:unsupported|unknown|unrecogni[sz]ed|unexpected|extra|additional) (?:request )?(?:parameters?|arguments?|fields?|names?|keys?|inputs?|propert(?:y|ies))|(?:support|take|accept)s? (?:the |an? )?(?:parameter )?[\w.'"\x60]*effort[\w.'"\x60]*(?: parameter|[.,]|\s*$)|is unknown`)
	// valuesFollow begins a list of what there is; listed is that list.
	valuesFollow = lazyregexp.New(`(?i)\b(?:supported|allowed|valid|accepted|possible) (?:values?|levels?|efforts?)\b|\b(?:must|should) be\b|\bone of\b`)
	listed       = lazyregexp.New("^[\\s\\[({]*(?:['\"`\u2018\u201c][A-Za-z0-9._-]{1,64}['\"`\u2019\u201d]|[A-Za-z0-9_]+(?:[.-][A-Za-z0-9_]+)*)(?:(?:\\s*[,|/]\\s*(?:(?:and|or) )?|\\s+(?:and|or)\\s+)(?:['\"`\u2018\u201c][A-Za-z0-9._-]{1,64}['\"`\u2019\u201d]|[A-Za-z0-9_]+(?:[.-][A-Za-z0-9_]+)*))*")
	listWord     = lazyregexp.New("(?:['\"`\u2018\u201c][A-Za-z0-9._-]{1,64}['\"`\u2019\u201d]|[A-Za-z0-9_]+(?:[.-][A-Za-z0-9_]+)*)") // one of listed, in quotes or without
	lastAre      = lazyregexp.New(`(?i)\b(?:are|is)\b:?|:|\bone of\b`)
	plainWord    = lazyregexp.New(`[A-Za-z0-9_]+(?:[.-][A-Za-z0-9_]+)*`)
	sentenceEnd  = lazyregexp.New(`[.;](?:\s|$)|[\n}]`)
)

// levelsNamed are the levels that a refusal of level says there are: the list
// after its last "are", ":" or "one of". Without quotes only the known ones
// count, and what stands anywhere else is none: it names the model too.
func levelsNamed(text, level string) (names []string) {
	from := valuesFollow.FindAllStringIndex(text, -1)
	if from == nil {
		return nil
	}
	text = text[from[len(from)-1][1]:]
	if end := sentenceEnd.FindStringIndex(text); end != nil {
		text = text[:end[0]]
	}
	if at := lastAre.FindAllStringIndex(text, -1); at != nil {
		text = text[at[len(at)-1][1]:]
	}
	for _, w := range listWord.FindAllString(listed.FindString(text), -1) {
		plain := strings.Trim(w, "'\"`\u2018\u2019\u201c\u201d")
		if plain == w {
			if plain = strings.ToLower(w); !KnownEffort(plain) {
				continue
			}
		}
		if plain != level && !slices.Contains(names, plain) && len(names) < 12 {
			names = append(names, plain)
		}
	}
	return names
}

// lowerThan is the level to try after a refusal of level: the highest one below
// it that the model takes and, if the refusal names any, that it names. A
// level of one's own is below or above none.
func lowerThan(level string, taken, named []string) string {
	for i := slices.Index(EffortLevels, level) - 1; i >= 0; i-- {
		if l := EffortLevels[i]; slices.Contains(taken, l) && (len(named) == 0 || slices.Contains(named, l)) {
			return l
		}
	}
	return ""
}

// withoutRefusedEffort runs call with req. When the server refuses the request
// because of the level, the next lower one is tried, and never a higher; when
// it does not take the field, or no level is left, the request goes without.
// The response says so (EffortRefused), also when an earlier refusal did it.
func withoutRefusedEffort(ctx context.Context, cfg ProviderConfig, req Request, call func(Request) (*Response, error)) (*Response, error) {
	name := firstNonEmpty(req.Model, cfg.Model)
	asked := TakenEffort(cfg.wire(), cfg.Reasoning.Efforts, name, req.Effort)
	if req.Effort = asked; asked == "" {
		return call(req)
	}
	place := cfg.Name + "\x00" + cfg.BaseURL + "\x00" + name
	out := EffortRefusal{Provider: cfg.displayName(), Model: name, Effort: asked}
	if _, refused := noEffort.Of(ctx, place); refused {
		req.Effort = ""
	} else if known, ok := otherEffort.Of(ctx, place+"\x00"+asked); ok {
		out, req.Effort = known, known.Used
	}
	var refused []string // levels, in this call
	field := false
	for {
		resp, err := call(req)
		about := errors.Is(err, ErrInvalidRequest) && fieldOf(err).refusesEffort(req.Effort)
		if field && (err == nil || errors.Is(err, ErrInvalidRequest) && !about) {
			noEffort.Learn(ctx, place, true, nil) // model.effort_off tells of it
		}
		if err == nil && req.Effort != asked {
			out.Used = req.Effort
			for _, l := range refused {
				one := out
				one.Effort = l
				otherEffort.Learn(ctx, place+"\x00"+l, one, nil)
			}
			resp.EffortRefused = &out
		}
		if !about || req.Effort == "" {
			return resp, err
		}
		said, level := fieldOf(err), req.Effort
		text := said.says
		if !levelRefused.MatchString(text) && !fieldRefused.MatchString(text) {
			text += ". " + strings.ReplaceAll(said.code, "_", " ") // unsupported_value, unknown_parameter
		}
		names := levelsNamed(text, level)
		switch {
		case !levelRefused.MatchString(text) && (fieldRefused.MatchString(text) || !KnownEffort(level) || slices.Index(EffortLevels, level) < 3 && !namesLevel(text, level)):
			// The field, or nothing that says that another level would do.
			field = KnownEffort(level) || fieldRefused.MatchString(text)
			out.Level, out.Takes, refused = !field, nil, nil
			req.Effort = ""
			if !field {
				refused = []string{level}
			}
		default:
			out.Level, out.Takes = true, names
			if refused == nil && level != asked { // what it was known to take is refused by now
				refused = append(refused, asked)
			}
			refused = append(refused, level)
			req.Effort = lowerThan(level, takenEfforts(cfg.wire(), cfg.Reasoning.Efforts, name), names)
		}
	}
}

// namesLevel reports whether a refusal has the level as a word of its own.
func namesLevel(text, level string) bool {
	return slices.Contains(plainWord.FindAllString(strings.ToLower(text), -1), strings.ToLower(level))
}
