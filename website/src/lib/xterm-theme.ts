/**
 * Neutral 16-colour theme for xterm.js: white, silver and grey only, on the
 * same #1d1d1f graphite the terminal window uses everywhere on the site.
 */
export const XTERM_THEME = {
  background: "#1d1d1f",
  foreground: "#f5f5f7",
  cursor: "#1d1d1f",
  cursorAccent: "#f5f5f7",
  selectionBackground: "#3a3a3c",
  black: "#1d1d1f",
  brightBlack: "#a1a1a6",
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
  white: "#f5f5f7",
  brightWhite: "#f5f5f7",
} as const;

/** Options shared by the live xterm.js replay and the screenshot renderer. */
export const XTERM_OPTIONS = {
  fontSize: 14,
  // 1.6 fills the 584px stage (19 rows) exactly, matching public/tui/*.png.
  lineHeight: 1.6,
  letterSpacing: 0,
  scrollback: 0,
  disableStdin: true,
  cursorBlink: false,
  cursorInactiveStyle: "none",
  drawBoldTextInBrightColors: false,
} as const;

/** The terminal stage's logical size in CSS pixels (matches public/tui/*.png). */
export const XTERM_STAGE = {
  width: 952,
  height: 584,
  header: 44,
  paddingX: 36,
  paddingTop: 18,
  paddingBottom: 24,
} as const;
