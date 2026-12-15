"use client";

import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { providers as staticProviders, type Provider } from "@/lib/providers";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { SectionHeading } from "@/components/section-heading";
import { cn } from "@/lib/utils";
import { Search } from "lucide-react";
import { Pager } from "@/components/pager";
import { Reveal, RevealGroup, RevealItem } from "@/components/reveal";

interface ApiProvider {
  name: string;
  title: string;
  api: string;
  baseUrl: string | null;
  local: boolean;
  auth: string;
  keyEnv: string[];
  models: string[];
}

const filters = ["all", "hosted", "local"] as const;
type Filter = (typeof filters)[number];

const PER_PAGE = 6;

/**
 * The static registry and the API describe the same provider with different
 * field names, so SSR (static list) and the live list render identically.
 */
function normalize(p: ApiProvider | Provider): ApiProvider {
  return {
    name: p.name,
    title: p.title,
    api: p.api,
    baseUrl: p.baseUrl ?? null,
    local: Boolean(p.local) || p.auth === "none",
    auth: p.auth ?? "key",
    keyEnv: "keyEnv" in p ? p.keyEnv : (p.apiKeyEnv ?? []),
    models: p.models ?? [],
  };
}

/** "https://api.openai.com/v1" -> "api.openai.com/v1" */
function hostOf(baseUrl: string | null): string | null {
  if (!baseUrl) return null;
  try {
    const url = new URL(baseUrl);
    return url.host + (url.pathname === "/" ? "" : url.pathname);
  } catch {
    return baseUrl;
  }
}

export function ProvidersSection() {
  const [filter, setFilter] = useState<Filter>("all");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(0);
  // Filter/search changes reset the page at the source, not in an effect.
  const [lastFilter, setLastFilter] = useState<{ filter: Filter; query: string }>({ filter: "all", query: "" });

  const { data, isPending, isError, refetch } = useQuery<{ providers: ApiProvider[] }>({
    queryKey: ["providers"],
    queryFn: async () => {
      const res = await fetch("/api/providers");
      if (!res.ok) throw new Error("unavailable");
      return res.json();
    },
  });

  const list = useMemo(() => {
    const source = (data?.providers ?? staticProviders).map(normalize);
    return source
      .filter((p) => {
        if (filter === "local" && !p.local) return false;
        if (filter === "hosted" && p.local) return false;
        if (!query) return true;
        const q = query.toLowerCase();
        return (
          p.name.includes(q) ||
          p.title.toLowerCase().includes(q) ||
          p.models.some((m) => m.includes(q))
        );
      });
  }, [data, filter, query]);

  // Before the first response the static list is shown, so the section never
  // renders empty; the heading count follows whichever list is on screen.
  const total = (data?.providers ?? staticProviders).length;

  if (lastFilter.filter !== filter || lastFilter.query !== query) {
    setLastFilter({ filter, query });
    setPage(0);
  }

  const pageCount = Math.max(1, Math.ceil(list.length / PER_PAGE));
  const currentPage = Math.min(page, pageCount - 1);
  const pageItems = list.slice(currentPage * PER_PAGE, currentPage * PER_PAGE + PER_PAGE);

  return (
    <section id="providers" className="scroll-mt-28 px-4 py-8 sm:px-6">
      <div className="mx-auto max-w-6xl">
        <Reveal>
        <div className="flex flex-col gap-6 lg:flex-row lg:items-end lg:justify-between">
          <SectionHeading title={<span className="tnum">{total} providers</span>} />
          <div className="flex flex-wrap items-center gap-2">
            <div className="flex rounded-full border border-[var(--glass-border-2)] bg-[var(--glass-bg)] p-1 backdrop-blur-xl">
              {filters.map((f) => (
                <button
                  key={f}
                  type="button"
                  onClick={() => setFilter(f)}
                  aria-pressed={filter === f}
                  className={cn(
                    "h-8 rounded-full px-3 text-xs capitalize transition-colors",
                    filter === f
                      ? "bg-foreground text-background"
                      : "text-muted hover:text-foreground",
                  )}
                >
                  {f}
                </button>
              ))}
            </div>
            <label className="flex h-10 items-center gap-2 rounded-full border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-3 backdrop-blur-xl">
              <Search aria-hidden className="size-3.5 text-muted" />
              <span className="sr-only">Filter providers</span>
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Filter providers…"
                className="w-40 bg-transparent text-xs text-foreground outline-none placeholder:text-muted"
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
            <div data-parallax>
            <LiquidGlassCard
              data-magnetic
              className="flex h-full flex-col p-4"
              tint={p.local ? "blue" : "neutral"}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <h3 className="truncate text-sm font-medium text-foreground">{p.title}</h3>
                  <p className="truncate font-mono text-[11px] text-muted">{p.name}</p>
                </div>
                <span
                  className={cn(
                    "shrink-0 rounded-full border px-2 py-0.5 text-[11px]",
                    p.local
                      ? "border-[var(--glass-border-2)] bg-surface-alt text-foreground"
                      : p.auth === "chatgpt-oauth"
                        ? "border-transparent bg-foreground text-background"
                        : "border-[var(--glass-border-2)] bg-[var(--glass-bg)] text-muted",
                  )}
                >
                  {p.local
                    ? "local"
                    : p.auth === "chatgpt-oauth"
                      ? "sign-in"
                      : p.keyEnv.length
                        ? "key"
                        : "endpoint"}
                </span>
              </div>

              <p className="mt-auto truncate pt-4 font-mono text-[11px] text-muted">
                {p.keyEnv[0] ?? hostOf(p.baseUrl) ?? "set a baseUrl"}
              </p>
            </LiquidGlassCard>
            </div>
            </RevealItem>
          ))}
        </RevealGroup>

        <Pager
          page={currentPage}
          pageCount={pageCount}
          onPage={setPage}
          label="Provider pages"
        />

        {isError && (
          <p className="mt-10 text-center text-sm text-muted">
            The live provider list is unavailable.{" "}
            <button
              type="button"
              onClick={() => refetch()}
              className="text-foreground underline decoration-foreground/30 underline-offset-2"
            >
              Try again
            </button>
          </p>
        )}

        {!isPending && !isError && list.length === 0 && (
          <p className="mt-10 text-center text-sm text-muted">
            No providers match {query ? `“${query}”` : `the ${filter} filter`}.
          </p>
        )}
      </div>
    </section>
  );
}
