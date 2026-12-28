package model

// Stop reasons of an answer that the provider ended before its end.
const (
	StopFilter  = "content_filter" // OpenAI's word: its filter stopped the output
	StopRefusal = "refusal"        // Anthropic's: the model may not answer
)

// CutShort is the error for an answer without tool calls that stopped for one
// of these reasons or at the output limit; nil for one that ended by itself.
// more says that there is text to go on from.
func CutShort(stop string, more bool) error {
	p := &Problem{failure: "max_output_tokens"}
	switch stop {
	case StopMaxTokens:
		p.What = "The answer reached the output limit and was cut off there"
		p.Do = "Ask for smaller pieces, or raise the limit: onlybash config set maxOutputTokens NUMBER"
		if more {
			p.Do = "Send “continue” for the rest, ask for smaller pieces, or raise the limit: onlybash config set maxOutputTokens NUMBER"
		}
	case StopFilter:
		p.What, p.failure = "The provider's content filter stopped the answer", "invalid_request"
		p.Do = "Say it in other words, or go back to before the message with /rewind"
	case StopRefusal:
		p.What, p.failure = "The model declined to answer: the provider's safety rules stopped it", "invalid_request"
		p.Do = "Say it in other words, or go back to before the message with /rewind"
	default:
		return nil
	}
	return p
}
