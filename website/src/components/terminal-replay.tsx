"use client";

import * as React from "react";
import Image from "next/image";
import { ChevronLeft, ChevronRight, Pause, Play } from "lucide-react";
import "@xterm/xterm/css/xterm.css";
import { cn } from "@/lib/utils";
import { TerminalChrome } from "@/components/terminal-chrome";
import { TUI_COLS, TUI_ROWS, TUI_SCENES, plainFrame, shotFor, type TuiScene } from "@/lib/tui";
import { XTERM_OPTIONS, XTERM_STAGE, XTERM_THEME } from "@/lib/xterm-theme";

/** Logical size of the terminal stage, matching public/tui/*.png. */
const STAGE_WIDTH = XTERM_STAGE.width;
const STAGE_HEIGHT = XTERM_STAGE.height;
/** Below this width the stage keeps its natural size and pans sideways. */
const FIT_MIN_WIDTH = 700;

type XtermTerminal = import("@xterm/xterm").Terminal;

function prefersReducedMotion(): boolean {
  return (
    typeof window !== "undefined" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches
  );
}

/**
 * A live terminal replay rendered with xterm.js. The cpnui registry has no
 * xterm.js component, so xterm.js renders the captured ANSI frames while the
 * registry's image-gallery supplies the screenshot gallery on /docs#terminal.
 *
 * The server HTML and no-JS visitors get the poster screenshot for the
 * selected scene plus the full transcript as text; once hydrated, xterm.js
 * takes over and writes each frame (from evidence/*.ansi) into the terminal.
 */
export function TerminalReplay({
  scenes = TUI_SCENES,
  initialSceneId,
  showScenePicker = true,
  className,
}: {
  scenes?: TuiScene[];
  initialSceneId?: string;
  showScenePicker?: boolean;
  className?: string;
}) {
  const firstScene = scenes.find((s) => s.id === initialSceneId) ?? scenes[0];
  const [sceneId, setSceneId] = React.useState(firstScene.id);
  const scene = scenes.find((s) => s.id === sceneId) ?? firstScene;
  const [frameIndex, setFrameIndex] = React.useState(scene.shot);
  const [playing, setPlaying] = React.useState(false);
  const [ready, setReady] = React.useState(false);
  const [scale, setScale] = React.useState(1);

  const viewportRef = React.useRef<HTMLDivElement>(null);
  const mountRef = React.useRef<HTMLDivElement>(null);
  const termRef = React.useRef<XtermTerminal | null>(null);

  const frame = scene.frames[frameIndex] ?? scene.frames[0];
  const frameCount = scene.frames.length;

  // Load xterm.js in the browser only (it needs DOM APIs), open it once and
  // keep it scaled to the stage.
  React.useEffect(() => {
    let cancelled = false;
    let term: XtermTerminal | null = null;
    let observer: ResizeObserver | null = null;
    let onResize: (() => void) | null = null;

    void (async () => {
      const xterm = await import("@xterm/xterm");
      if (cancelled || !mountRef.current) return;
      const mono = getComputedStyle(document.documentElement)
        .getPropertyValue("--font-geist-mono")
        .trim();
      term = new xterm.Terminal({
        ...XTERM_OPTIONS,
        cols: TUI_COLS,
        rows: TUI_ROWS,
        allowTransparency: false,
        fontFamily: mono
          ? `${mono}, ui-monospace, SFMono-Regular, Menlo, monospace`
          : "ui-monospace, SFMono-Regular, Menlo, monospace",
        theme: XTERM_THEME,
      });
      term.open(mountRef.current);
      termRef.current = term;
      if (!cancelled) setReady(true);

      const viewport = viewportRef.current;
      if (viewport) {
        const update = () => {
          const width = viewport.clientWidth;
          if (width <= 0) return;
          setScale(width >= FIT_MIN_WIDTH ? Math.min(1, width / STAGE_WIDTH) : 1);
        };
        update();
        observer = new ResizeObserver(update);
        observer.observe(viewport);
        onResize = update;
        window.addEventListener("resize", onResize);
      }
    })();

    return () => {
      cancelled = true;
      if (observer) observer.disconnect();
      if (onResize) window.removeEventListener("resize", onResize);
      term?.dispose();
      termRef.current = null;
    };
  }, []);

  // Write the selected frame into the terminal whenever it changes.
  React.useEffect(() => {
    if (!ready || !termRef.current || !frame) return;
    termRef.current.write("\x1bc\x1b[?25l" + frame.lines.join("\r\n"));
  }, [ready, frame]);

  // Play steps through a scene's frames and stops on the last one.
  React.useEffect(() => {
    if (!playing || prefersReducedMotion()) return;
    if (frameIndex >= frameCount - 1) return;
    const timer = window.setTimeout(() => {
      setFrameIndex(frameIndex + 1);
      if (frameIndex + 1 >= frameCount - 1) setPlaying(false);
    }, 1900);
    return () => window.clearTimeout(timer);
  }, [playing, frameIndex, frameCount]);

  function selectScene(next: TuiScene) {
    setPlaying(false);
    setSceneId(next.id);
    setFrameIndex(next.shot);
  }

  function selectFrame(index: number) {
    setPlaying(false);
    setFrameIndex(index);
  }

  function togglePlay() {
    if (playing) {
      setPlaying(false);
      return;
    }
    if (prefersReducedMotion()) {
      selectFrame(Math.max(0, frameCount - 1));
      return;
    }
    setFrameIndex(0);
    setPlaying(true);
  }

  return (
    <div className={cn("min-w-0", className)}>
      {showScenePicker && (
        <div
          role="tablist"
          aria-label="Terminal interactions"
          className="mb-5 flex flex-wrap gap-1.5"
        >
          {scenes.map((s) => {
            const active = s.id === scene.id;
            return (
              <button
                key={s.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => selectScene(s)}
                className={cn(
                  "inline-flex h-8 items-center rounded-full border px-3 text-xs transition-colors",
                  active
                    ? "border-transparent bg-foreground font-medium text-background"
                    : "border-[var(--glass-border-2)] bg-[var(--glass-bg)] text-muted hover:border-foreground/25 hover:text-foreground",
                )}
              >
                {s.label}
              </button>
            );
          })}
        </div>
      )}

      <div className="min-w-0 max-w-full overflow-hidden rounded-2xl border border-[var(--glass-border-3)] bg-[#1d1d1f] shadow-[0_10px_34px_var(--glass-shadow)]">
        <TerminalChrome />

        {/*
          The stage keeps the screenshot's aspect ratio at its natural 952×584
          size. On narrow screens it pans sideways rather than shrinking text
          to an unreadable size. SSR and no-JS show the poster PNG; once
          xterm.js has opened, the live terminal covers it.
        */}
        <div
          ref={viewportRef}
          className="scroll-thin overflow-x-auto bg-[#1d1d1f]"
        >
          <div
            className="relative"
            style={{ width: STAGE_WIDTH * scale, height: STAGE_HEIGHT * scale }}
          >
            <Image
              src={shotFor(scene.id, frameIndex)}
              alt={`${scene.alt} Frame: ${frame?.label ?? scene.frames[0]?.label ?? ""}.`}
              width={STAGE_WIDTH}
              height={STAGE_HEIGHT}
              sizes="(max-width: 768px) 952px, 952px"
              className={cn(
                "block h-full w-full object-contain transition-opacity duration-200",
                ready ? "pointer-events-none opacity-0" : "opacity-100",
              )}
              aria-hidden={ready || undefined}
            />
            <div
              aria-hidden
              className="absolute left-0 top-0 origin-top-left"
              style={{
                width: STAGE_WIDTH,
                height: STAGE_HEIGHT,
                transform: `scale(${scale})`,
                visibility: ready ? "visible" : "hidden",
              }}
            >
              <div
                ref={mountRef}
                className="h-full w-full px-[36px] pb-[24px] pt-[18px] [&_.xterm-viewport]:overflow-hidden [&_.xterm-viewport]:bg-transparent"
              />
            </div>
          </div>
        </div>
      </div>

      <div className="mt-4 flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="min-w-0">
          <p className="text-sm font-medium text-foreground">
            {scene.title}
            {frame && frameCount > 1 && (
              <span className="ml-2 font-mono text-[11px] font-normal text-muted">
                {frame.label}
              </span>
            )}
          </p>
          <p className="mt-1 max-w-xl text-[13px] leading-6 text-muted">
            {scene.caption}
          </p>
        </div>

        {frameCount > 1 && (
          <div className="flex shrink-0 items-center gap-1.5">
            <button
              type="button"
              onClick={() => selectFrame(Math.max(0, frameIndex - 1))}
              disabled={frameIndex === 0}
              aria-label="Previous frame"
              className="grid size-9 place-items-center rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] text-foreground transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
            >
              <ChevronLeft className="size-4" aria-hidden />
            </button>
            <button
              type="button"
              onClick={togglePlay}
              aria-pressed={playing}
              className="inline-flex h-9 items-center gap-1.5 rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] px-3 text-xs text-foreground transition-colors hover:bg-surface"
            >
              {playing ? (
                <Pause className="size-3.5" aria-hidden />
              ) : (
                <Play className="size-3.5" aria-hidden />
              )}
              {playing ? "Pause" : "Play"}
            </button>
            <button
              type="button"
              onClick={() => selectFrame(Math.min(frameCount - 1, frameIndex + 1))}
              disabled={frameIndex === frameCount - 1}
              aria-label="Next frame"
              className="grid size-9 place-items-center rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] text-foreground transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
            >
              <ChevronRight className="size-4" aria-hidden />
            </button>
          </div>
        )}
      </div>

      {frameCount > 1 && (
        <div
          role="group"
          aria-label="Choose a frame"
          className="scroll-thin mt-3 flex gap-2 overflow-x-auto pb-1"
        >
          {scene.frames.map((f, i) => {
            const active = i === frameIndex;
            return (
              <button
                key={f.label}
                type="button"
                aria-label={`Frame ${i + 1}: ${f.label}`}
                aria-pressed={active}
                onClick={() => selectFrame(i)}
                className={cn(
                  "relative aspect-[952/584] w-24 shrink-0 overflow-hidden rounded-lg border-2 transition-all sm:w-28",
                  active
                    ? "border-foreground"
                    : "border-transparent opacity-60 hover:opacity-100",
                )}
              >
                <Image
                  src={shotFor(scene.id, i)}
                  alt=""
                  fill
                  sizes="112px"
                  className="object-cover"
                />
              </button>
            );
          })}
        </div>
      )}

      {/* Full transcript for screen readers and crawlers. */}
      <div className="sr-only">
        <p>{scene.title}</p>
        <p>{scene.caption}</p>
        {scene.frames.map((f) => (
          <div key={f.label}>
            <p>{f.label}</p>
            <pre>{plainFrame(f.lines)}</pre>
          </div>
        ))}
      </div>
    </div>
  );
}
