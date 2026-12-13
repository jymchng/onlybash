"use client";

import { ChevronLeft, ChevronRight } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * The pager used by every paginated list on the site (providers, tools).
 * One implementation, so the controls look and behave the same everywhere.
 */
export function Pager({
  page,
  pageCount,
  onPage,
  label,
  total,
  noun,
}: {
  page: number;
  pageCount: number;
  onPage: (next: number) => void;
  /** Accessible name for the nav, e.g. "Provider pages". */
  label: string;
  /** Items shown. Omit to hide the "N shown" line. */
  total?: number;
  noun?: string;
}) {
  if (pageCount <= 1) return null;

  return (
    <>
      <nav
        aria-label={label}
        className="mt-8 flex flex-wrap items-center justify-center gap-3"
      >
        <button
          type="button"
          onClick={() => onPage(Math.max(0, page - 1))}
          disabled={page === 0}
          className="inline-flex items-center gap-1.5 rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] px-3.5 py-2 text-xs text-foreground transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
        >
          <ChevronLeft className="size-3.5" /> Previous
        </button>

        <div className="flex items-center gap-1">
          {Array.from({ length: pageCount }, (_, i) => (
            <button
              key={i}
              type="button"
              onClick={() => onPage(i)}
              aria-current={i === page ? "page" : undefined}
              aria-label={`Page ${i + 1}`}
              className={cn(
                "grid size-8 place-items-center rounded-full font-mono text-xs transition-colors",
                i === page
                  ? "bg-foreground text-background"
                  : "text-muted hover:bg-foreground/[0.05] hover:text-foreground",
              )}
            >
              {i + 1}
            </button>
          ))}
        </div>

        <button
          type="button"
          onClick={() => onPage(Math.min(pageCount - 1, page + 1))}
          disabled={page === pageCount - 1}
          className="inline-flex items-center gap-1.5 rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] px-3.5 py-2 text-xs text-foreground transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
        >
          Next <ChevronRight className="size-3.5" />
        </button>
      </nav>

      <p className="mt-3 text-center font-mono text-[11px] text-muted/70">
        page {page + 1} of {pageCount}
        {total !== undefined ? ` · ${total} ${noun ?? "shown"}` : ""}
      </p>
    </>
  );
}
