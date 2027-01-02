# Providers, and what their documentation says

`onlybash config providers` lists the built-in providers. This page says what
each was checked against, and where they differ from each other. How to set one
up is in the [configuration guide](config-guide.md); every field is in the
[configuration reference](configuration.md#providers-are-settings).

**None of them was tried with a real account.** The table is what the public
documentation said on the day named. The tests (`TestEveryProviderCarriesATurn`)
let every provider in the table take the same turns against a stand-in that
answers, and refuses, as its documentation says: text, two tool calls at once
and their results, thinking and then a tool, an image, an answer cut off at the
output limit, a refusal, a rate limit, a stream that breaks, and a conversation
begun with another provider and moved over with `/model`.

| Provider | Checked | Pages |
| --- | --- | --- |
| `openai` | 29 December 2026 | developers.openai.com: guides migrate-to-responses, reasoning, function-calling; API reference |
| `xai` | 29 December 2026 | docs.grok.com: REST API reference (inference), model capabilities, regions, debugging |
| `gemini` | 29 December 2026 | aistudio.google.com: OpenAI compatibility. Its page on thought signatures no longer shows this format; it was read on 28 December |
| `mistral` | 29 December 2026 | docs.mistral.ai: chat and models endpoints, reasoning, function calling; the checks in Mistral's own `mistral-common` |
| `deepseek` | 29 December 2026 | api-docs.deepseek.com: first page, thinking mode, chat completion, error codes |
| `groq` | 29 December 2026 | console.groq.com: quickstart, OpenAI compatibility, API reference, reasoning, tool use |
| `openrouter` | 29 December 2026 | openrouter.ai: API overview, parameters, errors, reasoning tokens, tool calling, list of models |
| `together` | 29 December 2026 | docs.together.ai: chat completions, OpenAI compatibility, reasoning |
| `fireworks` | 29 December 2026 | docs.fireworks.ai: quickstart, chat completions, OpenAI compatibility, reasoning |
| `cerebras` | 29 December 2026 | inference-docs.cerebras.ai: quickstart, chat completions, reasoning |
| `moonshot` | 29 December 2026 | platform.kimi.ai: chat API, guides to the thinking models |
| `ollama` | 29 December 2026 | docs.ollama.com: OpenAI compatibility |
| `lmstudio` | 29 December 2026 | lmstudio.ai: OpenAI compatibility |
| `vllm` | 29 December 2026 | docs.vllm.ai: OpenAI-compatible server, tool calling, reasoning outputs |
| `llamacpp` | 29 December 2026 | the server's README at github.com/ggml-org/llama.cpp |
| `opencode` | 29 December 2026 | opencode.ai: Zen, harnesses, list of models |
| `commandcode` | 29 December 2026 | commandcode.ai: provider API |
| `azure`, `foundry` | 28 and 29 December 2026 | learn.microsoft.com: reasoning models, Claude in Foundry; own tests |
| `bedrock`, `vertex` | 28 December 2026 | AWS and Google Cloud documentation; own tests |
| `anthropic` | 29 December 2026 | platform.claude.com: stop reasons, extended thinking; own tests |
| `chatgpt` | - | has no public documentation; own tests |

## OpenAI's two APIs

OpenAI has the older Chat Completions, which nearly every other server speaks
too, and the Responses API. According to its documentation Chat Completions no
longer takes tools together with an effort level from GPT-5.4 on, and with some
newer models no tools at all. OnlyBash always sends tools, so the built-in
`openai` and `xai` use `"api": "responses"`:

- Nothing is stored at the provider (`store: false`). What the model thought
  comes back encrypted, stays in the conversation's file, and goes back with
  the tool results, to the same provider and model only.
- **At another address** (`baseUrl`, `ONLYBASH_BASE_URL`) they use Chat
  Completions, because most gateways have nothing else. If yours has the
  Responses API, say so:

```json
{"providers": {"openai": {"baseUrl": "https://gateway.example/v1", "api": "responses"}}}
```

- `"api": "openai"` goes back to Chat Completions at the provider itself.
- A server that refuses Chat Completions and names `/v1/responses` in its
  answer, as OpenAI and Azure do, is asked there instead. OnlyBash goes
  by this for that provider and model for an hour. With Azure this works at
  the resource's own address with the current API, not with a dated
  `apiVersion` or at a gateway.

## Where Chat Completions differ

"Speaks OpenAI's format" is true of most, up to these differences. OnlyBash
goes by the provider's address, and for a gateway to it by the provider's name.

| Provider | What is different |
| --- | --- |
| `mistral` | The output limit is `max_tokens`. A call's id has exactly nine letters and digits: ids of other providers get one of their own when a conversation moves here. Thinking comes and goes back as parts of the content. |
| `deepseek` | `max_tokens`. With tools, all earlier reasoning must come back; if some is missing, the request goes out with thinking turned off. Two more reasons to stop mean that the server broke off: the request is sent again. |
| `together` | `max_tokens`. `reasoning_content` goes back. Cached tokens may be counted at the top of `usage`. |
| `lmstudio` | `max_tokens`. |
| `groq` | A tool result has no `name`. Its page does not say that reasoning should go back, so none does. |
| `openrouter` | No `name` either: it would be written in front of the result. `reasoning_details` go back unchanged. An error may come with HTTP 200, in the answer or in the middle of the stream, with a number as its code. |
| `moonshot` | `reasoning_content` goes back. A message with tool calls from another provider gets an empty one; the documentation asks for the field and does not say what an old conversation should do. |
| `fireworks`, `cerebras` | `reasoning_content` and `reasoning` go back. |
| `gemini` | A call's signature goes back; see [Google Gemini](configuration.md#providers-are-settings). |
| `opencode` | Its documentation has a new address, `https://opencode.ai/inference`, with a path for each API and one list of models beside them; the older `/zen/v1` is not named any more. |
| `commandcode` | Some models, the Claude models among them, answer only on `/messages`: refused on the one, OnlyBash asks on the other, for this model and for an hour. |
| `vllm` | Takes tools only when started with `--enable-auto-tool-choice` and `--tool-call-parser NAME`. Without them the turn fails, and OnlyBash says so. |

What only its writer can read (encrypted or signed thinking) goes back to the
same provider and model. After `/model` the others get the text and the calls.

## Models without tools

OnlyBash works with tools only. Where the provider's list says that a model
takes none (OpenRouter, Mistral), `/model` marks it "takes no tools" and
`onlybash doctor` reports it. Other lists do not say; there the refusal of the
first message is put in words.

## Addresses and keys

`onlybash config providers` shows the address and the key's variable in use.
Changed on 29 December 2026, because the documentation did:

| Provider | Now | Before |
| --- | --- | --- |
| `xai` | `https://api.grok.com/v1` | `https://api.x.ai/v1` |
| `together` | `https://api.together.ai/v1` | `https://api.together.xyz/v1` |
| `opencode` | `https://opencode.ai/inference/openai/v1` | `https://opencode.ai/zen/v1` |
| `deepseek` | `https://api.deepseek.com` | `https://api.deepseek.com/v1` |
| `commandcode` | also takes the key from `CMD_API_KEY` | only `COMMANDCODE_API_KEY` |

None of the pages says that the old address has ended. To go back to one:

```sh
onlybash config set providers.xai.baseUrl https://api.x.ai/v1
```

No built-in provider is gone.

## What refusals teach

Providers say some things about a model only when they refuse a request. OnlyBash
reads them, sends the request again as it is allowed, and goes by it for **one
hour**; then it tries again, since a reading can be wrong and a server changes. A
yellow line in the conversation says each thing once a day (the event
`model.learned`), and so do the daemon's log and, with `-p` and `run`, stderr.

| Read | From words such as | What follows |
|---|---|---|
| the model's longest reply | Anthropic `max_tokens: 128000 > 64000, which is the maximum allowed number of output tokens` · OpenAI, Azure and LiteLLM `supports at most 16384 completion tokens` · Bedrock `exceeds the model limit of 8192` · Vertex `from 1 (inclusive) to 65537 (exclusive)` · Groq `must be less than or equal to 32768` · DeepSeek `the valid range of max_tokens is [1, 8192]` | no longer replies are asked for, for an hour |
| what the context has left | Anthropic `100240 + 128000 > 200000` · OpenAI, OpenRouter, LiteLLM, vLLM `maximum context length is … you requested …` | this request asks for a reply that fits. With less than 1,024 tokens left the conversation is summarised |
| what the credit pays for | OpenRouter `can only afford 5123` | this request only, and a line says so |
| a prompt that is too long | `context_length_exceeded`, `prompt is too long`, Ollama `input length exceeds the context length`, llama.cpp `exceeds the available context size`, Bedrock `Input is too long`, Vertex `input token count` | the conversation is summarised and sent once more; nothing is kept |
| no pictures | `does not support image input`, OpenRouter `No endpoints found that support image input`, vLLM `is not a multimodal model`, Mistral `Image input is not enabled`, llama.cpp `image input is not supported` | a note stands in their place, for an hour. Any other refusal that speaks of an image is about that picture: it is left out of this request |
| not this effort level | the name of the field with the level, or with the values there are: OpenAI `Unsupported value: 'reasoning_effort' does not support 'max' … Supported values are: 'low', 'medium', and 'high'`, Anthropic `Input should be 'low', …` | the next lower level that is named, for an hour; for a level of your own none |
| no effort level, no temperature | the name of the field in a refusal, when the same request without it is taken | left out for an hour |
| another API | a refusal that names `/v1/responses` or `/messages`, when that answers | used for an hour |
| no output limit by this name | `api` `openai`: `max_completion_tokens` or `max_tokens` in words such as `Unsupported parameters: …`, `Extra inputs are not permitted` | the other name; if that is refused too, no limit is sent, and a line says so. For an hour |

A limit of the rate is none of these: `rate limit of 8,000 output tokens per minute`
says when to ask again, not how long a reply may be. The same holds for numbers in a
model's name, a status or a date, and for words with more than one number that could
be meant: then nothing is read, and the refusal is shown.
