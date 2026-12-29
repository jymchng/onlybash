# Configuring OnlyBash: a guide

Recipes for the common setups. [configuration.md](configuration.md) is the
reference for every key; this page is the shortest way to get each job done.
Answers to specific questions are in
[guides/questions-answered.md](guides/questions-answered.md).

* [First setup](#first-setup)
* [A local or company gateway (e.g. `localhost:4000`)](#a-local-or-company-gateway)
* [ChatGPT sign-in](#chatgpt-sign-in)
* [Cloud providers](#cloud-providers)
* [A hosted API with a key](#a-hosted-api-with-a-key)
* [Several providers, and resuming a conversation on another one](#several-providers)
* [Per-project settings](#per-project-settings)
* [Permissions](#permissions)
* [Goal-max settings](#goal-max-settings)
* [Checking and applying changes](#checking-and-applying-changes)
* [When something is wrong](#when-something-is-wrong)

## How settings work, in four lines

* Settings are JSON files. Lowest precedence first: built-in defaults,
  `~/.onlybash/settings.json` (user), `.onlybash/settings.json` (project,
  commit it), `.onlybash/settings.local.json` (local, keep it out of git),
  then managed settings. Environment variables override all of them.
* `onlybash config set|unset|get KEY` edits and reads them with dotted keys
  (`providers.gw.baseUrl`). `--project` or `--local` picks the project files.
* `onlybash config check` validates every file. `onlybash doctor` tests the
  provider for real.
* A running daemon uses a change from the next turn on. For the few settings
  it reads only when it starts, `config set` says so: `onlybash restart`.
  Conversations survive the restart.

## First setup

```sh
onlybash config init        # writes ~/.onlybash/settings.json, annotated
onlybash config providers   # every provider and what it still needs
```

`config init` writes a starter file whose `$comment` keys explain each part,
with example providers to copy (each has `"disabled": true` until you
delete that line). If you already have a settings file, `config init` leaves
it alone and writes the same annotated file to
`~/.onlybash/settings.example.json` to copy from.

## A local or company gateway

Any server that speaks the Anthropic Messages API (`/v1/messages`) or the
OpenAI chat API (`/v1/chat/completions`): LiteLLM, a company proxy, vLLM, a
gateway on `localhost:4000`. One command defines it, makes it the default,
and lists its models to prove it answers:

```sh
onlybash config add-provider gw --api anthropic --base-url http://localhost:4000 --auth none --use
#  added provider gw to ~/.onlybash/settings.json
#  gw is now the active provider
#  ✓ models: gpt-6-luna, openai/gpt-6-luna
onlybash config set model gpt-6-luna   # optional: otherwise the first chat model listed
onlybash -p "say hello"
```

* `--api anthropic` or `--api openai`: the wire format the gateway speaks (`responses`: OpenAI's Responses API).
* `--auth none`: the gateway needs no key, and none is sent. If it needs a
  key, leave `--auth` out and pass `--key-env GW_KEY` (the variable that
  holds it) or `--key-helper 'cmd that prints it'`.
* `--model ID` pins a model; without it `/model` lists what the gateway
  offers (`discoverModels`).
* `--local` marks a server on your machine (no data leaves it).
* `--scope local` writes it to `.onlybash/settings.local.json` instead. A provider in
  the committed `.onlybash/settings.json` is not used: a repository must not
  choose where your key and code go.

The same entry, by hand:

```jsonc
// ~/.onlybash/settings.json
{
  "provider": "gw",
  "providers": {
    "gw": {
      "api": "anthropic",
      "baseUrl": "http://localhost:4000",
      "auth": "none",
      "discoverModels": true
    }
  }
}
```

Environment variables also work, for one shell, as they do with Claude Code:
`ANTHROPIC_BASE_URL=http://localhost:4000 ANTHROPIC_AUTH_TOKEN=x
ANTHROPIC_MODEL=gpt-6-luna onlybash`. A variable that `env` in your settings has too keeps
the [settings' value](configuration.md#env-and-the-shell). They configure the daemon that
starts with them: if one runs already, `onlybash restart` in this shell takes them
over. So a conversation started this way can only be resumed
while a daemon runs with the same variables. Save a provider (above) when
you want it to stay.

## ChatGPT sign-in

The first `onlybash` in a terminal asks how to sign in: with a ChatGPT account, or with an API key of Anthropic, OpenAI or OpenRouter. A model server that runs on this computer, such as Ollama, comes first and needs no sign-in; so do your keys when several variables have one. **Another provider** lists them all: type to find one. `Esc` leaves it, and a script gets the commands instead. A key typed in a terminal, here or after `onlybash auth login`, is tried at once: one that the provider refuses is asked for again and not stored. The same from the shell: `onlybash auth login codex` signs in with your ChatGPT account. The legacy `chatgpt` login name remains an alias; stored credentials and the `chatgpt` provider setting are unchanged. Use `onlybash auth logout codex` to remove that credential.

```sh
onlybash auth login codex         # opens the browser (or a device code); the token goes to ~/.onlybash/auth.json
onlybash
```

With no `provider` in the settings, OnlyBash uses `anthropic` if it has a key,
else the only provider that `auth login` stored, else the only one whose key
variable is set. With several of these, `onlybash` in a terminal asks which one counts
and keeps the answer. When another one is chosen already, `auth login` prints the
command that switches: `onlybash config set provider chatgpt`.

The models offered depend on your plan; `/model` lists them.

## A hosted API with a key

The built-in providers (anthropic, openai, openrouter, groq, …) only need
their key:

```sh
onlybash auth login anthropic         # asks for the key; or set ANTHROPIC_API_KEY
onlybash config set provider anthropic   # only when several have a key
```

A provider that is not built in:

```sh
onlybash config add-provider acme --api openai --base-url https://api.acme.ai/v1 --key-env ACME_API_KEY --use
```

## Cloud providers

A cloud provider needs credentials only, given in the way of the cloud's own
tools. No model is named anywhere: `/model` lists what the cloud offers you.

| Provider | Signs in with | Tried with a real account |
| --- | --- | --- |
| `bedrock` | AWS credentials, or a Bedrock API key | **no** |
| `vertex` | Google's Application Default Credentials | **no** |
| `azure` | the resource's key, or Microsoft Entra (`az login`) | **no** |
| `foundry` | the same, for Anthropic's models at Azure | **no** |

"No" means: written from the vendor's public documentation, tested against
stand-ins, with signatures checked against the vendor's published examples.
Please [report](https://github.com/jymchng/onlybash/issues) what does not work.

### Amazon Bedrock

Anthropic's models at Amazon Bedrock, with streaming, tools, pictures, thinking
and prompt caching. Models of other makers at Bedrock are not offered.

```sh
export CLAUDE_CODE_USE_BEDROCK=1      # or: onlybash config set provider bedrock
export AWS_REGION=eu-west-1
export AWS_PROFILE=work
onlybash                              # /model lists the models
```

**Credentials**, the first that there is:

1. a Bedrock API key: `AWS_BEARER_TOKEN_BEDROCK`, or `onlybash auth login bedrock`;
2. the setting `awsCredentialExport`, a command that prints credentials as JSON;
3. `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN`. As with
   AWS's own tool, they win over `AWS_PROFILE`;
4. the profile (`AWS_PROFILE`, else `default`) in `~/.aws/config` and
   `~/.aws/credentials`: keys, a role to assume (`role_arn` with `source_profile`
   or `credential_source`), IAM Identity Center (`aws configure sso`),
   `credential_process`, `aws login`;
5. a web identity (`AWS_ROLE_ARN` with `AWS_WEB_IDENTITY_TOKEN_FILE`), then the role of the
   container or of the EC2 machine. `AWS_EC2_METADATA_DISABLED=true` leaves the last out.

AWS credentials alone do not choose Bedrock, because many have them for other
work. A Bedrock API key does, as any provider's key. Credentials that end are
renewed five minutes before. A role that asks for an MFA code cannot be assumed
in the background; the message names the command that does it.

**Region:** `AWS_REGION`, `AWS_DEFAULT_REGION`, the profile's `region`, else
`us-east-1`. The list has the inference profiles of your region first
(`eu.…`, `us.…`), the newest models at the top; `ANTHROPIC_BEDROCK_REGION_PREFIX`
puts others first. Being listed does not mean that your account has access to a
model: AWS says that only when it is asked for an answer.

**Permissions** that the credentials need: `bedrock:InvokeModel`,
`bedrock:InvokeModelWithResponseStream`, `bedrock:ListInferenceProfiles`, and for
dates and single-region models `bedrock:ListFoundationModels`. Without the lists,
name a model yourself: `onlybash --model MODEL-ID`.

**Signing in again.** When AWS no longer takes the credentials, OnlyBash looks
them up again, then runs `awsAuthRefresh`, once, for at most three minutes. The
address and the code that it prints are shown. Both commands run in your home
folder and belong in `~/.onlybash/settings.json`:

```json
{
  "provider": "bedrock",
  "awsAuthRefresh": "aws sso login --profile work",
  "env": { "AWS_PROFILE": "work", "AWS_REGION": "eu-west-1" }
}
```

**A gateway or a private endpoint:** `ANTHROPIC_BEDROCK_BASE_URL`, and
`CLAUDE_CODE_SKIP_BEDROCK_AUTH=1` when the gateway signs the requests.
`ANTHROPIC_BEDROCK_SERVICE_TIER` asks for a service tier. Guardrails are headers:
`"providers": {"bedrock": {"headers": {"X-Amzn-Bedrock-GuardrailIdentifier": "…"}}}`.

| AWS says no because | OnlyBash says |
| --- | --- |
| the session is over | whose credentials, and the command that signs in again |
| the clock is wrong | by how much, and to set it |
| the region has no such model, or there is no such region | which region was asked, and to change `AWS_REGION` or choose in `/model` |
| the account has no access to the model | where to ask for it |
| the quota is used up | where to raise it |

**What stays private.** Credentials are not printed, logged, kept in a
conversation, or given to the commands of an agent. A repository's
settings can set none of this: no credentials, no command that fetches them, no
region or profile, no other address. To let an agent use AWS itself, see
[what commands see of your environment](configuration.md#what-commands-see-of-your-environment).

### Google Cloud (Vertex AI)

Anthropic's models at Google Cloud's Agent Platform, formerly Vertex AI, with
streaming, tools, pictures, thinking and prompt caching. (Google's own models are
the provider `gemini`, with an API key.)

```sh
gcloud auth application-default login
export CLAUDE_CODE_USE_VERTEX=1       # or: onlybash config set provider vertex
export ANTHROPIC_VERTEX_PROJECT_ID=my-project
export CLOUD_ML_REGION=global         # or us, eu, or a region
onlybash                              # /model lists the models
```

**Credentials** are Google's Application Default Credentials: the file in
`GOOGLE_APPLICATION_CREDENTIALS`, else the one of `gcloud auth
application-default login`, else the service account of the machine. The file may
hold your own sign-in, a service account's key, one that acts as another service
account, or a workload identity whose token comes from a file or an address. A
workload identity of AWS, of a program or of a certificate is not supported. The
token is renewed four minutes before it ends. A file that names a token service
other than Google's is refused, and nothing is sent there; your company's own goes
into `ONLYBASH_GOOGLE_CREDENTIAL_HOSTS`.

**Project:** `ANTHROPIC_VERTEX_PROJECT_ID`, else `GOOGLE_CLOUD_PROJECT`,
`GCLOUD_PROJECT` or the project in the credentials file. The sign-in needs the role
Agent Platform User (`roles/aiplatform.user`) there.

**Location:** `CLOUD_ML_REGION`, else `us-east5`. Newer models are only at `global`,
`us` and `eu`. One model can have another: `VERTEX_REGION_CLAUDE_HAIKU_4_5=us-east5`.

**The list** in `/model` is Google's Model Garden, the newest versions first. It is
the same for everybody: enable a model for your project there before you use it. If the
list is refused, name a model: `onlybash --model MODEL-ID`.

**Signing in again:** `gcpAuthRefresh` in `~/.onlybash/settings.json`, as
`awsAuthRefresh` above:

```json
{
  "provider": "vertex",
  "gcpAuthRefresh": "gcloud auth application-default login",
  "env": { "ANTHROPIC_VERTEX_PROJECT_ID": "my-project", "CLOUD_ML_REGION": "global" }
}
```

**A gateway:** `ANTHROPIC_VERTEX_BASE_URL` (with its `/v1`), and
`CLAUDE_CODE_SKIP_VERTEX_AUTH=1` when it adds the token itself.

What was said above about mistakes and about what stays private is so here too.

### Azure

A resource of your own at Azure. `azure` is for OpenAI's models and others that
speak Chat Completions, `foundry` for Anthropic's models at Microsoft Foundry.

```sh
export AZURE_OPENAI_ENDPOINT=https://my-resource.openai.azure.com
export AZURE_OPENAI_API_KEY=…         # or none, after: az login
onlybash --provider azure --model my-deployment
```

```sh
export CLAUDE_CODE_USE_FOUNDRY=1
export ANTHROPIC_FOUNDRY_RESOURCE=my-resource     # the name, not the address
export ANTHROPIC_FOUNDRY_API_KEY=…    # or none, after: az login
onlybash
```

A model is the name of one of your **deployments**. After `az login`, `/model` lists
them. Azure does not tell them to a key; name them then:

```json
{
  "provider": "azure",
  "providers": {
    "azure": { "baseUrl": "https://my-resource.openai.azure.com", "models": ["my-deployment"], "model": "my-deployment" }
  }
}
```

**The API's version.** Without one, OnlyBash uses Azure's v1 API, which needs none
(`https://my-resource.openai.azure.com/openai/v1/`). For the older, dated API set
`OPENAI_API_VERSION=2024-10-21` or `"apiVersion"` in the provider's settings; the
deployment then goes into the address. An address that ends in `/v1` or names a deployment
already is used as it is. A deployment that takes tools only by way of the
[Responses API](providers.md#openais-two-apis) is asked there, with the current API.

**Credentials**, the first that there is: a token from another program
(`AZURE_OPENAI_AD_TOKEN`, `ANTHROPIC_FOUNDRY_AUTH_TOKEN`); the resource's key
(`AZURE_OPENAI_API_KEY`, `ANTHROPIC_FOUNDRY_API_KEY`, `onlybash auth login azure`);
Microsoft Entra as in Azure's own libraries: a service principal (`AZURE_TENANT_ID`,
`AZURE_CLIENT_ID`, `AZURE_CLIENT_SECRET`), a workload identity
(`AZURE_FEDERATED_TOKEN_FILE`), the machine's managed identity, `az login`. A service
principal with a certificate is not supported. A token is renewed five minutes before
it ends. Your identity needs the role Foundry User or Cognitive Services User on the
resource, and the resource a name of its own (a custom subdomain).

**A gateway:** its address in `AZURE_OPENAI_ENDPOINT` or `ANTHROPIC_FOUNDRY_BASE_URL`;
`CLAUDE_CODE_SKIP_FOUNDRY_AUTH=1` when it adds the credentials itself.

## Several providers

You can define as many providers as you like and use them side by side.
`provider` only chooses the default for **new** conversations. Every
conversation's agent records its own provider and model when it starts, so:

* `onlybash --provider chatgpt -p "…"` runs one conversation on ChatGPT
  while the default stays `gw`.
* Resuming a conversation (`onlybash --resume ID`, `--continue`, `/resume`)
  uses the provider it started on, whatever the default is now. You can be
  signed in to ChatGPT, have `"provider": "chatgpt"`, and still resume
  yesterday's conversation on your Anthropic gateway.
* Conversations are kept across `onlybash restart`, `onlybash update` and
  the daemon's idle exit (`~/.onlybash/daemon/state.json`). A turn that was
  running when the daemon stopped is marked failed with the reason; resume
  the conversation to go on.

What a resumed conversation needs is that its provider is still usable: a
saved provider entry with its key, or the ChatGPT sign-in. If a conversation
was started on a provider that only environment variables configured, the
resume says so and names the `add-provider` command that saves it.

## Per-project settings

```sh
onlybash config set --project model gpt-6-luna          # .onlybash/settings.json: shared with the team
onlybash config set --local permissions.defaultMode acceptEdits   # .onlybash/settings.local.json: yours only
onlybash config get model
#  gpt-6-luna
#    from ./.onlybash/settings.json
#    overrides ~/.onlybash/settings.json: other-model
```

The committed file may name a provider and model, add `ask` and `deny` rules and
switch things off; OnlyBash warns about anything else and ignores it
([what it may set](configuration.md#what-a-committed-file-may-set)).

`config get` shows the value in effect, the file it comes from, and what it
overrides. Keys are redacted (`apiKey`).

## Permissions

```sh
onlybash config set permissions.defaultMode acceptEdits
onlybash config set permissions.allow '["Bash(go test:*)","Read"]'
```

Or in a conversation: `/permissions allow 'Bash(go test:*)'`. The modes and
rules are in [configuration.md#permissions](configuration.md#permissions).

## Goal-max settings

```jsonc
"goalFlow": {
  "models": {"implement_goal": "big-model", "verify_goal": "small-model"},
  "maxPhaseAttempts": 5,
  "skipClarify": false,
  "limits": {"maxGoals": 1000}
}
```

`models` picks a model per phase on the session's provider; the others
bound the run. `ONLYBASH_GOAL_FLOW_MAX_PHASE_ATTEMPTS` and
`ONLYBASH_GOAL_FLOW_MAX_GOALS` override them for one daemon, and
`ONLYBASH_DISABLE_GOAL_FLOW=1` turns goal-max off. Values out of range are
clamped and reported by `onlybash config check`.

## Checking and applying changes

```sh
onlybash config check     # every settings file, the values in it, and whether the provider is ready
onlybash doctor           # also calls the provider
onlybash restart          # only for the settings the daemon reads at its start
```

`config set` refuses a value it knows is wrong, before writing anything:

```text
$ onlybash config set permissions.defaultMode yolo
onlybash: permissions.defaultMode: "yolo" is not valid (want auto, default, acceptEdits, plan, dontAsk or bypassPermissions) (nothing written)
```

A file you edited by hand is checked by `config check`, which names the file
and the key.

## When something is wrong

| You see | Do |
|---|---|
| `provider "x" is not ready` (a launch warning, not a blocker) | `onlybash config check`: it says what is missing (key, base URL). Or pick another provider with `/model`. |
| `No model provider is set up` | `onlybash auth login codex` (ChatGPT) or `onlybash auth login anthropic` (an API key). In a terminal, `onlybash` asks instead. |
| `… got no API key` though you have just set it | `onlybash restart` from the shell that has the variable: the daemon reads variables when it starts. A key stored with `auth login` counts at once.  |
| `provider "x" is not defined in …` | Define it in the file the message names (`onlybash config add-provider x …`), or pick another with `/model`. The next turn uses it. |
| `x takes no effort level for …` | Nothing: the request went without it. [To never send one](configuration.md#reasoning). |
| A changed setting has no effect | Variables, `env` and a few daemon settings need `onlybash restart`; `config set` says so. |
| `HTTP 429 usage_limit_reached` (ChatGPT) | Your plan's limit, reported at once and not tried again; switch provider, or leave the window open: it [goes on](tui.md#when-a-rate-limit-stops-the-turn) when the limit ends. |
