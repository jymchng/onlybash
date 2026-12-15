"use client";

import { useEffect, useRef, useState } from "react";
import { Pager } from "@/components/pager";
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
 * crawlers. The section picker, the Previous/Next buttons and the page dots
 * are the same controls the landing page uses (see components/pager.tsx).
 */
export function DocsPager({ pages }: { pages: DocPage[] }) {
  const [index, setIndex] = useState(0);
  const top = useRef<HTMLDivElement>(null);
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
        top.current?.scrollIntoView({ behavior: "smooth", block: "start" }),
      );
    }
    sync();
    window.addEventListener("hashchange", sync);
    return () => window.removeEventListener("hashchange", sync);
  }, [pages]);

  function go(next: number) {
    const bounded = Math.max(0, Math.min(pages.length - 1, next));
    setIndex(bounded);
    // Keep the URL shareable and consistent with the visible page.
    window.history.replaceState(null, "", `#${pages[bounded].id}`);
    top.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  }

  return (
    <div className="min-w-0">
      {/* Section picker: the title, no numbering. */}
      <nav aria-label="Documentation sections">
        <ol className="flex flex-wrap gap-1.5">
          {pages.map((p, i) => (
            <li key={p.id}>
              <button
                type="button"
                onClick={() => go(i)}
                aria-current={i === index ? "page" : undefined}
                className={cn(
                  "inline-flex h-8 items-center rounded-full border px-3 text-xs transition-colors",
                  i === index
                    ? "border-transparent bg-foreground font-medium text-background"
                    : "border-[var(--glass-border-2)] bg-[var(--glass-bg)] text-muted hover:border-foreground/25 hover:text-foreground",
                )}
              >
                {p.title}
              </button>
            </li>
          ))}
        </ol>
      </nav>

      <div ref={top} className="scroll-mt-28" />
      <article className="mt-6 min-w-0">{page.body}</article>

      <Pager
        page={index}
        pageCount={pages.length}
        onPage={go}
        label="Documentation pages"
      />
    </div>
  );
}
