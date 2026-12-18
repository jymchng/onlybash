import framesData from "@/data/tui-frames.json";
import shotsData from "@/data/tui-shots.json";

/** A single captured frame of a terminal scene (ANSI lines for xterm.js). */
export interface TuiFrame {
  label: string;
  lines: string[];
}

/** One real interaction captured from the OnlyBash TUI. */
export interface TuiScene {
  id: string;
  label: string;
  title: string;
  caption: string;
  alt: string;
  /** Frame index featured as the scene's screenshot. */
  shot: number;
  /** Source capture files under evidence/. */
  evidence: string[];
  frames: TuiFrame[];
}

export interface TuiShot {
  file: string;
  scene: string;
  frame: number;
  label: string;
}

export const TUI_COLS = framesData.cols;
export const TUI_ROWS = framesData.rows;
export const TUI_SCENES = framesData.scenes as TuiScene[];

export const TUI_SHOT_WIDTH = shotsData.width;
export const TUI_SHOT_HEIGHT = shotsData.height;
export const TUI_SHOTS = shotsData.shots as TuiShot[];

/** Public path of the xterm-rendered PNG for a scene frame. */
export function shotFor(sceneId: string, frame: number): string {
  return `/tui/${sceneId}-${frame}.png`;
}

/** The frame as plain text (for screen readers and diagnostics). */
export function plainFrame(lines: string[]): string {
  return lines.map((line) => line.replace(/\x1b\[[0-9;]*[A-Za-z]/g, "")).join("\n");
}

/** Alternate text for an image of a scene frame. */
export function frameAlt(scene: TuiScene, frameIndex: number): string {
  const frame = scene.frames[frameIndex];
  return frame ? `${scene.alt} Frame: ${frame.label}.` : scene.alt;
}
