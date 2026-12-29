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
  answer, as OpenAI and Azure do, is asked there instead. OnlyBash remembers
  this for that provider and model until it restarts. With Azure this works at
  the resource's own address with the current API, not with a dated
  `apiVersion` or at a gateway.
