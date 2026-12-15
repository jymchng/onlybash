"use client";

import { ChevronLeft, ChevronRight } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * The pager used by every paginated list on the site (providers, tools).
 *
 * Page positions are rendered as cpnui `glass-page-dots`-style dots: a
 * frosted pill holding a small dot per page, the current one stretched into a
 * gradient pill. Previous/Next are icon-only buttons. One implementation, so
 * the controls look and behave the same everywhere.
 */
export function Pager({
  page,
  pageCount,
  onPage,
  label,
}: {
  page: number;
  pageCount: number;
  onPage: (next: number) => void;
  /** Accessible name for the nav, e.g. "Provider pages". */
  label: string;
}) {
  if (pageCount <= 1) return null;

  return (
    <nav
      aria-label={label}
      className="mt-8 flex flex-wrap items-center justify-center gap-3"
    >
      <button
        type="button"
        onClick={() => onPage(Math.max(0, page - 1))}
        disabled={page === 0}
        aria-label="Previous page"
        className="grid size-9 place-items-center rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] text-foreground backdrop-blur-xl transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
      >
        <ChevronLeft className="size-4" />
      </button>

      {/* glass-page-dots: a frosted pill of dots; the active dot stretches
          into a gradient bar. */}
      <div
        role="group"
        aria-label={label}
        className="inline-flex max-w-full items-center gap-2 rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] px-3 py-2 backdrop-blur-xl"
      >
        {Array.from({ length: pageCount }, (_, i) => (
          <button
            key={i}
            type="button"
            aria-label={`Page ${i + 1}`}
            aria-current={i === page ? "page" : undefined}
            onClick={() => onPage(i)}
            className={cn(
              "h-2 rounded-full transition-all duration-300 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-foreground/40 focus-visible:ring-offset-2 focus-visible:ring-offset-background",
              i === page
                ? "w-7 bg-gradient-to-r from-foreground/70 via-foreground to-foreground/70 shadow-[0_0_10px_rgba(0,0,0,0.18)]"
                : "w-2 bg-foreground/25 hover:bg-foreground/50",
            )}
          />
        ))}
      </div>

      <button
        type="button"
        onClick={() => onPage(Math.min(pageCount - 1, page + 1))}
        disabled={page === pageCount - 1}
        aria-label="Next page"
        className="grid size-9 place-items-center rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] text-foreground backdrop-blur-xl transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
      >
        <ChevronRight className="size-4" />
      </button>
    </nav>
  );
}
