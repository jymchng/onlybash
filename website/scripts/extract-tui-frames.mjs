// Extracts curated OnlyBash TUI frames from evidence/*.ansi for the website's
// xterm.js replay and screenshots.
//
// The captures record local paths and use the TUI's 256-colour palette. This
// script neutralises the paths and maps the palette onto the site's 16-colour
// terminal theme (white / silver / grey only) so the site never ships a
// machine-specific path or an off-palette accent colour.
//
// Run: `node scripts/extract-tui-frames.mjs` from ./website, then re-run
// `node scripts/make-tui-shots.mjs` to regenerate the PNG screenshots.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const site = join(dirname(fileURLToPath(import.meta.url)), "..");
const repo = join(site, "..");
const COLS = 110;
const ROWS = 19;

function sanitize(s) {
  return s
    .replaceAll("/home/ai-slave3/.claude/jobs/2e9bfe87/tmp/", "/home/dev/")
    .replaceAll("/home/ai-slave3/.onlybash/", "/home/dev/.onlybash/")
    .replaceAll("/home/ai-slave3", "/home/dev")
    .replace(/\b127\.0\.0\.1:\d+/g, "127.0.0.1:PORT")
    .replace(/\b(ses|agt|tsk)_[A-Za-z0-9]+\b/g, "$1_…");
}

/** Maps an SGR sequence from the TUI's 256-colour palette to 16 neutral colours. */
function mapSgr(match, body) {
  if (body === "") return "";
  const parts = body.split(";");
  const out = [];
  for (let i = 0; i < parts.length; ) {
    const p = parts[i];
    if (p === "38" && parts[i + 1] === "5") {
      const n = Number(parts[i + 2]);
      if (n >= 240 && n <= 255) out.push("90"); // dim grey
      else if (n === 42) out.push("97"); // success: bright white
      else if (n === 37) out.push("1"); // selected row: bold
      else if (n === 205 || n === 93 || n === 95) out.push("97");
      else out.push("39");
      i += 3;
      continue;
    }
    if (p === "39") {
      out.push("39");
      i += 1;
      continue;
    }
    if (p === "93" || p === "95" || p === "37") {
      out.push("97");
      i += 1;
      continue;
    }
    if (p === "49") {
      i += 1;
      continue;
    }
    out.push(p);
    i += 1;
  }
  return out.length ? `\x1b[${out.join(";")}m` : "";
}

function sanitizeAnsi(s) {
  return sanitize(s).replace(/\x1b\[([0-9;]*)m/g, mapSgr);
}

function stripAnsi(s) {
  return s.replace(/\x1b\[[0-9;]*[A-Za-z]/g, "");
}

function readEvidence(file) {
  return readFileSync(join(repo, "evidence", file), "utf8").split("\n");
}

/**
 * Builds a frame from inclusive 1-based line ranges. Separator rules (─ / ▔)
 * are normalised to full width so a frame always spans the same columns.
 */
function frame(file, ranges) {
  const raw = readEvidence(file);
  const lines = [];
  for (const [start, end] of ranges) {
    for (let n = start; n <= end; n += 1) {
      let line = (raw[n - 1] ?? "").replace(/\s+$/, "");
      const plain = stripAnsi(line);
      if (plain.trim() && /^[─▔]+$/.test(plain.trim())) {
        line = `\x1b[90m${plain.trim()[0].repeat(COLS)}\x1b[0m`;
      } else {
        line = sanitizeAnsi(line);
      }
      lines.push(line);
    }
  }
  while (lines.length && !stripAnsi(lines[0]).trim()) lines.shift();
  while (lines.length && !stripAnsi(lines[lines.length - 1]).trim()) lines.pop();

  // Collapse consecutive blank lines to one.
  const out = [];
  for (const line of lines) {
    if (!stripAnsi(line).trim()) {
      if (out.length && !stripAnsi(out[out.length - 1]).trim()) continue;
      out.push("");
    } else {
      out.push(line);
    }
  }
  if (out.length > ROWS) throw new Error(`${file} frame is ${out.length} rows, max ${ROWS}`);
  for (const line of out) {
    if (stripAnsi(line).length > COLS) {
      throw new Error(`${file} line is ${stripAnsi(line).length} cols: ${stripAnsi(line).slice(-24)}`);
    }
  }
  return out;
}

const SCENES = [
  {
    id: "subagents",
    label: "Subagents",
    title: "Fan out into parallel subagents",
    caption:
      "Two subagents run at once; the footer lists each agent and its current tool.",
    alt: "OnlyBash terminal: two subagents run sleep commands in parallel, with agent rows in the footer.",
    shot: 0,
    evidence: ["evidence/56-parallel-subagents-mid.ansi"],
    frames: [
      { label: "Parallel run", lines: frame("56-parallel-subagents-mid.ansi", [[13, 22], [36, 43]]) },
    ],
  },
  {
    id: "ask",
    label: "Ask",
    title: "Ask the human, then continue",
    caption:
      "ask_user_question opens a form, collects the answers and returns them to the model.",
    alt: "OnlyBash terminal: the agent asks which library and features to use, the answers are reviewed and submitted, and the agent replies React with Auth and Dark mode.",
    shot: 2,
    evidence: [
      "evidence/36-ask-question-dialog.ansi",
      "evidence/37-ask-review.ansi",
      "evidence/38-ask-answered.ansi",
    ],
    frames: [
      { label: "Question", lines: frame("36-ask-question-dialog.ansi", [[5, 7], [28, 41]]) },
      { label: "Review", lines: frame("37-ask-review.ansi", [[5, 7], [32, 41]]) },
      { label: "Answered", lines: frame("38-ask-answered.ansi", [[5, 17], [38, 41]]) },
    ],
  },
  {
    id: "permissions",
    label: "Permissions",
    title: "Approve sensitive shell commands",
    caption:
      "A sensitive command pauses for approval: allow once, allow for this session, or decline.",
    alt: "OnlyBash terminal: a permission prompt asks whether to run touch c.txt, with Yes, don't ask again, and No options; declining stops the turn and explains what happened.",
    shot: 0,
    evidence: [
      "evidence/64-permission-prompt.ansi",
      "evidence/64-permission-declined.ansi",
    ],
    frames: [
      { label: "Approval prompt", lines: frame("64-permission-prompt.ansi", [[13, 17], [28, 39]]) },
      { label: "Declined", lines: frame("64-permission-declined.ansi", [[13, 21], [36, 39]]) },
    ],
  },
  {
    id: "plan",
    label: "Plan",
    title: "Review a plan before edits",
    caption:
      "exit_plan_mode shows the plan and the choices; approving leaves plan mode and runs the edits.",
    alt: "OnlyBash terminal: Exit_plan_mode shows a plan to append bye to a.txt; after approval the agent edits the file and verifies both lines.",
    shot: 1,
    evidence: ["evidence/65-plan-approval.ansi", "evidence/65-plan-approved.ansi"],
    frames: [
      { label: "Plan review", lines: frame("65-plan-approval.ansi", [[21, 37], [39, 39]]) },
      { label: "Approved", lines: frame("65-plan-approved.ansi", [[18, 35]]) },
    ],
  },
  {
    id: "models",
    label: "Models",
    title: "Pick a provider or model",
    caption:
      "/model lists built-in providers, local servers and discovered models, ready or not configured.",
    alt: "OnlyBash terminal: /model lists my-local with acme-large-2 selected and other providers with their missing keys; after choosing acme-coder-3 the agent replies with that model.",
    shot: 0,
    evidence: [
      "evidence/70-model-picker-discovered.ansi",
      "evidence/71-chat-on-discovered-model.ansi",
    ],
    frames: [
      { label: "Picker", lines: frame("70-model-picker-discovered.ansi", [[17, 32], [38, 39]]) },
      { label: "Switched", lines: frame("71-chat-on-discovered-model.ansi", [[13, 22], [36, 39]]) },
    ],
  },
  {
    id: "skills",
    label: "Skills",
    title: "Skills the project provides",
    caption:
      "/skills lists the SKILL.md files an agent can load, with their mode and token cost.",
    alt: "OnlyBash terminal: the Skills panel lists two project skills, hello and release-notes, with search and token cost.",
    shot: 0,
    evidence: ["evidence/39-skills-panel.ansi"],
    frames: [
      { label: "Skills panel", lines: frame("39-skills-panel.ansi", [[30, 39]]) },
    ],
  },
  {
    id: "mcp",
    label: "MCP",
    title: "MCP servers",
    caption: "/mcp lists configured MCP servers and how to add one from the project or the CLI.",
    alt: "OnlyBash terminal: the MCP servers panel says no MCP servers are configured and shows how to add one.",
    shot: 0,
    evidence: ["evidence/52-mcp-panel.ansi"],
    frames: [
      { label: "MCP panel", lines: frame("52-mcp-panel.ansi", [[27, 35]]) },
    ],
  },
  {
    id: "web",
    label: "Web",
    title: "Search the web and fetch pages",
    caption:
      "web_search returns ranked results; web_fetch pulls a page and the model answers from it.",
    alt: "OnlyBash terminal: web_search returns three result titles and URLs, then web_search and web_fetch read the Go release notes and answer Go 1.27.0.",
    shot: 1,
    evidence: ["evidence/55-web-search.ansi", "evidence/54-web-tools.ansi"],
    frames: [
      { label: "Search results", lines: frame("55-web-search.ansi", [[13, 24], [36, 39]]) },
      { label: "Fetch and answer", lines: frame("54-web-tools.ansi", [[13, 24], [26, 28], [36, 39]]) },
    ],
  },
  {
    id: "shells",
    label: "Background",
    title: "Move a shell to the background",
    caption:
      "Press ctrl+b twice to move a running command into the background, then open its shell panel to read output.",
    alt: "OnlyBash terminal: a foreground command shows the ctrl+b hint, moves to the background with a notice and two shells in the footer, and its shell panel shows status and output.",
    shot: 1,
    evidence: [
      "evidence/43-bg-ctrl-b-hint.ansi",
      "evidence/44-bg-ctrl-b-moved.ansi",
      "evidence/42-bg-shell-page.ansi",
    ],
    frames: [
      { label: "Foreground hint", lines: frame("43-bg-ctrl-b-hint.ansi", [[16, 23], [38, 41]]) },
      { label: "Moved to background", lines: frame("44-bg-ctrl-b-moved.ansi", [[19, 23], [37, 41]]) },
      { label: "Shell panel", lines: frame("42-bg-shell-page.ansi", [[30, 41]]) },
    ],
  },
  {
    id: "messages",
    label: "Messages",
    title: "Message another session",
    caption:
      "send_message lists recipients, sends to another session, and the reply arrives as a message from its agent.",
    alt: "OnlyBash terminal: send_message lists one recipient, sends a question to onlybash-cli and gets 51 back; a later message from onlybash-cli asks for 23 times 4, answered 92.",
    shot: 1,
    evidence: ["evidence/63-sendmessage-smb.ansi", "evidence/66-sendmessage-smb.ansi"],
    frames: [
      { label: "Message a session", lines: frame("63-sendmessage-smb.ansi", [[13, 25], [36, 39]]) },
      { label: "Reply received", lines: frame("66-sendmessage-smb.ansi", [[27, 36], [38, 41]]) },
    ],
  },
  {
    id: "status",
    label: "Status",
    title: "Inspect the session",
    caption:
      "/status summarises the version, session, agent and modes; /usage shows the context window and cost.",
    alt: "OnlyBash terminal: /status lists the version, session, agent and modes, and /usage shows the context window meter, session cost and durations.",
    shot: 0,
    evidence: ["evidence/51-status.ansi", "evidence/51-usage.ansi"],
    frames: [
      { label: "Status panel", lines: frame("51-status.ansi", [[26, 41]]) },
      { label: "Usage panel", lines: frame("51-usage.ansi", [[27, 41]]) },
    ],
  },
  {
    id: "hub",
    label: "Hub",
    title: "Reply from the agents hub",
    caption:
      "A session moved to the background waits in the agents hub; open it, reply, and return to a new session.",
    alt: "OnlyBash terminal: the agents hub lists a session awaiting input, opens a reply composer for onlybash-cli's question, and returns to the new-session prompt.",
    shot: 1,
    evidence: ["evidence/135-hub-reply-one-cursor.ansi"],
    frames: [
      { label: "Agents hub", lines: frame("135-hub-reply-one-cursor.ansi", [[1, 11]]) },
      { label: "Reply composer", lines: frame("135-hub-reply-one-cursor.ansi", [[20, 29]]) },
    ],
  },
];

const ALLOWED_SGR = new Set(["0", "1", "1;7", "7", "39", "90", "97"]);
for (const scene of SCENES) {
  for (const f of scene.frames) {
    for (const line of f.lines) {
      for (const m of line.matchAll(/\x1b\[([0-9;]*)m/g)) {
        if (!ALLOWED_SGR.has(m[1])) {
          throw new Error(`${scene.id} contains non-neutral SGR ${JSON.stringify(m[1])}`);
        }
      }
      if (line.replace(/\x1b\[[0-9;]*m/g, "").includes("\x1b")) {
        throw new Error(`${scene.id} contains a non-SGR escape sequence`);
      }
    }
  }
}
const blob = JSON.stringify({ cols: COLS, rows: ROWS, scenes: SCENES });
for (const [what, pattern] of [
  ["the local user name", /ai-slave3/],
  ["the session directory id", /2e9bfe87/],
  ["a non-loopback IPv4 address", /\b(?!127\.0\.0\.1\b)\d{1,3}(?:\.\d{1,3}){3}\b/],
  ["a local port", /(?:127\.0\.0\.1|localhost):\d+/],
  ["a session, agent or task id", /(?:ses|agt|tsk)_[A-Za-z0-9]{8,}/],
]) {
  if (pattern.test(blob)) throw new Error(`generated frames still contain ${what}`);
}

const target = join(site, "src", "data", "tui-frames.json");
mkdirSync(dirname(target), { recursive: true });
writeFileSync(target, JSON.stringify({ cols: COLS, rows: ROWS, scenes: SCENES }, null, 2) + "\n");
console.log(`extract-tui-frames: ${SCENES.length} scenes → ${target}`);
