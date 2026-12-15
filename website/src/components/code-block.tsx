"use client";

import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { cn } from "@/lib/utils";

export function CodeBlock({
  code,
  label,
  className,
  prompt = "$",
}: {
  code: string;
  label?: string;
  className?: string;
  prompt?: string;
}) {
  const [copied, setCopied] = useState(false);

  async function copy() {
    try {
      await navigator.clipboard.writeText(code);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    } catch {
      /* clipboard unavailable */
    }
  }

  return (
    <div
      className={cn(
        "group relative w-full min-w-0 overflow-hidden rounded-2xl border border-[var(--code-border)] bg-[var(--code-bg)] shadow-[0_1px_2px_var(--glass-shadow),inset_0_1px_0_var(--glass-highlight)] backdrop-blur-xl",
        className,
      )}
    >
      <div className="flex items-center justify-between gap-3 border-b border-[var(--glass-border-2)] px-4 py-2">
        <div className="flex items-center gap-1.5">
          <span className="size-2.5 rounded-full bg-foreground/15" />
          <span className="size-2.5 rounded-full bg-foreground/15" />
          <span className="size-2.5 rounded-full bg-foreground/10" />
          {label && <span className="ml-2 font-mono text-[11px] text-muted">{label}</span>}
        </div>
        <button
          type="button"
          onClick={copy}
          className="inline-flex items-center gap-1.5 rounded-lg border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-2 py-1 text-[11px] text-muted transition-colors hover:border-foreground/20 hover:text-foreground"
          aria-label="Copy code"
        >
          {copied ? <Check className="size-3" /> : <Copy className="size-3" />}
          {copied ? "Copied" : "Copy"}
        </button>
      </div>
      {/* Scrolls horizontally; the padding lives on the scrolling content, so
          it is visible at both ends instead of only on the left. */}
      <div className="scroll-thin overflow-x-auto">
        <pre className="w-max min-w-full px-4 py-4 text-[13px] leading-6">
        <code className="font-mono">
          {code.split("\n").map((line, i) => (
            <span key={i} className="block">
              <span className="tnum select-none pr-3 text-[var(--code-line)]">{i + 1}</span>
              <span className="text-[var(--code-fg)]">
                {prompt && line.startsWith(prompt) ? (
                  <>
                    <span className="text-[var(--code-dim)]">{prompt}</span>
                    <span className="text-[var(--code-fg)]">{line.slice(prompt.length)}</span>
                  </>
                ) : (
                  line
                )}
              </span>
            </span>
          ))}
        </code>
        </pre>
      </div>
    </div>
  );
}
