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

- On individual `/guides/[slug]` pages, keep the **Next** navigation card right-aligned; keep both navigation cards content-width (no stretching) and label them `<` and `>` instead of Previous/Next. (2026-12-17)


## Stack

- Next.js (App Router, `src/`), TypeScript, Tailwind CSS, TanStack Query.
- Components from **cpnui** (liquid-glass family) and cpnui **animations** where
  an animation is used.
- React Query powers the provider list (`/api/providers`) and the contact form.

## Design

- **Gallery redesign (2026-12-20).** The owner: “Use the design from
  https://styles.refero.design/style/a4f123f2-cd4b-4d26-998f-a3d3 and redesign
  @website/ completely. Emphasis on open source, free, built for engineers,
  lightweight.” The style is “Museum gallery in soft daylight”: fog-white
  `#f5f5f7` ground, white surfaces, ink `#1d1d1f`, one blue `#0071e3` for the
  filled action, `#0066cc` for links, the system face (SF Pro, Geist
  elsewhere) at weight 600 for headlines, pill buttons, centred hero,
  sections parted by ground tints, no shadows. The landing page has its own
  root layout (`src/app/(home)`) on the design-system files in
  `public/assets` (no Tailwind, no client router); the inner pages
  (`src/app/(site)`) share its palette, header and footer. **Done.**
- **No visible “Copy” on any copy button (2026-12-20).** The owner: “All copy
  buttons must not have the word Copy.” Copy buttons are a clipboard icon
  (a tick once it worked) with an accessible name; the page export reads
  “Markdown”. **Done.**
- **Simpler guide navigation (2026-12-20).** The owner: “In the Guides
  section, simplify the navigation buttons.” Previous and next are two plain
  links with a chevron on one line under a hairline. **Done.**
- **No full-screen sections (2026-12-20).** The owner: “There are ridiculous
  amount of space after each section.” Every section, the hero included, is
  as tall as its content, with 64–96px between sections. **Done.**
- *Superseded by the gallery redesign:* the dark mode toggle, glass surfaces,
  cpnui motion glyphs, the Typewriter and GSAP orbs below are removed; the
  site is light only and flat. The tool and provider lists fit one screen
  each, so they are no longer paginated.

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
- **Long pagination stays in one row.** The previous/next controls remain fixed
  around a compact, centered dots pill; when all page dots do not fit, the pill
  scrolls horizontally instead of wrapping a control onto another line or
  widening the page.
- **The pager's center pill must stay compact and centered between the arrows.**
  (2026-12-17) The owner clarified: “The middle bar of the page nagivate must be
  tight, right now it extends such that < ... > takes up the full width.” Keep
  the dot pill shrink-wrapped when it fits, with only the dots strip scrolling
  when it cannot.

## Pages & features

- `/` — landing page with CTAs, ordered Hero → Install → FAQ pointer → Tools →
  Providers → CTA. Tools render as a registry list (not a card grid) and are
  paginated; the API reference lives on `/docs`.
- `/docs` — terminal showcase (`/docs#terminal`: live xterm.js replay of the
  captured frames plus a screenshot gallery), CLI, environment, HTTP API, AMP
  protocol, configuration.
- **More real screenshots of OnlyBash, using xterm.js.** (2026-12-16, verbatim:
  “Work on the version that is deployed on: https://onlybash.uvwx.ai/ , add
  more screenshots of onlybash using xterm.js etc.”) The landing hero is an
  image gallery of real captures, and `/docs#terminal` adds a live xterm.js
  replay with per-interaction scenes and frame stepping/playback. Frames are
  curated from `evidence/*.ansi` by `scripts/extract-tui-frames.mjs`; paths are
  neutralised (`/home/dev/…`), session/agent/task IDs become `ses_…` etc., local
  ports become `127.0.0.1:PORT`, and the TUI's 256-colour palette is mapped to
  the neutral 16-colour theme (no accent hues). PNGs are rendered through real
  xterm.js at 952×584 (2×) by `scripts/make-tui-shots.mjs` into `public/tui/`
  with `src/data/tui-shots.json`; re-run `npm run tui-shots` whenever scenes
  change. No-JS/SSR readers get the poster screenshot plus an `sr-only`
  transcript of every frame; playback stops under `prefers-reduced-motion`.
- **No Goal scene.** (2026-12-16) The owner asked to remove Goal from docs;
  omit the Goal interaction from `/docs#terminal` and its Markdown export and
  do not show it in the hero gallery.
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
- **Screenshots for review are separate from shipped terminal captures.** Page
  review screenshots stay in `website/screenshots/`; the committed xterm.js
  renders live in `website/public/tui/` and are generated (never hand-edited)
  by `npm run tui-frames && npm run tui-shots`.
- **Terminal captures are sanitised.** No machine user name, session directory
  id, non-loopback IP, local port, or real session/agent/task ID; no non-neutral
  ANSI colour. `scripts/extract-tui-frames.mjs` fails the build if any slips in.
- Keep `README.md` badges in sync with the stack.
- Screenshots for review are written to `website/screenshots/` by
  `npm run shots` (Playwright: all pages × light/dark × desktop/mobile, captured
  viewport-by-viewport, plus an overflow audit and a contact-form test).
- `npm run dev:lan` serves on every interface for remote review.
- Document new configuration in `website/README.md`.
- **Record every new owner instruction in this file.**
