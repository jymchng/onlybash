"use client";

import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { providers as staticProviders, apiLabel } from "@/lib/providers";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { SectionHeading } from "@/components/section-heading";
import { cn } from "@/lib/utils";
import { ChevronLeft, ChevronRight, Search } from "lucide-react";
import { Reveal, RevealGroup, RevealItem } from "@/components/reveal";

interface ApiProvider {
  name: string;
  title: string;
  api: string;
  baseUrl: string | null;
  auth: string;
  keyEnv: string[];
  models: string[];
}

const filters = ["all", "hosted", "local"] as const;
type Filter = (typeof filters)[number];

const PER_PAGE = 6;

export function ProvidersSection() {
  const [filter, setFilter] = useState<Filter>("all");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(0);
  // Filter/search changes reset the page at the source, not in an effect.
  const [lastFilter, setLastFilter] = useState<{ filter: Filter; query: string }>({ filter: "all", query: "" });

  const { data } = useQuery<{ providers: ApiProvider[] }>({
    queryKey: ["providers"],
    queryFn: async () => {
      const res = await fetch("/api/providers");
      if (!res.ok) throw new Error("unavailable");
      return res.json();
    },
  });

  const list = useMemo(() => {
    const source = data?.providers ?? [];
    return source
      .map((p) => ({
        ...p,
        auth: p.auth,
        api: p.api,
        keyEnv: p.keyEnv,
        models: p.models,
      }))
      .filter((p) => {
        if (filter === "local" && p.auth !== "none") return false;
        if (filter === "hosted" && p.auth === "none") return false;
        if (!query) return true;
        const q = query.toLowerCase();
        return (
          p.name.includes(q) ||
          p.title.toLowerCase().includes(q) ||
          p.models.some((m) => m.includes(q))
        );
      });
  }, [data, filter, query]);

  const total = data?.providers.length ?? staticProviders.length;

  if (lastFilter.filter !== filter || lastFilter.query !== query) {
    setLastFilter({ filter, query });
    setPage(0);
  }

  const pageCount = Math.max(1, Math.ceil(list.length / PER_PAGE));
  const currentPage = Math.min(page, pageCount - 1);
  const pageItems = list.slice(currentPage * PER_PAGE, currentPage * PER_PAGE + PER_PAGE);

  return (
    <section id="providers" className="scroll-mt-28 px-4 py-20 sm:px-6">
      <div className="mx-auto max-w-6xl">
        <Reveal>
        <div className="flex flex-col gap-6 lg:flex-row lg:items-end lg:justify-between">
          <SectionHeading
            eyebrow="Providers"
            title={
              <>
                {total} built-in providers.{" "}
                <span className="text-gradient">Bring your own.</span>
              </>
            }
            description="Each provider is an entry in settings.json with an api, a baseUrl and its key. Built-ins ship as data — add or override them the same way."
          />
          <div className="flex flex-wrap items-center gap-2">
            <div className="flex rounded-full border border-[var(--glass-border-2)] bg-[var(--glass-bg)] p-1 backdrop-blur-xl">
              {filters.map((f) => (
                <button
                  key={f}
                  type="button"
                  onClick={() => setFilter(f)}
                  aria-pressed={filter === f}
                  className={cn(
                    "rounded-full px-3 py-1 text-xs capitalize transition-colors",
                    filter === f
                      ? "bg-foreground text-background"
                      : "text-muted hover:text-foreground",
                  )}
                >
                  {f}
                </button>
              ))}
            </div>
            <label className="flex items-center gap-2 rounded-full border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-3 py-1.5 backdrop-blur-xl">
              <Search className="size-3.5 text-muted/70" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Filter providers or models…"
                className="w-44 bg-transparent text-xs text-foreground outline-none placeholder:text-muted/70"
              />
            </label>
          </div>
        </div>
        </Reveal>

        {/* Keyed on the page and filter so the reveal re-runs: the group's
            whileInView observer fires once, so items mounted later (page 2+)
            would otherwise stay at opacity 0. */}
        <RevealGroup
          key={`${filter}:${query}:${currentPage}`}
          className="mt-10 grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3"
          stagger={0.04}
        >
          {pageItems.map((p) => (
            <RevealItem key={p.name}>
            <LiquidGlassCard
              className="flex h-full flex-col p-4"
              tint={p.auth === "none" ? "blue" : "neutral"}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <h3 className="truncate text-sm font-medium text-foreground">{p.title}</h3>
                  <p className="truncate font-mono text-[11px] text-muted/70">{p.name}</p>
                </div>
                <span
                  className={cn(
                    "shrink-0 rounded-full border px-2 py-0.5 text-[10px]",
                    p.auth === "none"
                      ? "border-[var(--glass-border-2)] bg-surface-alt text-foreground/85"
                      : p.auth === "chatgpt-oauth"
                        ? "border-black bg-foreground text-background"
                        : "border-[var(--glass-border-2)] bg-[var(--glass-bg)] text-muted",
                  )}
                >
                  {p.auth === "none"
                    ? "local"
                    : p.auth === "chatgpt-oauth"
                      ? "oauth"
                      : "key"}
                </span>
              </div>

              <p className="mt-3 font-mono text-[10.5px] text-muted">{apiLabel(p.api as never)}</p>

              <div className="mt-3 flex flex-wrap gap-1">
                {(p.models.length ? p.models : ["live discovery"]).slice(0, 4).map((m) => (
                  <span
                    key={m}
                    className="rounded-md border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-1.5 py-0.5 font-mono text-[10px] text-muted"
                  >
                    {m}
                  </span>
                ))}
                {p.models.length > 4 && (
                  <span className="rounded-md border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-1.5 py-0.5 font-mono text-[10px] text-muted/70">
                    +{p.models.length - 4}
                  </span>
                )}
              </div>

              <div className="mt-auto flex items-center justify-between gap-2 pt-4">
                <span className="truncate font-mono text-[10px] text-muted/70">
                  {p.baseUrl ?? "custom baseUrl"}
                </span>
                <span className="shrink-0 font-mono text-[10px] text-muted">
                  {p.auth === "chatgpt-oauth"
                    ? "sign-in"
                    : p.keyEnv[0] ?? (p.auth === "none" ? "—" : "key")}
                </span>
              </div>
            </LiquidGlassCard>
            </RevealItem>
          ))}
        </RevealGroup>

        {list.length > PER_PAGE && (
          <nav
            aria-label="Provider pages"
            className="mt-8 flex flex-wrap items-center justify-center gap-3"
          >
            <button
              type="button"
              onClick={() => setPage(Math.max(0, currentPage - 1))}
              disabled={currentPage === 0}
              className="inline-flex items-center gap-1.5 rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] px-3.5 py-2 text-xs text-foreground transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
            >
              <ChevronLeft className="size-3.5" /> Previous
            </button>

            <div className="flex items-center gap-1">
              {Array.from({ length: pageCount }, (_, i) => (
                <button
                  key={i}
                  type="button"
                  onClick={() => setPage(i)}
                  aria-current={i === currentPage ? "page" : undefined}
                  aria-label={`Page ${i + 1}`}
                  className={cn(
                    "grid size-8 place-items-center rounded-full font-mono text-xs transition-colors",
                    i === currentPage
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
              onClick={() => setPage(Math.min(pageCount - 1, currentPage + 1))}
              disabled={currentPage === pageCount - 1}
              className="inline-flex items-center gap-1.5 rounded-full border border-[var(--glass-border-3)] bg-[var(--glass-bg)] px-3.5 py-2 text-xs text-foreground transition-colors hover:bg-surface disabled:pointer-events-none disabled:opacity-40"
            >
              Next <ChevronRight className="size-3.5" />
            </button>
          </nav>
        )}

        {list.length > 0 && (
          <p className="mt-3 text-center font-mono text-[11px] text-muted/70">
            page {currentPage + 1} of {pageCount} · {list.length} shown
          </p>
        )}

        {list.length === 0 && (
          <p className="mt-10 text-center text-sm text-muted">
            No providers match “{query}”.
          </p>
        )}
      </div>
    </section>
  );
}
