package model

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// OutputLimit is what a refusal says about how many tokens a reply may have.
type OutputLimit struct {
	Tokens int
	// Kind says whose limit it is: LessonOutput, the model's, which the next
	// request meets too; LessonCredit, what the account can still pay; or ""
	// for what the context has left beside this prompt.
	Kind string
}

const (
	leastOutput = 256  // a smaller number is not a model's limit
	leastRoom   = 1024 // with less room than this a shorter conversation helps, not a shorter reply
)

var (
	// "max_tokens" and its other names: an error without one is not about the
	// length of the reply.
	capKeywords = lazyregexp.New(`(?i)max_?(completion_?|output_?)?tokens|maximum tokens|(output|completion) tokens|in the (completion|output)\b`)
	// A limit of the rate, and one that asks for more, not less.
	capOther = lazyregexp.New(`(?i)rate.?limit|per[ _-](minute|hour|day|month)|\b[tr]p[mdh]\b|quota|greater than|at least|more than|larger than .?budget|budget_tokens`)
	// OpenRouter: "You requested up to 64000 tokens, but can only afford 5123."
	capCredit = lazyregexp.New(`(?i)can only afford (\d[\d,_]*)`)
	// Anthropic: "input length and `max_tokens` exceed context limit: 188240 + 21333 > 200000".
	roomSum = lazyregexp.New(`(\d[\d,_]*) \+ (\d[\d,_]*) > (\d[\d,_]*)`)
	// vLLM: "… your request has 1500 input tokens (128000 > 32768 - 1500)".
	roomRest = lazyregexp.New(`\((\d[\d,_]*) > (\d[\d,_]*) - (\d[\d,_]*)\)`)
	// OpenAI, OpenRouter, vLLM, LiteLLM: "maximum context length is 8192 tokens.
	// However, you requested [about] 9014 tokens (1014 in the messages, 8000 in
	// the completion)".
	roomAsked = lazyregexp.New(`(?is)maximum context length is (\d[\d,_]*) tokens.*requested (?:about )?(\d[\d,_]*) tokens \([^)]*in the (?:completion|output)`)
	// vLLM: "You passed 100 input tokens and requested 128000 output tokens.
	// However, the model's context length is only 32768 tokens".
	roomPassed = lazyregexp.New(`(?is)passed (\d[\d,_]*) input tokens and requested \d[\d,_]* output tokens.*context length is only (\d[\d,_]*) tokens`)
	// The model's own limit, in the words of Anthropic, OpenAI and Azure, Groq,
	// DeepSeek and Bedrock.
	capLimits = []*lazyregexp.Regexp{
		lazyregexp.New("(?i)max_tokens`?: `?\\d[\\d,_]*`? > `?(\\d[\\d,_]*)"),
		lazyregexp.New("(?i)at most `?(\\d[\\d,_]*)`? (?:completion |output )?tokens"),
		lazyregexp.New("(?i)(?:less than or equal to|lower than or equal to|must be <=|cannot exceed|must not exceed|model limit of) `?(\\d[\\d,_]*)"),
		lazyregexp.New(`(?i)range(?: of \w+)? is \[\d+, ?(\d[\d,_]*)\]`),
	}
	// Google: "the supported range is from 1 (inclusive) to 65537 (exclusive)".
	capExclusive = lazyregexp.New(`(?i)to (\d[\d,_]*) \(exclusive\)`)
	capWords     = lazyregexp.New(`(?i)exceed|at most|maximum|limit|less than|up to|too large|too high|range|<=`)
	// A number that stands alone: not a part of a model's name, a date or an id.
	capNumber = lazyregexp.New("[^\\s\"'`(){}\\[\\]=<>|]+")
	capStatus = lazyregexp.New(`(?i)\b(HTTP|status|status code|error code):? \d{3}\b`)
)

func capInt(s string) int {
	n, err := strconv.Atoi(strings.NewReplacer(",", "", "_", "").Replace(s))
	if err != nil {
		return 0
	}
	return n
}

// OutputLimitFrom reads from a refusal of a request for replies of up to
// requested tokens how long they may be instead. It is less than requested. A
// refusal that says it in no known way counts only when it names a single
// number that can be meant.
func OutputLimitFrom(err error, requested int) (limit OutputLimit, ok bool) {
	if err == nil || requested <= 0 || errors.Is(err, ErrRateLimited) || errors.Is(err, ErrUnavailable) {
		return limit, false
	}
	msg := err.Error()
	if p := (*Problem)(nil); errors.As(err, &p) && p.Says != "" {
		msg = p.Says // without our own words, and the status in them
	}
	msg = capStatus.ReplaceAllString(msg, "")
	is := func(kind string, n, least int) (OutputLimit, bool) {
		return OutputLimit{n, kind}, n >= least && n < requested
	}
	if m := capCredit.FindStringSubmatch(msg); m != nil {
		return is(LessonCredit, capInt(m[1]), leastRoom)
	}
	if m := roomSum.FindStringSubmatch(msg); m != nil {
		return is("", capInt(m[3])-capInt(m[1]), leastRoom)
	}
	if m := roomRest.FindStringSubmatch(msg); m != nil {
		return is("", capInt(m[2])-capInt(m[3]), leastRoom)
	}
	if m := roomAsked.FindStringSubmatch(msg); m != nil {
		prompt := capInt(m[2]) - requested
		if prompt < 0 {
			return limit, false // it counted something else
		}
		return is("", capInt(m[1])-prompt, leastRoom)
	}
	if m := roomPassed.FindStringSubmatch(msg); m != nil {
		return is("", capInt(m[2])-capInt(m[1]), leastRoom)
	}
	if !capKeywords.MatchString(msg) || capOther.MatchString(msg) || isContextOverflow(msg) {
		return limit, false
	}
	for _, r := range capLimits {
		if m := r.FindStringSubmatch(msg); m != nil {
			return is(LessonOutput, capInt(m[1]), leastOutput)
		}
	}
	if m := capExclusive.FindStringSubmatch(msg); m != nil {
		return is(LessonOutput, capInt(m[1])-1, leastOutput)
	}
	if !capWords.MatchString(msg) {
		return limit, false
	}
	var named []int
	for _, w := range capNumber.FindAllString(msg, -1) {
		w = strings.Trim(w, ".,;:!?")
		if strings.Trim(w, "0123456789,_") != "" {
			continue
		}
		if n := capInt(w); n >= leastOutput && n < requested && !slices.Contains(named, n) {
			named = append(named, n)
		}
	}
	if len(named) != 1 {
		return limit, false
	}
	return is(LessonOutput, named[0], leastOutput)
}
