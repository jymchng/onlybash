// Renders the curated TUI frames (src/data/tui-frames.json) through real
// xterm.js in headless Chromium and writes screenshots to public/tui/.
//
// Each frame is a real product capture taken from evidence/*.ansi — the same
// data the /docs terminal replays live. The PNG is a direct render of the
// xterm.js screen at a fixed size, so the screenshots and the live terminal
// line up pixel for pixel.
//
// Run: `npm run tui-shots` from ./website (after `npm run tui-frames`).
import { chromium } from "playwright";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const site = join(dirname(fileURLToPath(import.meta.url)), "..");
const frames = JSON.parse(readFileSync(join(site, "src/data/tui-frames.json"), "utf8"));
const xtermJs = readFileSync(join(site, "node_modules/@xterm/xterm/lib/xterm.js"), "utf8");
const xtermCss = readFileSync(join(site, "node_modules/@xterm/xterm/css/xterm.css"), "utf8");
const fontB64 = readFileSync(
  join(site, "node_modules/next/dist/next-devtools/server/font/geist-mono-latin.woff2"),
).toString("base64");

const OUT_DIR = join(site, "public/tui");
mkdirSync(OUT_DIR, { recursive: true });

const browser = await chromium.launch();
const context = await browser.newContext({
  viewport: { width: 1200, height: 900 },
  deviceScaleFactor: 2,
});
const page = await context.newPage();

await page.setContent(`<!doctype html><html><head><style>
@font-face{font-family:'Geist Mono';src:url(data:font/woff2;base64,${fontB64}) format('woff2');font-weight:100 900;font-display:block;}
*{box-sizing:border-box}
html,body{margin:0;background:#1d1d1f;}
#stage{width:952px;padding:18px 36px 24px;background:#1d1d1f;}
${xtermCss}
.xterm-viewport{overflow:hidden !important;}
</style></head><body><div id="stage"><div id="term"></div></div></body></html>`);
await page.addScriptTag({ content: xtermJs });
await page.evaluate(
  async ({ cols, rows, fontSize, lineHeight }) => {
    await document.fonts.load(`${fontSize}px "Geist Mono"`, "M");
    await document.fonts.ready;
    const theme = {
      background: "#1d1d1f",
      foreground: "#f5f5f7",
      cursor: "#1d1d1f",
      cursorAccent: "#f5f5f7",
      selectionBackground: "#3a3a3c",
      black: "#1d1d1f",
      brightBlack: "#a1a1a6",
      white: "#f5f5f7",
      brightWhite: "#f5f5f7",
      red: "#f5f5f7",
      brightRed: "#f5f5f7",
      green: "#f5f5f7",
      brightGreen: "#f5f5f7",
      yellow: "#d1d1d6",
      brightYellow: "#f5f5f7",
      blue: "#d1d1d6",
      brightBlue: "#f5f5f7",
      magenta: "#d1d1d6",
      brightMagenta: "#f5f5f7",
      cyan: "#d1d1d6",
      brightCyan: "#f5f5f7",
    };
    const term = new window.Terminal({
      cols,
      rows,
      disableStdin: true,
      cursorBlink: false,
      cursorInactiveStyle: "none",
      scrollback: 0,
      allowTransparency: false,
      fontFamily: "'Geist Mono', ui-monospace, SFMono-Regular, Menlo, monospace",
      fontSize,
      lineHeight,
      letterSpacing: 0,
      drawBoldTextInBrightColors: false,
      theme,
    });
    term.open(document.getElementById("term"));
    window.__term = term;
  },
  { cols: frames.cols, rows: frames.rows, fontSize: 14, lineHeight: 1.6 },
);

const stage = page.locator("#stage");
const size = await stage.boundingBox();
const manifest = { width: Math.round(size.width), height: Math.round(size.height), shots: [] };

for (const scene of frames.scenes) {
  for (let index = 0; index < scene.frames.length; index += 1) {
    const frame = scene.frames[index];
    await page.evaluate(async (lines) => {
      const term = window.__term;
      await new Promise((resolve) =>
        term.write("\x1bc\x1b[?25l" + lines.join("\r\n"), resolve),
      );
    }, frame.lines);
    const file = `${scene.id}-${index}.png`;
    await stage.screenshot({ path: join(OUT_DIR, file) });
    manifest.shots.push({
      file: `/tui/${file}`,
      scene: scene.id,
      frame: index,
      label: frame.label,
    });
  }
}

await browser.close();
writeFileSync(join(site, "src/data/tui-shots.json"), JSON.stringify(manifest, null, 2) + "\n");
console.log(`make-tui-shots: ${manifest.shots.length} screenshots → public/tui/ (${manifest.width}×${manifest.height} @2x)`);
