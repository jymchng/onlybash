package model

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
)

// refusalOf is the error of a refused request, as a provider's client has it.
func refusalOf(status int, msg string) error {
	raw, _ := json.Marshal(map[string]any{"error": map[string]any{"message": msg}})
	return statusProblem(ProviderConfig{Name: "p"}, "m", "https://p.example/v1", status, raw)
}

// The words of refusals as the providers' documentation, forums and issue
// lists have them (docs/providers.md, "What refusals teach"), and what a
// request for 128,000 tokens may ask for after them.
var outputRefusals = []struct {
	who    string
	status int
	says   string
	want   OutputLimit // zero: nothing is read from it
}{
	{"Anthropic", 400, "max_tokens: 128000 > 64000, which is the maximum allowed number of output tokens for claude-sonnet-4-20250514", OutputLimit{64000, LessonOutput}},
	{"Anthropic, context", 400, "input length and `max_tokens` exceed context limit: 100240 + 128000 > 200000, decrease input length or `max_tokens` and try again", OutputLimit{99760, ""}},
	{"Anthropic, context full", 400, "input length and `max_tokens` exceed context limit: 199500 + 128000 > 200000, decrease input length or `max_tokens` and try again", OutputLimit{}},
	{"Anthropic, thinking", 400, "`max_tokens` must be greater than `thinking.budget_tokens`. Please consult our documentation at https://docs.claude.com/en/docs/build-with-claude/extended-thinking#max-tokens-and-context-window-size", OutputLimit{}},
	{"Anthropic, rate", 429, "This request would exceed your organization's rate limit of 8,000 output tokens per minute.", OutputLimit{}},
	{"a gateway in front of it", 400, "This request would exceed your organization's rate limit of 8,000 output tokens per minute.", OutputLimit{}},
	{"OpenAI, Azure", 400, "max_tokens is too large: 128000. This model supports at most 16384 completion tokens, whereas you provided 128000.", OutputLimit{16384, LessonOutput}},
	{"OpenAI, name of the field", 400, "Unsupported parameter: 'max_tokens' is not supported with this model. Use 'max_completion_tokens' instead.", OutputLimit{}},
	{"OpenAI, context", 400, "This model's maximum context length is 128000 tokens. However, you requested 129014 tokens (1014 in the messages, 128000 in the completion). Please reduce the length of the messages or completion.", OutputLimit{126986, ""}},
	{"no number", 400, "max_tokens is too large", OutputLimit{}},
	{"OpenRouter", 400, "This endpoint's maximum context length is 131072 tokens. However, you requested about 133500 tokens (4000 of text input, 1500 of tool input, 128000 in the output). Please reduce the length of either one, or use the \"middle-out\" transform to compress your prompt automatically.", OutputLimit{125572, ""}},
	{"OpenRouter, credit", 402, "This request requires more credits, or fewer max_tokens. You requested up to 128000 tokens, but can only afford 5123. To increase, visit https://openrouter.ai/settings/credits and upgrade to a paid account", OutputLimit{5123, LessonCredit}},
	{"OpenRouter, no credit", 402, "This request requires more credits, or fewer max_tokens. You requested up to 128000 tokens, but can only afford 300.", OutputLimit{}},
	{"Bedrock", 400, "The maximum tokens you requested exceeds the model limit of 8192. Try again with a maximum tokens value that is lower than 8192.", OutputLimit{8192, LessonOutput}},
	{"Bedrock, rate", 429, "Too many tokens, please wait before trying again.", OutputLimit{}},
	{"Vertex", 400, "Unable to submit request because it has a maxOutputTokens value of 128000 but the supported range is from 1 (inclusive) to 65537 (exclusive). Update the value and try again.", OutputLimit{65536, LessonOutput}},
	{"Vertex, context", 400, "The input token count (1200000) exceeds the maximum number of tokens allowed (1048576).", OutputLimit{}},
	{"Groq", 400, "`max_completion_tokens` must be less than or equal to `32,768`, the maximum value for `max_completion_tokens` is less than the `context_window` for this model", OutputLimit{32768, LessonOutput}},
	{"Groq, a number in the name", 400, "`max_tokens` must be less than or equal to `8192`, the maximum value for mixtral-8x7b-32768", OutputLimit{8192, LessonOutput}},
	{"Groq, tokens per minute", 413, "Request too large for model `llama-3.3-70b-versatile` in organization `org_01` service tier `on_demand` on tokens per minute (TPM): Limit 12000, Requested 140000, please reduce your message size and try again.", OutputLimit{}},
	{"DeepSeek", 400, "Invalid max_tokens value, the valid range of max_tokens is [1, 8192]", OutputLimit{8192, LessonOutput}},
	{"vLLM", 400, "'max_tokens' or 'max_completion_tokens' is too large: 128000. This model's maximum context length is 32768 tokens and your request has 1500 input tokens (128000 > 32768 - 1500).", OutputLimit{31268, ""}},
	{"vLLM, newer", 400, "You passed 1500 input tokens and requested 128000 output tokens. However, the model's context length is only 32768 tokens, resulting in a maximum input length of 0 tokens. Please reduce the length of the input prompt.", OutputLimit{31268, ""}},
	{"vLLM, too long", 400, "This model's maximum context length is 32768 tokens. However, you requested 160500 tokens (32500 in the messages, 128000 in the completion). Please reduce the length of the messages or completion.", OutputLimit{}},
	{"LiteLLM", 400, "litellm.BadRequestError: OpenAIException - max_tokens is too large: 128000. This model supports at most 16384 completion tokens, whereas you provided 128000.. Received Model Group=gpt-4o\nAvailable Model Group Fallbacks=None", OutputLimit{16384, LessonOutput}},
	{"Ollama", 400, "the input length exceeds the context length", OutputLimit{}},
	{"unknown words", 400, "max_tokens exceeds the maximum: 32000", OutputLimit{32000, LessonOutput}},
	{"unknown words, two numbers", 400, "max_tokens exceeds the maximum (32000) of the plan 4000", OutputLimit{}},
	{"unknown words, only a name", 400, "max_tokens is over the maximum of qwen-32000", OutputLimit{}},
	{"unknown words, a server's own failure", 500, "max_tokens exceeds the maximum: 32000", OutputLimit{}},
}

func TestOutputLimitFrom(t *testing.T) {
	t.Parallel()
	for _, c := range outputRefusals {
		got, ok := OutputLimitFrom(refusalOf(c.status, c.says), 128000)
		if ok != (c.want.Tokens > 0) || ok && got != c.want {
			t.Errorf("%s: %+v %v, want %+v", c.who, got, ok, c.want)
		}
	}
	for _, err := range []error{nil, errors.New("rate limited: retry in 30s"), errors.New("x refused the request (HTTP 400). x says: max_tokens is too large")} {
		if got, ok := OutputLimitFrom(err, 128000); ok {
			t.Errorf("%v: %+v", err, got)
		}
	}
}

// The table in the documentation has every provider of the examples.
func TestRefusalsAreDocumented(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../docs/providers.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(raw), "## What refusals teach")
	for _, who := range []string{"Anthropic", "OpenAI", "Azure", "OpenRouter", "Bedrock", "Vertex", "Groq", "DeepSeek", "vLLM", "LiteLLM", "Ollama", "llama.cpp"} {
		if !strings.Contains(table, who) {
			t.Errorf("no %s", who)
		}
	}
}

// Which refusals say that a model takes no pictures, and which only that one
// was not good.
func TestBlindOrBadPicture(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		status int
		says   string
		blind  bool
	}{
		{400, "This model does not support image input", true},
		{400, "This model does not support images.", true},
		{400, "This model doesn't support the image content block that you provided. Refer to the Converse API documentation", true},       // Bedrock
		{404, "No endpoints found that support image input", true},                                                                         // OpenRouter
		{400, "Invalid content type. image_url is only supported by certain models.", true},                                                // OpenAI
		{400, "Image input is not enabled for this model", true},                                                                           // Mistral
		{400, "deepseek-r1 is not a multimodal model", true},                                                                               // vLLM
		{400, "At most 0 image(s) may be provided in one request.", true},                                                                  // vLLM
		{400, "Failed to deserialize the JSON body into the target type: messages[0]: unknown variant `image_url`, expected `text`", true}, // DeepSeek
		{400, "this model is missing data required for image input", true},                                                                 // Ollama
		{400, "You uploaded an unsupported image. Please make sure your image has of one the following formats: ['png', 'jpeg', 'gif', 'webp'].", false},
		{400, "messages.0.content.1.image.source.base64: The image was specified using the image/png media type, but the image appears to be a image/jpeg image", false},
		{400, "messages.2.content.0.tool_result.content.0.image.source.base64.media_type: Input should be 'image/jpeg', 'image/png', 'image/gif' or 'image/webp'", false},
		{400, "messages.0.content.0.image.source.base64.data: At least one of the image dimensions exceed max allowed size: 8000 pixels", false},
		{400, "Unable to download the file. Please verify the URL and try again. (image)", false},
		{400, "Image format image/bmp is not supported", false},
		{400, "This model does not support images larger than 5 MB", false},
		{400, "This model does not support images in tool results", false},
		{400, "At most 1 image(s) may be provided in one request.", false},
	} {
		refused, blind := imageRefusal(refusalOf(c.status, c.says))
		if refused != true || blind != c.blind {
			t.Errorf("%q: refused %v, takes none %v, want %v", c.says, refused, blind, c.blind)
		}
	}
	if refused, _ := imageRefusal(refusalOf(http.StatusBadRequest, "bad tool name")); refused {
		t.Error("nothing about a picture")
	}
}
