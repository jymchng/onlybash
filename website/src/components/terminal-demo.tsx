"use client";

import { motion } from "framer-motion";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";

const lines = [
  { text: "$ onlybash -p \"compare MCP and A2A, write report.md\"", tone: "cmd" },
  { text: "● turn 1   bash     rg -l \"MCP|A2A\" docs/", tone: "tool" },
  { text: "              read     docs/api.md", tone: "turn" },
  { text: "              write    report.md", tone: "turn" },
  { text: "✓ done  38.2s · 18.4k tokens · $0.06", tone: "done" },
  { text: "$ onlybash --bg \"run the test suite\"", tone: "cmd" },
  { text: "background ses_01J9F…  research-agent", tone: "ok" },
  { text: "$ onlybash agents", tone: "cmd" },
  { text: "NAME            STATE     MODEL              AGE", tone: "dim" },
  { text: "research-agent  running   claude-sonnet-5-5  12s", tone: "state" },
];

const toneClass: Record<string, string> = {
  cmd: "text-[#f5f5f7]",
  ok: "text-[#f5f5f7]/55",
  dim: "text-[#f5f5f7]/35",
  state: "text-[#f5f5f7]/80",
  turn: "text-[#f5f5f7]/70",
  tool: "text-[#f5f5f7]/90",
  done: "text-[#f5f5f7]",
};

export function TerminalDemo() {
  return (
    <LiquidGlassCard blur="lg" tint="rose" className="w-full rounded-[1.6rem] p-1.5 sm:p-2">
      <div className="overflow-hidden rounded-[1.3rem] bg-[#1d1d1f] shadow-[inset_0_1px_0_rgba(255,255,255,0.12)]">
        <div className="flex items-center justify-between border-b border-white/10 px-4 py-2.5">
          <div className="flex items-center gap-1.5">
            <span className="size-2.5 rounded-full bg-white/25" />
            <span className="size-2.5 rounded-full bg-white/20" />
            <span className="size-2.5 rounded-full bg-white/15" />
          </div>
          <span className="font-mono text-[11px] text-[#f5f5f7]/35">onlybash — session</span>
          <span className="inline-flex items-center gap-1.5 rounded-full border border-white/15 bg-white/5 px-2 py-0.5 text-[10px] text-[#f5f5f7]/55">
            <span className="size-1.5 rounded-full bg-[#f5f5f7]/70" />
            daemon
          </span>
        </div>
        <div className="scroll-thin px-4 py-4 sm:px-5">
          <div className="space-y-1.5 font-mono text-[11.5px] leading-6 sm:text-[12.5px]">
            {/* Above the fold: animate on mount, not on scroll — an
                IntersectionObserver here is a race that can leave the lines
                invisible. */}
            {lines.map((line, i) => (
              <motion.p
                key={i}
                initial={{ opacity: 0 }}
                animate={{ opacity: 1 }}
                transition={{ delay: 0.05 * i, duration: 0.35 }}
                className={toneClass[line.tone]}
              >
                {line.text}
              </motion.p>
            ))}
            <p className="flex items-center gap-2 pt-1 text-[#f5f5f7]/40">
              <span className="text-[#f5f5f7]/70">$</span>
              <span className="inline-block h-4 w-[7px] animate-pulse bg-[#f5f5f7]/70" />
            </p>
          </div>
        </div>
      </div>
    </LiquidGlassCard>
  );
}
