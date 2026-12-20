"use client";

import { useState } from "react";
import { Check, Clipboard } from "lucide-react";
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
  const text = dedentTail(code);

  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    } catch {
      /* clipboard unavailable */
    }
  }

  return (
    <div
      className={cn(
        "group relative w-full min-w-0 overflow-hidden rounded-[18px] border border-[var(--code-border)] bg-[var(--code-bg)]",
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
          className="-my-1 -mr-2 grid size-8 place-items-center rounded-full text-muted transition-colors hover:bg-foreground/[0.06] hover:text-foreground"
          aria-label={copied ? "On the clipboard" : "Put the code on the clipboard"}
          title={copied ? "On the clipboard" : "To clipboard"}
        >
          {copied ? <Check className="size-4 text-[#1a7f37]" /> : <Clipboard className="size-4" />}
        </button>
      </div>
      {/* Scrolls horizontally; the padding lives on the scrolling content, so
          it is visible at both ends instead of only on the left. */}
      <div className="scroll-thin overflow-x-auto">
        <pre className="w-max min-w-full px-4 py-4 text-[13px] leading-6">
        <code className="font-mono">
          {text.split("\n").map((line, i) => (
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

/**
 * Template literals in JSX carry the source's indentation on every line after
 * the first. Strip the shared indent of those lines so the block (and what
 * lands on the clipboard) reads as typed.
 */
function dedentTail(code: string): string {
  const lines = code.split("\n");
  const tail = lines.slice(1).filter((l) => l.trim() !== "");
  if (tail.length === 0 || /^\s/.test(lines[0])) return code;
  const indent = Math.min(...tail.map((l) => l.match(/^ */)![0].length));
  if (indent === 0) return code;
  return [lines[0], ...lines.slice(1).map((l) => l.slice(Math.min(indent, l.match(/^ */)![0].length)))].join("\n");
}
