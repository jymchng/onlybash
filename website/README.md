# OnlyBash website

<p align="center">
  <a href="https://github.com/jymchng/onlybash"><img alt="GitHub repo" src="https://img.shields.io/badge/github-jymchng%2Fonlybash-1d1d1f?logo=github&logoColor=white"></a>
  <a href="https://github.com/jymchng/onlybash/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/jymchng/onlybash?style=flat&logo=github&label=stars"></a>
  <a href="https://github.com/jymchng/onlybash/network/members"><img alt="GitHub forks" src="https://img.shields.io/github/forks/jymchng/onlybash?style=flat&logo=github&label=forks"></a>
  <a href="https://github.com/jymchng/onlybash/issues"><img alt="GitHub issues" src="https://img.shields.io/github/issues/jymchng/onlybash?style=flat&logo=github&label=issues"></a>
  <a href="https://github.com/jymchng/onlybash/blob/main/LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-1d1d1f"></a>
  <a href="https://github.com/jymchng/onlybash/commits/main"><img alt="Last commit" src="https://img.shields.io/github/last-commit/jymchng/onlybash?style=flat&label=last%20commit"></a>
</p>

<p align="center">
  <a href="https://nextjs.org"><img alt="Next.js" src="https://img.shields.io/badge/Next.js-16-000000?logo=nextdotjs&logoColor=white"></a>
  <a href="https://react.dev"><img alt="React" src="https://img.shields.io/badge/React-19-087ea4?logo=react&logoColor=white"></a>
  <a href="https://www.typescriptlang.org"><img alt="TypeScript" src="https://img.shields.io/badge/TypeScript-5-3178c6?logo=typescript&logoColor=white"></a>
  <a href="https://tailwindcss.com"><img alt="Tailwind CSS" src="https://img.shields.io/badge/Tailwind_CSS-4-38bdf8?logo=tailwindcss&logoColor=white"></a>
  <a href="https://tanstack.com/query"><img alt="TanStack Query" src="https://img.shields.io/badge/TanStack_Query-5-ff4154?logo=reactquery&logoColor=white"></a>
  <a href="https://www.framer.com/motion/"><img alt="Framer Motion" src="https://img.shields.io/badge/Framer_Motion-12-0055ff?logo=framer&logoColor=white"></a>
</p>

<p align="center">
  <img alt="Palette: white / black / silver" src="https://img.shields.io/badge/palette-white_%C2%B7_black_%C2%B7_silver-e5e5ea">
  <img alt="Mobile first" src="https://img.shields.io/badge/layout-mobile_first-6e6e73">
  <img alt="CORS: allow all" src="https://img.shields.io/badge/CORS-allow_all-a1a1a6">
  <img alt="OG tags" src="https://img.shields.io/badge/Open_Graph-every_page-6e6e73">
  <img alt="Markdown" src="https://img.shields.io/badge/every_page-copy_as_Markdown-1d1d1f">
  <img alt="Accessibility" src="https://img.shields.io/badge/a11y-reduced_motion-6e6e73">
</p>

<p align="center">
  <a href="https://nodejs.org"><img alt="Node" src="https://img.shields.io/badge/node-%E2%89%A522-339933?logo=nodedotjs&logoColor=white"></a>
  <a href="https://www.npmjs.com"><img alt="npm" src="https://img.shields.io/badge/npm-10-cb3837?logo=npm&logoColor=white"></a>
  <a href="https://vercel.com"><img alt="Deploy on Vercel" src="https://img.shields.io/badge/deploy-Vercel-000000?logo=vercel&logoColor=white"></a>
  <a href="https://playwright.dev"><img alt="Playwright" src="https://img.shields.io/badge/tested_with-Playwright-2ead33?logo=playwright&logoColor=white"></a>
  <a href="./REQUIREMENTS.md"><img alt="Requirements" src="https://img.shields.io/badge/requirements-recorded-6e6e73"></a>
  <a href="https://github.com/jymchng/onlybash/pulls"><img alt="PRs welcome" src="https://img.shields.io/badge/PRs-welcome-ff69b4?logo=github"></a>
</p>

The marketing site for **OnlyBash** — autonomous agent infrastructure in Go.
An Agent API over a model-first runtime, wired together by a distributed session
fabric.

> OnlyBash gives a model a shell and a short tool set —
> **bash** (run now / background), **task** (subagent), **send_message**,
> **ask_user_question**, **web_search**, **web_fetch** and the rest — plus a
> sandbox, a metered budget and an editable transcript.

## Pages

| Route | What it is |
| --- | --- |
| `/` | Landing page: headline, terminal capture gallery, install, tools (paginated), providers (paginated), CTA |
| `/docs` | Terminal replay and screenshot gallery (`/docs#terminal`, 12 scenes), CLI reference, environment, HTTP API, AMP protocol, configuration (paginated) |
| `/guides` | Configuration, local providers, new providers, hosted providers |
| `/faq` | Answer-first questions, also at /llms.txt |
| `/contact` | Contact form (**name, email, subject, message**) → Telegram |
| `/terms` | Terms of Service (liability disclaimed to the maximum extent) |
| `/privacy` | Privacy Policy |

Every page has OG/Twitter tags and can be copied as Markdown:
`GET /api/markdown/home`, `GET /api/markdown/docs`.

## Stack

- **Next.js 16** (App Router, `src/`), **React 19**, **TypeScript**
- **The landing page** (`src/app/(home)`) has its own root layout on plain
  design-system files in `public/assets` (`system.css`, motion, layout,
  diagram and moment layers; page CSS in `public/assets/onlybash.css`); no
  Tailwind and no client router there
- **Tailwind CSS 4** for the inner pages (`src/app/(site)`), on the same palette
- **TanStack Query** for the provider list and the contact form
- **xterm.js** (`@xterm/xterm`) replays the captured TUI frames on `/docs#terminal`
- **framer-motion** for the remaining inner-page controls
- **Playwright** for screenshot and layout verification

## Getting started

```bash
cd website
npm install
npm run dev            # http://localhost:3000
npm run dev:lan        # same, bound to 0.0.0.0 for LAN / remote review
```

`npm run dev:lan` serves on every interface. `allowedDevOrigins` lists wildcard
patterns (`*`, `*.*`, `*.*.*`, `*.*.*.*`) so requests from any host or LAN IP
are accepted in development without naming a specific machine.

```bash
npm run build      # production build
npm run lint       # eslint, zero warnings allowed
npm run typecheck  # tsc --noEmit
npm run shots      # page screenshots + overflow audit → ./screenshots
npm run tui-frames # curate evidence/*.ansi → src/data/tui-frames.json
npm run tui-shots  # render those frames with xterm.js → public/tui/*.png + src/data/tui-shots.json
```

The terminal captures are generated from `evidence/*.ansi` (curated by
`scripts/extract-tui-frames.mjs`, sanitised to neutral paths, IDs and palette)
and rendered pixel-for-pixel through xterm.js at 952×584 by
`scripts/make-tui-shots.mjs`. `npm run dev`, `npm run build` and
`npm run typecheck` re-run the frames extraction first; re-run `npm run tui-shots`
after editing the scene list so the committed PNGs and `tui-shots.json` match.

## Configuration

| Variable | Purpose |
| --- | --- |
| `NEXT_PUBLIC_SITE_URL` | Canonical origin used in metadata/OG (default `https://onlybash.uvwx.ai`) |
| `CORS_ORIGIN` | `Access-Control-Allow-Origin` for `/api/*` (default `*`) |
| `TELEGRAM_BOT_TOKEN` | Bot token used by `POST /api/contact` |
| `TELEGRAM_CHAT_ID` | Chat that receives contact messages |

Create a bot with [@BotFather](https://t.me/BotFather), send it a message, then
read `chat.id` from `https://api.telegram.org/bot<token>/getUpdates`.

Without Telegram credentials the contact endpoint still validates and accepts
submissions, logging that delivery was skipped — the UI never leaks
configuration state.

## API routes

| Route | Description |
| --- | --- |
| `GET /api/providers` | Provider catalogue, generated from `internal/config/defaults/providers.json` |
| `GET /api/markdown/home` | The landing page as Markdown |
| `GET /api/markdown/docs` | The docs page as Markdown |
| `POST /api/contact` | Validated contact form → Telegram |

All `/api/*` responses send `Access-Control-Allow-Origin: *`.

## Design notes

- **Style:** the Refero "Museum gallery in soft daylight" style. Fog-white
  `#f5f5f7` ground, white surfaces, ink `#1d1d1f`, `#0071e3` for the one
  filled action, `#0066cc` for links; the system face (SF Pro on Apple
  devices, Geist elsewhere), headlines at 600; pill buttons; sections parted
  by ground tints, no shadows. Light only.
- **Rhythm:** every section is as tall as its content, 64–96px apart.
- **Logos:** the OnlyBash mark beside the name; provider and platform logos
  are the real marks in their own colours (violet ones in ink), from
  `public/assets/icons` with `icons-credits.json`.
- **Motion:** the hero enters once, buttons and links answer the pointer, the
  "no workflow" statement highlights word by word, the daemon diagram pulses;
  all of it rests under `prefers-reduced-motion`, and the page reads in full
  without JavaScript.
- **Copy buttons** are a clipboard icon with an accessible name, never the
  word "Copy".
- **Screenshots:** `screenshots/gallery-redesign/`.

## Requirements

Owner instructions are recorded in [`REQUIREMENTS.md`](./REQUIREMENTS.md) and
must be updated whenever a new instruction is given.

## License

Apache-2.0 — see [the repository license](../LICENSE).
