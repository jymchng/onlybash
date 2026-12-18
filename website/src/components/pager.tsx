"use client";

import { ChevronLeft, ChevronRight } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * The pager used by every paginated list on the site (providers, tools, docs).
 *
 * Page positions are rendered as cpnui `glass-page-dots`-style dots: a
 * frosted pill holding a small dot per page, the current one stretched into a
 * pill. Previous/Next are icon-only buttons. One implementation, so the
 * controls look and behave the same everywhere.
 *
 * Each dot's visible mark is 8px, but its button is a 24px target (WCAG 2.5.8)
 * so it can be tapped without hunting.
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

  const visiblePages = Array.from({ length: pageCount }, (_, index) => index);

  function selectPage(next: number) {
    onPage(next);
  }

  return (
    <nav
      aria-label={label}
      className="mx-auto mt-8 flex w-fit max-w-full flex-nowrap items-center justify-center gap-2"
    >
      <button
        type="button"
        onClick={() => selectPage(Math.max(0, page - 1))}
        disabled={page === 0}
        aria-label="Previous page"
        className="grid size-10 shrink-0 place-items-center rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] text-foreground backdrop-blur-xl transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
      >
        <ChevronLeft className="size-4" />
      </button>

      {/* glass-page-dots: a frosted pill of dots; the active dot stretches
          into a bar. The pill's own padding gives each dot a comfortable
          target. */}
      <div
        role="group"
        aria-label={label}
        className="mx-auto flex min-w-0 max-w-full flex-none items-center gap-1 overflow-x-auto rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] px-2 py-2 backdrop-blur-xl"
      >
        <div className="mx-auto flex w-max flex-none items-center gap-1">
          {visiblePages.map((i) => (
            <button
              key={i}
              type="button"
              aria-label={`Page ${i + 1}`}
              aria-current={i === page ? "page" : undefined}
              onClick={() => selectPage(i)}
              className="group grid h-6 min-w-6 place-items-center rounded-full px-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-foreground/40 focus-visible:ring-offset-2 focus-visible:ring-offset-background"
            >
              <span
                className={cn(
                  "h-2 rounded-full transition-all duration-300",
                  i === page
                    ? "w-6 bg-foreground"
                    : "w-2 bg-foreground/25 group-hover:bg-foreground/50",
                )}
              />
            </button>
          ))}
        </div>
      </div>

      <button
        type="button"
        onClick={() => selectPage(Math.min(pageCount - 1, page + 1))}
        disabled={page === pageCount - 1}
        aria-label="Next page"
        className="grid size-10 shrink-0 place-items-center rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] text-foreground backdrop-blur-xl transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
      >
        <ChevronRight className="size-4" />
      </button>
    </nav>
  );
}
