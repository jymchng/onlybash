# Website requirements

Standing instructions from the owner for `./website`. **Update this file whenever
the owner states a new instruction** — it is the record of what the site must do.

## Product & content

- Marketing site for OnlyBash, in `./website/`.
- **No slogan.** (2026-12-16) The owner asked to remove “Keep it simple.” from
  the site (hero microcopy and the README), and to remove the “What each tool
  does” link under the landing-page tools list. Neither appears on the site or
  in its Markdown exports.
- OnlyBash has a short, fixed tool set — do not inflate the list. Runtime tools
  (as of the 2026-12-12 upgrade):
  `bash`, `shell_output`, `kill_shell`, `read`, `write`, `edit`, `transcript`,
  `task`, `send_message`, `ask_user_question`, `exit_plan_mode`, `web_fetch`,
  `web_search`, `skill`, `finish` (guided), plus MCP tools when configured.
- Keep the landing page **simple**, in this order:
  **Hero → Install → Tools → Providers → API → CTA**.
  No philosophy/architecture essays on the landing page.
- Providers are **paginated** (do not render one long grid).
- Use the **uploaded logos** (`../assets/logos/`) in the header and footer, as
  theme-aware silhouettes (graphite on light, near-white on dark). The footer
  logo must be large and legible.
- Copy must be accurate to the repo (`README.md`, `docs/api.md`,
  `docs/protocol.md`, `docs/ARCHITECTURE.md`).
- Providers are generated from `internal/config/defaults/providers.json`.
- **Keep the site in step with the repo.** When the CLI, flags, slash commands,
  tools or settings change, update the site (docs page and Markdown exports) in
  the same change.

## Stack

- Next.js (App Router, `src/`), TypeScript, Tailwind CSS, TanStack Query.
- Components from **cpnui** (liquid-glass family) and cpnui **animations** where
  an animation is used.
- React Query powers the provider list (`/api/providers`) and the contact form.

## Design

- **Theme: white, black, silver, grey — Apple-style.** Neutral palette, no
  pink/purple/violet tints.
- The uploaded logos are the brand; keep them monochrome (black/white/silver).
- **Dark mode toggle** in the header (persisted in `localStorage`, no flash).
- Glass surfaces (cpnui liquid-glass cards/buttons) on both themes.
- Motion: cpnui `agentic-motion-*` glyphs (heartbeat, tool orbit, trace path,
  token shimmer), cpnui-style reveal and the Typewriter; respect
  `prefers-reduced-motion`.
- Few sections, generous space: the site stays deliberately small.
- **Nothing may exceed the viewport width at any breakpoint** (verified at
  1440 / 820 / 390 / 320 px, both themes).
- **No gradient text and no kicker/eyebrow labels above headings.** The second
  clause of a headline is the same ink in `--headline-muted`, not a gradient;
  a heading carries its section on its own.
- **One focus ring, selection colour, caret and scrollbar from the palette**
  (see `:focus-visible` in `globals.css`) — no browser defaults.
- **Content is visible without JavaScript.** Reveals animate transform only;
  nothing is rendered at `opacity: 0`, so a failed hydration or a crawler still
  reads the page.
- **Every control is at least 24 CSS px tall** (pager dots, chips, header and
  footer links) and body/secondary text is at least 4.5:1 in both themes.

## Pages & features

- `/` — landing page with CTAs, ordered Hero → Install → FAQ pointer → Tools →
  Providers → CTA. Tools render as a registry list (not a card grid) and are
  paginated; the API reference lives on `/docs`.
- `/docs` — CLI, environment, HTTP API, AMP protocol, configuration.
- `/guides` — task-focused guides, each also at `/guides/<slug>` and as
  Markdown at `/api/markdown/guides-<slug>`:
  - **configuration management** (settings files, layers, CLI editing)
  - **adding a local provider** (Ollama, LM Studio, vLLM, llama.cpp)
  - **adding a new provider** (openai / anthropic / codex entries, keys,
    discovery, pricing, overriding built-ins)
  - **connecting Anthropic, OpenAI and the rest** (auth login, keys,
    ChatGPT sign-in, gateways, Azure)
- `/contact` — form: **name, email, subject, message**; sends a **Telegram
  message** on submit (`TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID`).
- `/terms` — Terms of Service that **disclaim all liability** to the maximum
  extent permitted by law.
- `/privacy` — Privacy Policy.
- **Every page is copyable as Markdown**: `/api/markdown/{home,docs,contact,
  terms,privacy}` and `/api/markdown/guides-<slug>` serve `text/markdown`, and
  each page has a “Copy as Markdown” control (plus a raw `.md` link).
- **Open Graph / Twitter tags on every page**, with a generated OG image.

## Answer engine optimisation (AEO)

- `/llms.txt` (summary + links, llmstxt.org convention) and `/llms-full.txt`
  (the whole site as Markdown).
- `/faq` page and a landing-page FAQ section, both emitting `FAQPage` JSON-LD
  generated from `src/lib/faq.ts`, so page and markup cannot drift.
- Answers are written answer-first: a standalone one-or-two-sentence answer,
  then detail.
- Every page has a canonical, a 120-160 character description and a 50-60
  character title. Guide pages use the “— OnlyBash guide” template.
- Social card is `public/og-image.png`, 1200×630 (1.91:1) with the logo,
  headline and CTA, with `og:image:alt`. Do **not** rely on the dynamic
  opengraph-image route; it overrides the static card.

## Engineering

- `npm run build`, `npm run lint` and `npx tsc --noEmit` must pass.
- **CORS: allow all origins** on `/api/*` (dev and prod defaults `*`,
  overridable with `CORS_ORIGIN`).
- **Dev server must allow any host/origin.** `allowedDevOrigins` does not accept
  a bare `"*"`; use one wildcard per label (`"*"`, `"*.*"`, `"*.*.*"`,
  `"*.*.*.*"`), which matches every hostname/IP **without naming this
  machine’s IP**. Extra hosts may be supplied via `DEV_ORIGINS`.
- **Do not hard-code this machine’s IP address** anywhere in the repo.
- Screenshots are review artifacts and must stay in `website/screenshots/`.
- Keep `README.md` badges in sync with the stack.
- Screenshots for review are written to `website/screenshots/` by
  `npm run shots` (Playwright: all pages × light/dark × desktop/mobile, captured
  viewport-by-viewport, plus an overflow audit and a contact-form test).
- `npm run dev:lan` serves on every interface for remote review.
- Document new configuration in `website/README.md`.
- **Record every new owner instruction in this file.**
