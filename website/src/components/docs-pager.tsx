"use client";

import { useEffect, useState } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";
import { cn } from "@/lib/utils";

export interface DocPage {
  id: string;
  title: string;
  body: React.ReactNode;
}

/**
 * Paginated docs: one section per page instead of one long scroll.
 *
 * The rendered page is one section at a time; the full text is still in the
 * Markdown export (/api/markdown/docs) and reachable one page at a time for
 * crawlers.
 */
export function DocsPager({ pages }: { pages: DocPage[] }) {
  const [index, setIndex] = useState(0);
  const page = pages[index];

  // A hash on the URL (/docs#api) selects the page it names, so deep links
  // such as the header's "API" still land on the right section.
  useEffect(() => {
    function sync() {
      const hash = window.location.hash.replace(/^#/, "");
      if (!hash) return;
      const at = pages.findIndex((p) => p.id === hash);
      if (at >= 0) setIndex(at);
      window.requestAnimationFrame(() =>
        document.getElementById("docs-top")?.scrollIntoView({ behavior: "smooth" }),
      );
    }
    sync();
    window.addEventListener("hashchange", sync);
    return () => window.removeEventListener("hashchange", sync);
  }, [pages]);

  function go(next: number) {
    const bounded = Math.max(0, Math.min(pages.length - 1, next));
    setIndex(bounded);
    if (typeof window !== "undefined") {
      // Keep the URL shareable and consistent with the visible page.
      window.history.replaceState(null, "", `#${pages[bounded].id}`);
      document.getElementById("docs-top")?.scrollIntoView({ behavior: "smooth" });
    }
  }

  return (
    <div className="min-w-0">
      {/* Section tabs */}
      <nav aria-label="Documentation pages">
        <ol className="flex flex-wrap gap-1.5">
          {pages.map((p, i) => (
            <li key={p.id}>
              <button
                type="button"
                onClick={() => go(i)}
                aria-current={i === index ? "page" : undefined}
                className={cn(
                  "rounded-full border px-3 py-1 text-[12px] transition-colors",
                  i === index
                    ? "border-black bg-foreground text-background"
                    : "border-[var(--glass-border-2)] bg-[var(--glass-bg)] text-muted hover:border-foreground/25 hover:text-foreground",
                )}
              >
                <span className="mr-1 font-mono opacity-60">{i + 1}</span>
                {p.title}
              </button>
            </li>
          ))}
        </ol>
      </nav>

      <article id="docs-top" className="mt-6 min-w-0">
        {page.body}
      </article>

      <nav aria-label="Documentation pages" className="mt-8 flex flex-wrap items-center justify-between gap-3">
        <button
          type="button"
          onClick={() => go(index - 1)}
          disabled={index === 0}
          className="inline-flex items-center gap-1.5 rounded-full border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-3.5 py-2 text-xs text-foreground transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
        >
          <ChevronLeft className="size-3.5" /> Previous
        </button>

        <p className="font-mono text-[11px] text-muted">
          page {index + 1} of {pages.length}
        </p>

        <button
          type="button"
          onClick={() => go(index + 1)}
          disabled={index === pages.length - 1}
          className="inline-flex items-center gap-1.5 rounded-full border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-3.5 py-2 text-xs text-foreground transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
        >
          Next <ChevronRight className="size-3.5" />
        </button>
      </nav>
    </div>
  );
}
