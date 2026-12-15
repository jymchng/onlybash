import Image from "next/image";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";

/**
 * A real capture (evidence/123-subagent-view-matches-main.txt), rendered as
 * an image: it keeps the screenshot and keeps the page's word count low.
 * The alt text carries the content for screen readers and crawlers.
 */
export function TerminalDemo() {
  return (
    <LiquidGlassCard blur="lg" tint="rose" className="w-full rounded-[1.6rem] p-1.5 sm:p-2">
      <Image
        src="/terminal.png"
        alt="A real OnlyBash session: the agent runs ls, reads main.go, sleeps 30s and replies DONE."
        width={1520}
        height={800}
        priority
        className="h-auto w-full rounded-[1.3rem]"
      />
    </LiquidGlassCard>
  );
}
