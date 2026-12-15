"use client";

import { useState } from "react";
import { Reveal } from "@/components/reveal";
import { Pager } from "@/components/pager";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { SectionHeading } from "@/components/section-heading";
import {
  RuntimeHeartbeat,
  ToolOrbitIndicator,
  TokenStreamShimmer,
  TracePathDraw,
} from "@/components/motion/agentic-motion";

/**
 * Every tool an OnlyBash agent can have, taken from
 * internal/runtime/tools.go. Some are conditional; the `when` field says so,
 * so a reader knows why their agent may not show one. What each tool does is
 * one page away on /docs#tools.
 */
const tools = [
  { name: "bash", when: "always", glyph: "bash" },
  { name: "shell_output", when: "always", glyph: "bash" },
  { name: "kill_shell", when: "always", glyph: "bash" },
  { name: "transcript", when: "always", glyph: "trace" },
  { name: "todo_write", when: "always", glyph: "trace" },
  { name: "task", when: "delegation", glyph: "orbit" },
  { name: "send_message", when: "fabric", glyph: "trace" },
  { name: "ask_user_question", when: "interactive", glyph: "shimmer" },
  { name: "exit_plan_mode", when: "interactive", glyph: "orbit" },
  { name: "web_search", when: "web tools", glyph: "orbit" },
  { name: "web_fetch", when: "web tools", glyph: "trace" },
  { name: "skill", when: "skills present", glyph: "shimmer" },
  { name: "auto_memory", when: "auto-memory on", glyph: "bash" },
  { name: "structured_output", when: "--json-schema", glyph: "trace" },
  { name: "finish", when: "guided mode", glyph: "orbit" },
  { name: "read · write · edit", when: "off by default", glyph: "bash" },
  { name: "mcp__<server>__<tool>", when: "MCP servers", glyph: "shimmer" },
] as const;

function Glyph({ kind }: { kind: (typeof tools)[number]["glyph"] }) {
  const common = "flex h-5 items-center text-foreground/70";
  switch (kind) {
    case "bash":
      return <RuntimeHeartbeat className={common} />;
    case "orbit":
      return <ToolOrbitIndicator className={common} />;
    case "shimmer":
      return <TokenStreamShimmer className={`${common} w-8`} />;
    default:
      return <TracePathDraw className={`${common} w-9`} />;
  }
}

const PER_PAGE = 9;

export function SimpleSection() {
  const [page, setPage] = useState(0);
  const pageCount = Math.max(1, Math.ceil(tools.length / PER_PAGE));
  const currentPage = Math.min(page, pageCount - 1);
  const start = currentPage * PER_PAGE;
  const pageItems = tools.slice(start, start + PER_PAGE);

  return (
    <section id="tools" className="scroll-mt-28 px-4 py-10 sm:px-6">
      <div className="mx-auto max-w-3xl">
        <Reveal>
          <SectionHeading
            title={
              <>
                The whole set.{" "}
                <span className="text-headline-muted">Nothing hidden.</span>
              </>
            }
            description="Every tool an agent can call. Settings decide which ones it is offered."
          />
        </Reveal>

        <Reveal>
          {/* A registry, not a card grid: one row per tool, so the list stays
              scannable and the page stays short. */}
          <LiquidGlassCard className="mt-8 overflow-hidden p-0" sheen={false}>
            <ul className="divide-y divide-[var(--glass-border-2)]">
              {pageItems.map((t) => (
                <li
                  key={t.name}
                  className="flex items-center gap-3 px-4 py-3 sm:px-5"
                >
                  <Glyph kind={t.glyph} />
                  <span className="min-w-0 flex-1 truncate font-mono text-[13px] text-foreground">
                    {t.name}
                  </span>
                  <span className="shrink-0 text-[11px] text-muted">
                    {t.when}
                  </span>
                </li>
              ))}
            </ul>
          </LiquidGlassCard>
        </Reveal>

        <Pager
          page={currentPage}
          pageCount={pageCount}
          onPage={setPage}
          label="Tool pages"
        />

        <p className="mt-2 text-center">
          <a
            href="/docs#tools"
            className="inline-flex h-10 items-center text-xs text-foreground underline decoration-foreground/30 underline-offset-2"
          >
            What each tool does
          </a>
        </p>
      </div>
    </section>
  );
}
