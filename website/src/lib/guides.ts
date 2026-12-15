import { REPO_URL } from "./site";

export type GuideBlock =
  | { kind: "p"; text: string }
  | { kind: "h2"; text: string }
  | { kind: "h3"; text: string }
  | { kind: "code"; label?: string; code: string }
  | { kind: "table"; head: string[]; rows: string[][] }
  | { kind: "list"; items: string[]; ordered?: boolean }
  | { kind: "callout"; tone: "note" | "warn" | "tip"; title?: string; text: string };

export interface Guide {
  slug: string;
  title: string;
  eyebrow: string;
  description: string;
  minutes: number;
  blocks: GuideBlock[];
}

/**
 * The guides. Each one is rendered at /guides/<slug> and also served as
 * Markdown at /api/markdown/guides-<slug>. Keep the content in step with
 * docs/configuration.md in the repository.
 */
export const guides: Guide[] = [
  {
    slug: "configuration",
    title: "Configuration management",
    eyebrow: "Guide",
    description:
      "Where OnlyBash keeps settings, how the layers resolve, and how to edit them from the CLI.",
    minutes: 6,
    blocks: [
      {
        kind: "p",
        text: "OnlyBash keeps everything that belongs to you in `~/.onlybash` (or `$ONLYBASH_HOME`). The file format is Claude Code's `settings.json`, so a Claude Code settings file loads unchanged.",
      },
      { kind: "h2", text: "What lives where" },
      {
        kind: "table",
        head: ["Path", "What"],
        rows: [
          ["`settings.json`", "User settings"],
          ["`auth.json`", "Stored credentials: API keys and the ChatGPT session (0600)"],
          ["`daemon.lock`", "The running per-user daemon: pid, version, URL, start time"],
          ["`daemon/control.key`", "Bearer token for the daemon (0600)"],
          ["`daemon.log`", "The daemon's log (`onlybash logs`)"],
          ["`sessions/`", "Session workspaces (the default `dataDir`)"],
        ],
      },
      { kind: "h2", text: "How the layers resolve" },
      {
        kind: "p",
        text: "Settings are layered like Claude Code's. From highest precedence to lowest:",
      },
      {
        kind: "list",
        ordered: true,
        items: [
          "**Environment variables** (`ONLYBASH_*`)",
          "**Managed settings** — `/etc/onlybash/managed-settings.json` (Linux), `/Library/Application Support/OnlyBash/managed-settings.json` (macOS), `C:\\ProgramData\\OnlyBash\\managed-settings.json` (Windows); `ONLYBASH_MANAGED_SETTINGS` overrides the path",
          "`./.onlybash/settings.local.json` — personal project settings (do not commit)",
          "`./.onlybash/settings.json` — shared project settings (commit it)",
          "`~/.onlybash/settings.json` — user settings",
          "**Built-in provider definitions**, embedded in the binary",
        ],
      },
      {
        kind: "p",
        text: "Scalars in a higher layer replace lower ones. Maps (`env`, `providers`, `headers`, `modelPricing`) merge key by key, and lists (`permissions.allow`, `availableModels`) combine — so a project file can override one provider field without restating the rest.",
      },
      {
        kind: "callout",
        tone: "warn",
        title: "Committed project files only narrow",
        text: "OnlyBash does not ask whether you trust a folder. In a committed `settings.json`, only `deny` and `ask` permission rules apply; `allow`, `defaultMode` and `additionalDirectories` are ignored. Put those in `settings.local.json` or your user settings.",
      },
      { kind: "h2", text: "Editing from the CLI" },
      {
        kind: "code",
        label: "terminal",
        code: `onlybash config                      # effective configuration, its sources, ignored keys
onlybash config init                 # starter settings.json (only when there is none)
onlybash config providers            # every provider, its API, and what it still needs
onlybash config env                  # environment variables OnlyBash reads
onlybash config set model MODEL-ID   # an id /model lists
onlybash config set env.HTTPS_PROXY http://proxy:3128
onlybash config set providers.openai.discoverModels false
onlybash config unset model
onlybash config path                 # where the user file is`,
      },
      {
        kind: "p",
        text: "`config set` writes the user file with mode 0600. A value that parses as a JSON literal (`true`, `5`, `[\"a\",\"b\"]`, `{...}`) is stored as JSON; anything else is stored as a string.",
      },
      { kind: "h2", text: "A settings file" },
      {
        kind: "code",
        label: "~/.onlybash/settings.json",
        code: `{
  "provider": "anthropic",
  "model": "",
  "permissions": {
    "defaultMode": "auto",
    "allow": [],
    "ask": [],
    "deny": ["Read(./.env)"]
  },
  "mode": "autonomous",
  "env": { "HTTPS_PROXY": "http://proxy:3128" },
  "providers": { },
  "maxOutputTokens": 128000,
  "promptCaching": true,
  "autoCompact": true,
  "autoCompactTokens": 400000,
  "theme": "dark",
  "webTools": true,
  "executor": "local"
}`,
      },
      { kind: "h3", text: "Keys worth knowing" },
      {
        kind: "table",
        head: ["Key", "Meaning"],
        rows: [
          ["`provider` / `model`", "Active provider and the default model for new agents"],
          ["`availableModels`", "Limit `/model` to these ids (`prefix*` allowed)"],
          ["`apiKeyHelper`", "Command that prints the active provider's key"],
          ["`env`", "Exported to OnlyBash and every command its agents run"],
          ["`permissions`", "`defaultMode`, `allow`, `ask`, `deny`, `additionalDirectories`"],
          ["`mode`", "TUI start mode: `guided`, `adaptive`, `autonomous`"],
          ["`maxOutputTokens`", "Cap per model reply (default 128000)"],
          ["`promptCaching` / `promptCacheTTL`", "Caching hints, `5m` or `1h`"],
          ["`autoCompact` / `autoCompactTokens`", "Summarise when the context grows"],
          ["`theme` / `statusLine`", "TUI colours and the status line under the footer"],
          ["`executor`", "`local`, `docker` or `none`"],
          ["`dataDir`", "Where sessions and state live"],
        ],
      },
      { kind: "h2", text: "Environment variables win" },
      {
        kind: "p",
        text: "Every `ONLYBASH_*` variable overrides the files. `ONLYBASH_PROVIDER`, `ONLYBASH_MODEL`, `ONLYBASH_API_KEY`, `ONLYBASH_BASE_URL`, `ONLYBASH_HOME`, `ONLYBASH_SERVER`, `ONLYBASH_EXECUTOR`, `ONLYBASH_MAX_TURNS`, `ONLYBASH_LOG_LEVEL` and the rest are listed by `onlybash config env`. As in Claude Code, the `env` block never overrides a variable already set in the real environment.",
      },
      {
        kind: "callout",
        tone: "tip",
        title: "Restart after changing settings",
        text: "The daemon reads settings and keys when it starts. Run `onlybash restart` after editing them. Keys in `auth.json` and a ChatGPT session are re-read on use.",
      },
      { kind: "h2", text: "Cloud-managed files" },
      {
        kind: "p",
        text: "`onlybash config path` prints the file the CLI edits. To share settings across a team, put the shared parts in `./.onlybash/settings.json` and commit it; keep credentials and `allow` rules in `settings.local.json`, which is git-ignored.",
      },
    ],
  },

  {
    slug: "local-provider",
    title: "Add a local provider",
    eyebrow: "Guide",
    description:
      "Point OnlyBash at Ollama, LM Studio, vLLM or llama.cpp on your own machine — no API key, no cloud.",
    minutes: 4,
    blocks: [
      {
        kind: "p",
        text: "A local model server speaks the OpenAI Chat Completions protocol. Adding one is a settings entry: an `api`, a `baseUrl`, and `auth: none`.",
      },
      { kind: "h2", text: "1. Start the server" },
      {
        kind: "p",
        text: "OnlyBash does not start the server for you. Confirm it answers before adding it:",
      },
      {
        kind: "code",
        label: "terminal",
        code: `# Ollama
ollama serve
ollama pull qwen3:8b
curl http://localhost:11434/v1/models

# LM Studio: start the local server in the app (default port 1234)
curl http://localhost:1234/v1/models

# vLLM / llama.cpp
curl http://localhost:8000/v1/models`,
      },
      { kind: "h2", text: "2. Add the provider" },
      {
        kind: "p",
        text: "Ollama, LM Studio, vLLM and llama.cpp are already built in, so you only need to select one. For any other local server, add an entry:",
      },
      {
        kind: "code",
        label: "~/.onlybash/settings.json",
        code: `{
  "providers": {
    "box": {
      "title": "Workstation",
      "api": "openai",
      "baseUrl": "http://localhost:9000/v1",
      "auth": "none",
      "local": true,
      "discoverModels": true
    }
  }
}`,
      },
      {
        kind: "p",
        text: "The same with the CLI:",
      },
      {
        kind: "code",
        label: "terminal",
        code: `onlybash config set providers.box.api openai
onlybash config set providers.box.baseUrl http://localhost:9000/v1
onlybash config set providers.box.auth none
onlybash config set providers.box.local true
onlybash config set providers.box.discoverModels true`,
      },
      {
        kind: "callout",
        tone: "note",
        title: "baseUrl includes /v1",
        text: "OpenAI-style roots include the version: `http://localhost:11434/v1`. OnlyBash reads `<baseUrl>/models`, and chat requests go to `<baseUrl>/chat/completions`.",
      },
      { kind: "h2", text: "3. Point OnlyBash at it" },
      {
        kind: "code",
        label: "terminal",
        code: `onlybash config set provider box
onlybash config set model qwen3:8b     # or leave empty and use the first discovered model
onlybash restart                       # the daemon reads settings on start
onlybash config providers              # box: READY yes, first of /models`,
      },
      {
        kind: "p",
        text: "Or open the TUI and press `/model`: the provider appears with its live model list underneath. Enter selects a model and saves the provider and model together.",
      },
      { kind: "h2", text: "4. If the server has no /models" },
      {
        kind: "p",
        text: "Some servers do not implement `/models`. Turn discovery off and list the models yourself — these are your settings, not built-in data:",
      },
      {
        kind: "code",
        label: "~/.onlybash/settings.json",
        code: `{
  "providers": {
    "box": {
      "api": "openai",
      "baseUrl": "http://localhost:9000/v1",
      "auth": "none",
      "local": true,
      "discoverModels": false,
      "models": ["model-a", "model-b"],
      "model": "model-a"
    }
  }
}`,
      },
      { kind: "h2", text: "Troubleshooting" },
      {
        kind: "table",
        head: ["Symptom", "Cause and fix"],
        rows: [
          ["`/model` shows “not running”", "The server is not answering at `baseUrl`. Start it and re-check with `curl <baseUrl>/models`."],
          ["404 on a chat request", "`baseUrl` is missing `/v1` (or has it twice)."],
          ["401 / 403", "The server expects a key: set `apiKeyEnv` or `apiKeyHelper` instead of `auth: none`."],
          ["Empty model list", "No `/models`: set `discoverModels: false` and list `models`."],
          ["Settings ignored", "The daemon caches settings: run `onlybash restart`."],
        ],
      },
      {
        kind: "callout",
        tone: "tip",
        text: "Local models cost nothing, so no cost line appears unless you add `modelPricing`. Budgets in dollars only bind when a price is known.",
      },
    ],
  },

  {
    slug: "new-provider",
    title: "Add a new provider",
    eyebrow: "Guide",
    description:
      "Describe a hosted or self-hosted API as a settings entry: wire protocol, base URL, key, model discovery.",
    minutes: 6,
    blocks: [
      {
        kind: "p",
        text: "Every provider, built-in or yours, is an entry under `providers`. OnlyBash builds in no model names, context sizes or prices — each provider's models come from the provider itself.",
      },
      { kind: "h2", text: "1. Pick the wire protocol" },
      {
        kind: "table",
        head: ["`api`", "Use for", "baseUrl shape"],
        rows: [
          ["`openai`", "Chat Completions: OpenAI, LiteLLM, Portkey, gateways, local servers", "includes the version: `https://host/v1`"],
          ["`anthropic`", "The Messages protocol and Anthropic-compatible gateways", "no version: `https://api.anthropic.com`"],
          ["`codex`", "A ChatGPT subscription", "the account's catalogue"],
        ],
      },
      { kind: "h2", text: "2. Write the entry" },
      {
        kind: "code",
        label: "~/.onlybash/settings.json",
        code: `{
  "providers": {
    "gw": {
      "title": "Team gateway",
      "api": "openai",
      "baseUrl": "https://llm.example.com/v1",
      "apiKeyEnv": ["GATEWAY_KEY"],
      "discoverModels": true
    }
  }
}`,
      },
      {
        kind: "p",
        text: "Or from the CLI:",
      },
      {
        kind: "code",
        label: "terminal",
        code: `onlybash config set providers.gw.api openai
onlybash config set providers.gw.baseUrl https://llm.example.com/v1
onlybash config set providers.gw.apiKeyEnv '["GATEWAY_KEY"]'
onlybash config set providers.gw.discoverModels true`,
      },
      { kind: "h2", text: "3. Give it a key" },
      {
        kind: "p",
        text: "A key is found in this order: `ONLYBASH_API_KEY` (active provider only), `apiKey`, `apiKeyHelper`, `apiKeyEnv`, then `auth.json`. Four ways to supply one:",
      },
      {
        kind: "table",
        head: ["Mechanism", "Use when"],
        rows: [
          ["`apiKeyEnv`", "The key is already in the environment (or in the `env` block)"],
          ["`onlybash auth login gw`", "You want it stored in `auth.json` (prompted without echo; `--key` or stdin also works)"],
          ["`apiKeyHelper`", "The key comes from a secret manager: `\"op read op://vault/gw/key\"`"],
          ["`authHeader`", "The API wants a non-standard header, e.g. Azure's `api-key`"],
        ],
      },
      { kind: "h2", text: "4. Verify and use" },
      {
        kind: "code",
        label: "terminal",
        code: `onlybash config providers     # gw: READY yes, first of /models
onlybash config set provider gw
onlybash restart
onlybash -p "say hello"       # one-shot smoke test`,
      },
      { kind: "h2", text: "What discovery reads" },
      {
        kind: "table",
        head: ["`api`", "Request", "Fields used"],
        rows: [
          ["`openai`", "`GET <baseUrl>/models` with `Authorization: Bearer <key>`", "`data[].id`, plus `context_length` and `pricing` when published"],
          ["`anthropic`", "`GET <baseUrl>/v1/models?limit=1000` with `x-api-key` and `anthropic-version`", "`data[].id`"],
          ["`codex`", "the ChatGPT account's catalogue", "the models the plan includes"],
        ],
      },
      { kind: "h2", text: "Field reference" },
      {
        kind: "table",
        head: ["Field", "Meaning"],
        rows: [
          ["`title`", "Display name"],
          ["`api`", "`openai`, `anthropic` or `codex`"],
          ["`baseUrl`", "API root (see the table above)"],
          ["`auth`", "`apiKey` (default), `optional`, `none`, `chatgpt-oauth`"],
          ["`apiKey` / `apiKeyEnv` / `apiKeyHelper`", "The key, a variable holding it, or a command printing it"],
          ["`authHeader`", "Send the key in this header instead of `Authorization` / `x-api-key`"],
          ["`headers`", "Extra request headers"],
          ["`discoverModels`", "Read the list from `<baseUrl>/models`"],
          ["`model` / `models`", "Default model, and the list when discovery is off"],
          ["`modelPricing`", "USD per million tokens, per model"],
          ["`promptCache`", "`auto`, `cache_control`, `key` or `off`"],
          ["`aliases`", "Other names that select the provider"],
          ["`local`", "A server on this machine; `/model` shows “not running”"],
          ["`hidden` / `disabled`", "Leave out of listings / remove entirely"],
        ],
      },
      {
        kind: "code",
        label: "Anthropic-compatible gateway",
        code: `{
  "providers": {
    "claude-gw": {
      "title": "Claude gateway",
      "api": "anthropic",
      "baseUrl": "https://claude-gw.example.com",
      "apiKeyEnv": ["CLAUDE_GW_KEY"],
      "discoverModels": true
    }
  }
}`,
      },
      { kind: "h2", text: "Prices" },
      {
        kind: "p",
        text: "A run's cost is shown only when its model has a price. OnlyBash looks in `providers.NAME.modelPricing.MODEL`, then top-level `modelPricing.MODEL`, then the price the provider publishes in `/models` (as OpenRouter does).",
      },
      {
        kind: "code",
        label: "~/.onlybash/settings.json",
        code: `{
  "modelPricing": {
    "my-model": { "input": 3, "output": 15, "cacheRead": 0.3, "cacheWrite": 3.75 }
  }
}`,
      },
      {
        kind: "p",
        text: "Values are USD per million tokens; `cacheRead` and `cacheWrite` default to `input`.",
      },
      { kind: "h2", text: "Override or disable a built-in" },
      {
        kind: "code",
        label: "~/.onlybash/settings.json",
        code: `{
  "providers": {
    "openrouter": { "headers": { "X-Title": "me" } },
    "xai": { "disabled": true }
  }
}`,
      },
      {
        kind: "callout",
        tone: "note",
        text: "Overrides merge key by key: the built-in's other fields stay. `disabled: true` removes the provider entirely.",
      },
    ],
  },

  {
    slug: "connect-provider",
    title: "Connect Anthropic, OpenAI and the rest",
    eyebrow: "Guide",
    description:
      "Sign in or supply a key for the built-in providers: Anthropic, OpenAI, ChatGPT, Gemini, OpenRouter, Azure and others.",
    minutes: 5,
    blocks: [
      {
        kind: "p",
        text: "Twenty-two providers are built in. Each needs a key or a sign-in; `onlybash config providers` says which. Nothing here requires editing a file — `auth login` writes `auth.json` for you.",
      },
      { kind: "h2", text: "Check what is ready" },
      {
        kind: "code",
        label: "terminal",
        code: `onlybash config providers     # every provider, its API, and what it still needs
onlybash auth                 # what is configured, from where (keys masked)`,
      },
      { kind: "h2", text: "Anthropic" },
      {
        kind: "p",
        text: "Use an API key from the Anthropic console, either in the environment or stored:",
      },
      {
        kind: "code",
        label: "terminal",
        code: `export ANTHROPIC_API_KEY=sk-ant-...
# or, stored in ~/.onlybash/auth.json (0600):
onlybash auth login anthropic

onlybash config set provider anthropic
onlybash config set model claude-sonnet-5-5`,
      },
      { kind: "h2", text: "OpenAI" },
      {
        kind: "code",
        label: "terminal",
        code: `export OPENAI_API_KEY=sk-...
# or:
onlybash auth login openai

onlybash config set provider openai
onlybash config set model gpt-5`,
      },
      { kind: "h2", text: "ChatGPT subscription" },
      {
        kind: "p",
        text: "The `chatgpt` provider uses your subscription instead of a per-token key, the way the Codex CLI does. On a desktop it opens `auth.openai.com` in a browser; on a headless or SSH machine it prints a device code.",
      },
      {
        kind: "code",
        label: "terminal",
        code: `onlybash auth login chatgpt
onlybash auth login chatgpt --device-auth   # always use a device code

onlybash config set provider chatgpt
# no model needed: /model lists the models your plan includes`,
      },
      {
        kind: "callout",
        tone: "note",
        title: "Plans differ",
        text: "The catalogue comes from the signed-in account. Before you choose, a new conversation uses the highest-ranked visible model; selecting one in `/model` saves the provider and model together.",
      },
      { kind: "h2", text: "The rest of the built-ins" },
      {
        kind: "table",
        head: ["Provider", "Key or sign-in"],
        rows: [
          ["`gemini`", "`GEMINI_API_KEY`"],
          ["`xai`", "`XAI_API_KEY`"],
          ["`mistral`", "`MISTRAL_API_KEY`"],
          ["`deepseek`", "`DEEPSEEK_API_KEY`"],
          ["`groq`", "`GROQ_API_KEY`"],
          ["`openrouter`", "`OPENROUTER_API_KEY` — one key for many models"],
          ["`together`", "`TOGETHER_API_KEY`"],
          ["`fireworks`", "`FIREWORKS_API_KEY`"],
          ["`cerebras`", "`CEREBRAS_API_KEY`"],
          ["`moonshot`", "`MOONSHOT_API_KEY`"],
          ["`opencode` / `commandcode`", "their own keys"],
          ["`azure`", "a key and your deployment's `baseUrl`"],
          ["`ollama` / `lmstudio` / `vllm` / `llamacpp`", "no key — local servers"],
        ],
      },
      {
        kind: "p",
        text: "Every one takes the same two steps: `onlybash auth login <name>` (or export its variable), then `onlybash config set provider <name>`.",
      },
      { kind: "h2", text: "Keys from the environment only" },
      {
        kind: "p",
        text: "If you would rather not store anything, export the variable and skip `auth login`. Add it to the `env` block in settings if you want it applied to the daemon too:",
      },
      {
        kind: "code",
        label: "~/.onlybash/settings.json",
        code: `{
  "env": {
    "OPENROUTER_API_KEY": "sk-or-..."
  }
}`,
      },
      { kind: "h2", text: "Anthropic-compatible gateways" },
      {
        kind: "p",
        text: "The built-in `anthropic` provider honours Claude Code's variables, so an existing gateway setup works unchanged:",
      },
      {
        kind: "table",
        head: ["Variable", "Effect"],
        rows: [
          ["`ANTHROPIC_BASE_URL`", "Point the Anthropic provider at a gateway"],
          ["`ANTHROPIC_AUTH_TOKEN`", "Sent as `Authorization: Bearer`"],
          ["`ANTHROPIC_CUSTOM_HEADERS`", "Extra request headers"],
          ["`ANTHROPIC_BETAS`", "Beta feature flags"],
          ["`ANTHROPIC_MODEL`", "Default model"],
          ["`ONLYBASH_ENABLE_GATEWAY_MODEL_DISCOVERY`", "List `<baseUrl>/models`"],
        ],
      },
      { kind: "h2", text: "Azure OpenAI" },
      {
        kind: "p",
        text: "Azure wants the key in an `api-key` header and a deployment-specific URL. Set both on the entry:",
      },
      {
        kind: "code",
        label: "~/.onlybash/settings.json",
        code: `{
  "providers": {
    "azure": {
      "baseUrl": "https://my-resource.openai.azure.com/openai/v1",
      "apiKeyEnv": ["AZURE_OPENAI_API_KEY"],
      "authHeader": "api-key",
      "discoverModels": true
    }
  }
}`,
      },
      { kind: "h2", text: "Switching between them" },
      {
        kind: "p",
        text: "`/model` in the TUI lists every provider with its models underneath — ready ones first. Type to filter, Enter to switch. The switch applies to this session's agent, and the daemon caches one client per provider. From the CLI, `onlybash config set provider <name>` changes the default for new conversations.",
      },
      {
        kind: "callout",
        tone: "tip",
        title: "Keys are read when the daemon starts",
        text: "After `auth login` or a settings change, run `onlybash restart`. A ChatGPT session and `auth.json` keys are re-read on use and do not need a restart.",
      },
    ],
  },
];

export function guideBySlug(slug: string): Guide | undefined {
  return guides.find((g) => g.slug === slug);
}

/** Markdown rendering for /api/markdown/guides-<slug>. */
export function guideToMarkdown(guide: Guide): string {
  const out: string[] = [`# ${guide.title}`, "", guide.description, ""];

  for (const b of guide.blocks) {
    switch (b.kind) {
      case "h2":
        out.push(`## ${b.text}`, "");
        break;
      case "h3":
        out.push(`### ${b.text}`, "");
        break;
      case "p":
        out.push(b.text, "");
        break;
      case "code":
        if (b.label) out.push(`_${b.label}_`, "");
        out.push("```", b.code, "```", "");
        break;
      case "table": {
        out.push(`| ${b.head.join(" | ")} |`);
        out.push(`| ${b.head.map(() => "---").join(" | ")} |`);
        for (const row of b.rows) out.push(`| ${row.join(" | ")} |`);
        out.push("");
        break;
      }
      case "list":
        b.items.forEach((item, i) => {
          out.push(b.ordered ? `${i + 1}. ${item}` : `- ${item}`);
        });
        out.push("");
        break;
      case "callout":
        out.push(`> **${b.title ?? "Note"}** — ${b.text}`, "");
        break;
    }
  }

  out.push("---", "", `MIT licensed · ${REPO_URL}`);
  return out.join("\n");
}
