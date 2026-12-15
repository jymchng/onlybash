"use client";

import { Fragment } from "react";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { CodeBlock } from "@/components/code-block";
import { AlertTriangle, Info, Lightbulb } from "lucide-react";
import { cn } from "@/lib/utils";
import type { GuideBlock } from "@/lib/guides";

/** Renders `code`, **bold** and plain text from a guide string. */
function Inline({ text }: { text: string }) {
  const parts = text.split(/(`[^`]+`|\*\*[^*]+\*\*)/g).filter(Boolean);
  return (
    <>
      {parts.map((part, i) => {
        if (part.startsWith("`") && part.endsWith("`")) {
          return (
            <code
              key={i}
              className="rounded bg-foreground/[0.06] px-1.5 py-0.5 font-mono text-[0.86em] text-foreground"
            >
              {part.slice(1, -1)}
            </code>
          );
        }
        if (part.startsWith("**") && part.endsWith("**")) {
          return (
            <strong key={i} className="font-semibold text-foreground">
              {part.slice(2, -2)}
            </strong>
          );
        }
        return <Fragment key={i}>{part}</Fragment>;
      })}
    </>
  );
}

/**
 * Callouts are told apart by weight, not hue: the palette is black, white,
 * silver and grey, so a warning is the solid surface with a heavier border and
 * the icon carries the difference.
 */
const calloutStyle = {
  note: {
    icon: Info,
    wrap: "border-[var(--glass-border-2)] bg-[var(--glass-bg)]",
    label: "Note",
  },
  warn: {
    icon: AlertTriangle,
    wrap: "border-[var(--foreground)]/25 bg-[var(--surface-alt)]",
    label: "Important",
  },
  tip: {
    icon: Lightbulb,
    wrap: "border-[var(--glass-border-3)] bg-[var(--glass-bg-3)]",
    label: "Tip",
  },
} as const;

export function GuideBody({ blocks }: { blocks: GuideBlock[] }) {
  return (
    <div className="space-y-5">
      {blocks.map((b, i) => {
        switch (b.kind) {
          case "h2":
            return (
              <h2
                key={i}
                className="scroll-mt-28 pt-6 font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.02em] text-foreground"
              >
                {b.text}
              </h2>
            );
          case "h3":
            return (
              <h3 key={i} className="pt-2 text-base font-semibold text-foreground">
                {b.text}
              </h3>
            );
          case "p":
            return (
              <p key={i} className="text-[15px] leading-7 text-muted">
                <Inline text={b.text} />
              </p>
            );
          case "code":
            return <CodeBlock key={i} code={b.code} label={b.label} prompt="" />;
          case "table":
            return (
              <LiquidGlassCard key={i} className="overflow-hidden p-0" sheen={false}>
                <div className="scroll-thin overflow-x-auto">
                  <table className="w-full text-left text-sm">
                    <thead>
                      <tr className="border-b border-[var(--glass-border-2)] text-[11px] uppercase tracking-[0.12em] text-muted">
                        {b.head.map((h) => (
                          <th key={h} className="px-4 py-3 font-medium">
                            {h}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {b.rows.map((row) => (
                        <tr
                          key={row.join("|")}
                          className="border-b border-[var(--glass-border-2)] last:border-0"
                        >
                          {row.map((cell, ci) => (
                            <td
                              key={ci}
                              className={cn(
                                "px-4 py-2.5 align-top text-[13px] text-muted",
                                ci === 0 && "whitespace-nowrap",
                              )}
                            >
                              <Inline text={cell} />
                            </td>
                          ))}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </LiquidGlassCard>
            );
          case "list":
            return (
              <ol
                key={i}
                className={cn(
                  "space-y-2 text-[15px] leading-7 text-muted",
                  b.ordered ? "list-decimal pl-6" : "list-disc pl-6",
                )}
              >
                {b.items.map((item) => (
                  <li key={item} className="pl-1 marker:text-muted">
                    <Inline text={item} />
                  </li>
                ))}
              </ol>
            );
          case "callout": {
            const s = calloutStyle[b.tone];
            return (
              <div key={i} className={cn("flex gap-3 rounded-2xl border p-4", s.wrap)}>
                <s.icon
                  aria-hidden
                  className="mt-0.5 size-4 shrink-0 text-foreground"
                />
                <div className="min-w-0">
                  <p className="text-sm font-medium text-foreground">
                    {b.title ?? s.label}
                  </p>
                  <p className="mt-1 text-sm leading-6 text-foreground">
                    <Inline text={b.text} />
                  </p>
                </div>
              </div>
            );
          }
        }
      })}
    </div>
  );
}
