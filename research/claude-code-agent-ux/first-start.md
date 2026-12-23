# First start: what a person sees (card #201, 2026-12-23)

Method: a fresh home folder for each row, the built binary on a
pseudo-terminal (100 × 40, one run at 30 columns), `-p` and `doctor` beside it,
a fake provider on loopback, and a network namespace that has nothing but
loopback. Keys were fake. "Before" is v0.8.154 with card #163 merged.

## OnlyBash, step by step

| Step | Before | Now, and what the person does next |
| --- | --- | --- |
| Install, offline or behind a TLS proxy | `could not find the latest release (set ONLYBASH_VERSION=…)` | `cannot reach GitHub (<curl's reason>). Check the network, and HTTPS_PROXY …` |
| Install, GitHub's rate limit | the same line | `GitHub answers no more requests from this address for now …`: wait, or name a version |
| Install, a sign-in page answers | the same line | `something else answers in GitHub's place …`: open the page in a browser |
| Install, folder not writable | `mkdir: … Permission denied` | names `ONLYBASH_INSTALL_DIR` |
| Install, folder not in `PATH` | a line for this shell only | the line that also writes the shell's start file |
| First start, nothing set up | `create ephemeral agent: invalid_request: model is required … (status 400)` | `No model provider is set up. Sign in with ChatGPT: onlybash auth login codex · or store an API key: …`; no daemon starts |
| `auth login openai`, then `onlybash` | the same "model is required": `anthropic` stayed the provider | it starts: the only provider with a credential is used |
| Several providers have a key variable | the same | `Several providers have a key (…). Choose one: onlybash config set provider NAME` |
| `auth login`, the key pasted at once | shown on the screen when it arrived before the echo was off; always shown on Windows | never shown |
| `auth login` with a misspelt name | stored, never used | refused, with `Did you mean: …` |
| The key is stored while the daemon runs | 401 until a restart nobody mentioned | used by the next turn |
| The variable is set after the daemon started | 401, no hint | `… got no API key (HTTP 401) … run from that shell: onlybash restart`; doctor says the running daemon lacks it |
| Wrong key (401) | `runtime: model turn 1: openai: status 401: …: invalid request`, raw JSON on the Anthropic API | `NAME refused the API key (HTTP 401).` and where that key comes from |
| No credit (402, 400, 429 `insufficient_quota`) | the 429 was sent again for minutes, then `rate limited` | at once: `NAME has no credit left for this key … Add credit …` |
| Rate limit (429) | `status 429: rate limited`, the provider's words dropped | `NAME accepts no more requests for now … Wait a little …` with its words |
| Unknown model (404) | `status 404: model: m1: invalid request` | `NAME does not have the model "m1" …`: `/model` or `--model ID` |
| Wrong address (404), a page instead of JSON | `404 page not found`; `invalid character '<' …`; raw HTML | `There is no openai API at URL …` with the `config set` command; a page's title only |
| No network, server down, proxy down or wants a login | `Post "https://…": dial tcp: lookup …` | one sentence each: address not found, nothing answers, no connection, the proxy |
| Untrusted certificate | sent again for minutes, then the `x509` chain | at once: whose certificate, `SSL_CERT_FILE`, `onlybash restart` |
| No model and none listed | "model is required" | `NAME lists no models. Name one: onlybash --model ID …` |
| Settings: JSON mistake, wrong type, unknown key | the file and Go's error | the file, the line or the key and what is wanted; `config check` names `config init` for an example |
| No git | works; `-w` says a repository is needed | unchanged |
| 30 columns; a pipe | works; text wraps | unchanged |
| `onlybash doctor` | "No installation issues found." with a wrong key, no model or no address | asks for the model list with the key and prints the turn's own words |

`doctor` cannot see missing credit or a used-up limit: the model list answers
without either, and doctor asks no model anything. It says so.

## Claude Code, from its documentation

Read on 2026-12-23: `quickstart.md`, `setup.md`, `troubleshooting.md`,
`troubleshoot-install.md` and `errors.md` under
<https://code.claude.com/docs/en/>. Documented, not observed.

| Situation | Claude Code | OnlyBash |
| --- | --- | --- |
| Not signed in | asks inside the session; `Not logged in · Please run /login` | names the shell command and exits. There are many providers, so there is no single login to open |
| Wrong key | `Invalid API key · Fix external API key` | the same, plus where the key comes from |
| No credit | `Credit balance too low · Add funds: <url>`, not sent again | the same, without a URL of its own; the provider's message often has one |
| Certificate not trusted | not sent again; `NODE_EXTRA_CA_CERTS` | not sent again; `SSL_CERT_FILE` on Linux, the system's store elsewhere |
| Proxy, DNS, refused | one sentence each, with the code | one sentence each, with the reason |
| Model not available | `There's an issue with the selected model`, `/model` | the same, with the model's name |
| An HTML error page | status and page title | the same |
