// Link gate: fails if any internal link or #anchor on the site is dead.
//
// Starts the built site (next start) on a free port, crawls every page reachable
// from the home page, and checks that:
//   - every internal <Link> resolves to a page that returns 200, and
//   - every #fragment points at an element with that id on the target page.
//
// Exits non-zero with the offending links, so CI (and `npm run links`) catches
// a dead menu button before it ships.
//
// Run: `npm run links` (builds first if .next is missing).
import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const site = join(dirname(fileURLToPath(import.meta.url)), "..");
const PORT = process.env.LINK_CHECK_PORT ?? "3399";
const BASE = process.env.LINK_CHECK_URL ?? `http://127.0.0.1:${PORT}`;

// Pages to crawl, beyond whatever the home page links to.
const SEED = ["/", "/docs", "/guides", "/faq", "/contact", "/terms", "/privacy"];

function run(command, args, opts = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { cwd: site, stdio: "inherit", ...opts });
    child.on("exit", (code) =>
      code === 0 ? resolve() : reject(new Error(`${command} exited ${code}`)),
    );
    child.on("error", reject);
  });
}

async function waitFor(url, timeoutMs = 60_000) {
  const start = Date.now();
  while (Date.now() - start < timeoutMs) {
    try {
      const res = await fetch(url);
      if (res.ok) return;
    } catch {
      /* not up yet */
    }
    await new Promise((r) => setTimeout(r, 500));
  }
  throw new Error(`server did not start at ${url}`);
}

async function main() {
  let server;
  if (!process.env.LINK_CHECK_URL) {
    if (!existsSync(join(site, ".next"))) {
      console.log("link-check: no build found, running npm run build…");
      await run("npm", ["run", "build"]);
    }
    server = spawn("npx", ["next", "start", "--port", PORT], {
      cwd: site,
      stdio: "ignore",
      detached: true,
    });
    process.on("exit", () => {
      try {
        process.kill(-server.pid);
      } catch {
        /* already gone */
      }
    });
    await waitFor(BASE);
  }

  const browser = await chromium.launch();
  const page = await browser.newPage();

  // Discover pages by crawling internal links from the seeds.
  const known = new Set(SEED);
  const queue = [...SEED];
  const links = []; // { from, href }
  const dead = [];

  while (queue.length) {
    const path = queue.shift();
    await page.goto(BASE + path, { waitUntil: "domcontentloaded", timeout: 30_000 });
    await page.waitForTimeout(250);

    const anchors = await page.evaluate(() =>
      [...document.querySelectorAll("a[href]")].map((a) => ({
        href: a.getAttribute("href"),
        text: (a.textContent || "").trim().slice(0, 40),
      })),
    );

    for (const a of anchors) {
      const href = a.href;
      if (!href || href.startsWith("mailto:") || /^https?:\/\//.test(href)) continue;
      if (!href.startsWith("/")) continue;

      const pathPart = href.split("#")[0];
      const target = pathPart === "" ? path : pathPart;
      links.push({ from: path, href, text: a.text });

      if (!known.has(target)) {
        known.add(target);
        queue.push(target);
      }
    }
  }

  // Verify every collected link and anchor.
  for (const { from, href, text } of links) {
    const [pathPart, hash] = href.split("#");
    const target = pathPart === "" ? from : pathPart;

    const res = await fetch(BASE + target);
    if (!res.ok) {
      dead.push({ from, href, text, why: `HTTP ${res.status}` });
      continue;
    }
    if (hash) {
      // Navigate with the hash so client-side handlers (e.g. the docs pager)
      // can select the section it names before we look for the element.
      await page.goto(`${BASE}${target}#${hash}`, {
        waitUntil: "domcontentloaded",
        timeout: 30_000,
      });
      // The element may only appear once the client hydrates (the docs pager
      // selects a section from the hash in an effect), so wait for it.
      const found = await page
        .waitForFunction((id) => Boolean(document.getElementById(id)), hash, {
          timeout: 5_000,
        })
        .then(() => true)
        .catch(() => false);
      if (!found) dead.push({ from, href, text, why: `no element with id="${hash}"` });
    }
  }

  await browser.close();
  if (server) try { process.kill(-server.pid); } catch { /* gone */ }

  if (dead.length) {
    console.error(`\nlink-check: ${dead.length} dead link(s):`);
    for (const d of dead) {
      console.error(`  ${d.from}  ->  ${d.href}  (${d.why})  [“${d.text}”]`);
    }
    process.exit(1);
  }

  console.log(`link-check: ${links.length} internal links across ${known.size} pages — all resolve.`);
}

main().catch((err) => {
  console.error("link-check failed:", err);
  process.exit(1);
});
