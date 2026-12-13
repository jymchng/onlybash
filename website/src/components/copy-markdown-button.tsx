"use client";

import { useState } from "react";
import { Check, Copy, FileDown } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * Copies this page's Markdown to the clipboard. The same Markdown is served
 * at /api/markdown/<slug> (linked as "View .md") so any page can be saved,
 * piped into an agent or pasted into a PR.
 */
export type MarkdownSlug =
  | "home"
  | "docs"
  | "contact"
  | "terms"
  | "privacy"
  | "faq"
  | `guides-${string}`;

export function CopyMarkdownButton({
  slug,
  className,
}: {
  slug: MarkdownSlug;
  className?: string;
}) {
  const [copied, setCopied] = useState(false);

  async function copy() {
    try {
      const res = await fetch(`/api/markdown/${slug}`);
      const text = await res.text();
      await navigator.clipboard.writeText(text);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      // Clipboard blocked (e.g. insecure context): open the raw document instead.
      const w = window.open(`/api/markdown/${slug}`, "_blank", "noopener");
      w?.focus();
    }
  }

  return (
    <div className={cn("inline-flex items-center gap-2", className)}>
      <button
        type="button"
        onClick={copy}
        className="inline-flex items-center gap-1.5 rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] px-3 py-1.5 text-xs text-foreground/85 shadow-[0_1px_2px_rgba(0,0,0,0.05)] backdrop-blur-xl transition-colors hover:border-foreground/25 hover:text-foreground"
      >
        {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
        {copied ? "Copied Markdown" : "Copy as Markdown"}
      </button>
      <a
        href={`/api/markdown/${slug}`}
        download={`onlybash-${slug}.md`}
        className="inline-flex items-center gap-1.5 rounded-full border border-transparent px-2.5 py-1.5 text-xs text-muted transition-colors hover:text-foreground"
      >
        <FileDown className="size-3.5" /> .md
      </a>
    </div>
  );
}
