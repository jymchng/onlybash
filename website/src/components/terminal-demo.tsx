import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { ImageGallery } from "@/components/ui/image-gallery";
import { TUI_SCENES, shotFor } from "@/lib/tui";

/**
 * The landing hero's terminal window: a gallery of real OnlyBash captures
 * (evidence/*.ansi, rendered through xterm.js to public/tui/*.png). Each
 * thumbnail is a different captured interaction — subagents, ask, permissions,
 * plan, model picker, skills, MCP, web, background shells, messages, status and
 * the agents hub.
 *
 * Alt text carries the content for screen readers and crawlers; the page
 * itself stays image-first and short.
 */
const images = TUI_SCENES.map((scene) => ({
  src: shotFor(scene.id, scene.shot),
  alt: scene.alt,
  label: scene.label,
}));

export function TerminalDemo() {
  return (
    <LiquidGlassCard
      blur="lg"
      tint="rose"
      className="w-full min-w-0 max-w-full rounded-[1.6rem] p-2 sm:p-3"
    >
      <ImageGallery images={images} className="space-y-3" />
    </LiquidGlassCard>
  );
}
