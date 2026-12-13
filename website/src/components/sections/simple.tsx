"use client";

import { useState } from "react";
import { Reveal, RevealGroup, RevealItem } from "@/components/reveal";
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
 * Every tool a OnlyBash agent can have, taken from
 * internal/runtime/tools.go. Some are conditional; the `when` field says so,
 * so a reader knows why their agent may not show one.
 */
const tools = [
  {
    name: "bash",
    when: "always",
    detail: "Run a shell command now, or background it and read the output later.",
    glyph: "bash",
  },
  {
    name: "shell_output",
    when: "always",
    detail: "Read the output of a command that is still running in the background.",
    glyph: "bash",
  },
  {
    name: "kill_shell",
    when: "always",
    detail: "Stop a backgrounded command.",
    glyph: "bash",
  },
  {
    name: "transcript",
    when: "always",
    detail: "Read, prune or rewrite the model's own working memory.",
    glyph: "trace",
  },
  {
    name: "task",
    when: "delegation",
    detail: "Spawn a subagent with its own workspace, task and halved budget.",
    glyph: "orbit",
  },
  {
    name: "send_message",
    when: "fabric",
    detail: "Deliver a message to another session, on this machine or another.",
    glyph: "trace",
  },
  {
    name: "ask_user_question",
    when: "interactive",
    detail: "Pause and ask a human instead of guessing.",
    glyph: "shimmer",
  },
  {
    name: "exit_plan_mode",
    when: "interactive",
    detail: "Leave planning and start executing.",
    glyph: "orbit",
  },
  {
    name: "web_search",
    when: "web tools on",
    detail: "Search the web when a task needs it.",
    glyph: "orbit",
  },
  {
    name: "web_fetch",
    when: "web tools on",
    detail: "Fetch a URL and read it. Off when ONLYBASH_DISABLE_WEB_FETCH is set.",
    glyph: "trace",
  },
  {
    name: "skill",
    when: "skills present",
    detail: "Load a SKILL.md the project or user provides.",
    glyph: "shimmer",
  },
  {
    name: "auto_memory",
    when: "auto-memory on",
    detail: "Read or save learned project notes for future sessions.",
    glyph: "bash",
  },
  {
    name: "structured_output",
    when: "--json-schema",
    detail: "Return the run's answer as JSON matching a supplied schema.",
    glyph: "trace",
  },
  {
    name: "finish",
    when: "guided mode",
    detail: "End the run with a final answer.",
    glyph: "orbit",
  },
  {
    name: "read / write / edit",
    when: "off by default",
    detail: "Direct file tools. The agent edits files with bash unless these are enabled.",
    glyph: "bash",
  },
  {
    name: "mcp__<server>__<tool>",
    when: "MCP servers",
    detail: "Every tool from every configured MCP server, prefixed by server.",
    glyph: "shimmer",
  },
] as const;

function Glyph({ kind }: { kind: (typeof tools)[number]["glyph"] }) {
  const common = "flex h-7 items-center text-foreground";
  switch (kind) {
    case "bash":
      return <RuntimeHeartbeat className={common} />;
    case "orbit":
      return <ToolOrbitIndicator className={common} />;
    case "shimmer":
      return <TokenStreamShimmer className={`${common} w-10`} />;
    default:
      return <TracePathDraw className={`${common} w-11`} />;
  }
}

const PER_PAGE = 6;

export function SimpleSection() {
  const [page, setPage] = useState(0);
  const pageCount = Math.max(1, Math.ceil(tools.length / PER_PAGE));
  const currentPage = Math.min(page, pageCount - 1);
  const pageItems = tools.slice(
    currentPage * PER_PAGE,
    currentPage * PER_PAGE + PER_PAGE,
  );

  return (
    <section id="tools" className="scroll-mt-28 px-4 py-10 sm:px-6">
      <div className="mx-auto max-w-6xl">
        <Reveal>
          <SectionHeading
            eyebrow="Tools"
            title={
              <>
                The whole set. <span className="text-gradient">Nothing hidden.</span>
              </>
            }
            description="Every tool an OnlyBash agent can have. Which ones appear depends on your settings: delegation, the fabric, web tools, skills and MCP servers each add their own."
          />
        </Reveal>

        {/* Keyed on the page so the reveal re-runs: the group's whileInView
            observer fires once, so items mounted later would stay hidden. */}
        <RevealGroup
          key={currentPage}
          className="mt-8 grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3"
          stagger={0.04}
        >
          {pageItems.map((t) => (
            <RevealItem key={t.name}>
              <div data-parallax>
                <LiquidGlassCard data-magnetic className="flex h-full flex-col p-4">
                  <div className="flex items-start justify-between gap-2">
                    <Glyph kind={t.glyph} />
                    <span className="shrink-0 rounded-full border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-2 py-0.5 text-[10px] text-muted">
                      {t.when}
                    </span>
                  </div>
                  <p className="mt-2 break-words font-mono text-[12.5px] font-medium text-foreground">
                    {t.name}
                  </p>
                  <p className="mt-1 text-[12px] leading-5 text-muted">{t.detail}</p>
                </LiquidGlassCard>
              </div>
            </RevealItem>
          ))}
        </RevealGroup>

        <Pager
          page={currentPage}
          pageCount={pageCount}
          onPage={setPage}
          label="Tool pages"
          total={tools.length}
          noun="tools"
        />
      </div>
    </section>
  );
}
