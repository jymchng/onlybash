"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { LiquidGlassButton } from "@/components/ui/liquid-glass-button";
import { cn } from "@/lib/utils";
import { Loader2, RefreshCw, Server } from "lucide-react";
import { SectionHeading } from "@/components/section-heading";
import { Reveal, RevealGroup, RevealItem } from "@/components/reveal";

interface ApiProvider {
  name: string;
  title: string;
  api: string;
  baseUrl: string | null;
  auth: string;
  keyEnv: string[];
  models: string[];
  source: string;
}

interface ProvidersResponse {
  provider: string;
  model: string;
  providers: ApiProvider[];
}

const apiCopy = `GET /v1/agents
{
  "agents": [
    {
      "id": "agt_01J9F…",
      "name": "research-agent",
      "model": "claude-sonnet-5-5",
      "runtime": "freehand",
      "execution": { "mode": "autonomous", "max_budget": 5.0 }
    }
  ]
}`;

const taskCopy = `POST /v1/tasks
{
  "agent_id": "agt_01J9F…",
  "input": "Compare MCP and A2A and write report.md"
}

→ 202 Accepted
{
  "id": "tsk_01J9G…",
  "state": "CREATED",
  "events_url": "/v1/tasks/tsk_01J9G…/events"
}`;

const stateCopy = `CREATED ─▶ ACCEPTED ─▶ RUNNING
             ├─▶ WAITING_FOR_APPROVAL
             ├─▶ WAITING_FOR_AGENT
             ├─▶ RECOVERING
             └─▶ COMPLETED | FAILED | CANCELLED`;

function useProviders() {
  return useQuery<ProvidersResponse>({
    queryKey: ["providers"],
    queryFn: async () => {
      const res = await fetch("/api/providers");
      if (!res.ok) throw new Error(`Failed to load providers (${res.status})`);
      return res.json();
    },
  });
}

export function ApiSection() {
  const { data, isPending, isFetching, refetch } = useProviders();
  const [selected, setSelected] = useState<string | null>(null);
  const activeName = selected ?? data?.providers[0]?.name ?? null;
  const active = data?.providers.find((p) => p.name === activeName);

  return (
    <section id="api" className="scroll-mt-28 px-4 py-14 sm:px-6">
      <div className="mx-auto max-w-6xl">
        <Reveal>
        <SectionHeading
          eyebrow="Agent API"
          title={
            <>
              Programmable agents with{" "}
              <span className="text-gradient">identity and boundaries</span>
            </>
          }
          description="JSON over HTTP. Create an agent, submit a task, stream events."
        />
        </Reveal>

        <RevealGroup className="mt-12 grid min-w-0 grid-cols-1 gap-4 lg:grid-cols-[1.1fr_0.9fr]" stagger={0.1}>
          <div className="min-w-0 space-y-3">
            <RevealItem>
            <CodePanel label="agent" code={apiCopy} />
            </RevealItem>
            <RevealItem><CodePanel label="task" code={taskCopy} /></RevealItem>
            <RevealItem><CodePanel label="state machine" code={stateCopy} accent /></RevealItem>
          </div>

          <RevealItem>
          <LiquidGlassCard className="p-5" blur="lg">
            <div className="flex items-start justify-between gap-3">
              <div>
                <h3 className="flex items-center gap-2 text-sm font-medium text-foreground">
                  <Server className="size-4" />
                  GET /v1/models
                </h3>
              </div>
              <LiquidGlassButton
                size="sm"
                onClick={() => refetch()}
                loading={isFetching}
                aria-label="Refresh providers"
              >
                Refresh
              </LiquidGlassButton>
            </div>

            <div className="mt-4 h-px w-full hairline" />

            {isPending ? (
              <div className="flex items-center gap-2 py-10 text-sm text-muted">
                <Loader2 className="size-4 animate-spin" /> Loading providers…
              </div>
            ) : (
              <>
                <div className="mt-4 flex flex-wrap gap-1.5">
                  {data?.providers.slice(0, 12).map((p) => (
                    <button
                      key={p.name}
                      type="button"
                      onClick={() => setSelected(p.name)}
                      aria-pressed={activeName === p.name}
                      className={cn(
                        "rounded-full border px-2.5 py-1 font-mono text-[11px] transition-colors",
                        activeName === p.name
                          ? "border-black bg-foreground text-background"
                          : "border-[var(--glass-border-2)] bg-[var(--glass-bg)] text-muted hover:border-foreground/25 hover:text-foreground",
                      )}
                    >
                      {p.name}
                    </button>
                  ))}
                </div>

                {active && (
                  <div className="mt-4 rounded-2xl border border-[var(--glass-border-2)] bg-surface-alt/80 p-4">
                    <div className="flex items-center justify-between gap-2">
                      <p className="font-medium text-foreground">{active.title}</p>
                      <span className="rounded-full border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-2 py-0.5 text-[10px] text-muted">
                        {active.source}
                      </span>
                    </div>
                    <dl className="mt-3 space-y-2 font-mono text-[11px]">
                      <Row k="api" v={active.api} />
                      <Row k="base_url" v={active.baseUrl ?? "—"} />
                      <Row
                        k="auth"
                        v={
                          active.auth === "chatgpt-oauth"
                            ? "chatgpt-oauth"
                            : active.keyEnv[0] ?? active.auth
                        }
                      />
                      <Row
                        k="models"
                        v={
                          active.models.length
                            ? active.models.join(", ")
                            : "discovered live"
                        }
                      />
                    </dl>
                  </div>
                )}

                <p className="mt-4 flex items-center justify-between text-[11px] text-muted/70">
                  <span>{data?.providers.length ?? 0} providers</span>
                  <span className="inline-flex items-center gap-1">
                    <RefreshCw className="size-3" /> cached 60s
                  </span>
                </p>
              </>
            )}
          </LiquidGlassCard>
          </RevealItem>
        </RevealGroup>
      </div>
    </section>
  );
}

function Row({ k, v }: { k: string; v: string }) {
  return (
    <div className="flex min-w-0 justify-between gap-3">
      <dt className="shrink-0 text-muted/70">{k}</dt>
      <dd className="truncate text-right text-foreground/85">{v}</dd>
    </div>
  );
}

function CodePanel({
  label,
  code,
  accent,
}: {
  label: string;
  code: string;
  accent?: boolean;
}) {
  return (
    <div
      className={cn(
        "overflow-hidden rounded-2xl border bg-[var(--glass-bg)] backdrop-blur-xl",
        accent ? "border-[var(--glass-border-3)]" : "border-[var(--glass-border-2)]",
      )}
    >
      <div className="flex items-center justify-between border-b border-[var(--glass-border-2)] px-3 py-1.5">
        <span className="font-mono text-[10px] uppercase tracking-[0.14em] text-muted/70">
          {label}
        </span>
        <div className="flex gap-1">
          <span className="size-1.5 rounded-full bg-[#d2d2d7]" />
          <span className="size-1.5 rounded-full bg-[#d2d2d7]" />
        </div>
      </div>
      <div className="scroll-thin overflow-x-auto">
        <pre className="w-max min-w-full px-3 py-3 font-mono text-[11.5px] leading-5 text-foreground/85">
          <code>{code}</code>
        </pre>
      </div>
    </div>
  );
}
