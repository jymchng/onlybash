import { RevealGroup, RevealItem } from "@/components/reveal";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import {
  RuntimeHeartbeat,
  ToolOrbitIndicator,
  TokenStreamShimmer,
  TracePathDraw,
} from "@/components/motion/agentic-motion";

/**
 * The whole built-in tool set, one line each. read/write/edit are off by
 * default now — the agent edits files with bash — so they are not listed.
 * Keep in sync with internal/runtime/tools.go.
 */
const tools = [
  { name: "bash", note: "A real shell", glyph: "bash" },
  { name: "task", note: "Spawn a subagent", glyph: "orbit" },
  { name: "web", note: "Search and fetch", glyph: "trace" },
  { name: "ask", note: "Question a human", glyph: "shimmer" },
  { name: "send", note: "Message a session", glyph: "trace" },
] as const;

function Glyph({ kind }: { kind: (typeof tools)[number]["glyph"] }) {
  const common = "flex h-7 items-center text-foreground";
  switch (kind) {
    case "bash":
      return <RuntimeHeartbeat className={common} />;
    case "orbit":
      return <ToolOrbitIndicator className={common} />;
    case "shimmer":
      return <TokenStreamShimmer className={`${common} w-10`} />;
    default:
      return <TracePathDraw className={`${common} w-12`} />;
  }
}

export function SimpleSection() {
  return (
    <section id="tools" className="scroll-mt-28 px-4 py-8 sm:px-6">
      <div className="mx-auto max-w-6xl">
        <RevealGroup
          className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5"
          stagger={0.05}
        >
          {tools.map((t) => (
            <RevealItem key={t.name}>
              <div data-parallax>
              <LiquidGlassCard data-magnetic className="h-full p-4">
                <Glyph kind={t.glyph} />
                <p className="mt-2 font-mono text-[13px] font-medium text-foreground">
                  {t.name}
                </p>
              </LiquidGlassCard>
              </div>
            </RevealItem>
          ))}
        </RevealGroup>
      </div>
    </section>
  );
}
