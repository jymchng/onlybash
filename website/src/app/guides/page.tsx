import type { Metadata } from "next";
import Link from "next/link";
import { ArrowRight, Clock, Monitor, Plus, Settings, Zap } from "lucide-react";
import { guides } from "@/lib/guides";
import { SectionHeading } from "@/components/section-heading";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { CopyMarkdownButton } from "@/components/copy-markdown-button";
import { REPO_CONFIG_DOC_URL } from "@/lib/site";

export const metadata: Metadata = {
  alternates: { canonical: "/guides" },
  title: "Guides — configuration and providers",
  description:
    "How to configure OnlyBash: settings layers, adding local or new providers, and connecting Anthropic, OpenAI and the rest.",
  openGraph: {
    url: "/guides",
    images: [{ url: "/og-image.png", width: 1200, height: 630, alt: "OnlyBash — an agent with a shell" }],
    title: "Guides · OnlyBash",
    description:
      "Configuration management, local providers, new providers, and connecting Anthropic, OpenAI and the rest.",
    type: "website",
  },
};

const icons = [Settings, Monitor, Plus, Zap];

export default function GuidesPage() {
  return (
    <div className="px-4 pb-24 pt-14 sm:px-6 sm:pt-20">
      <div className="mx-auto max-w-5xl">
        <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <SectionHeading
            as="h1"
            title={
              <>
                Configure it <span className="text-headline-muted">your way</span>
              </>
            }
            description="Four task-focused guides: settings and their layers, a model on your own machine, a brand-new provider, and connecting the hosted ones."
          />
          <CopyMarkdownButton slug="guides-configuration" className="shrink-0" />
        </div>

        <div className="mt-10 grid min-w-0 grid-cols-1 gap-4 sm:grid-cols-2">
          {guides.map((g, i) => {
            const Icon = icons[i % icons.length];
            return (
            <Link key={g.slug} href={`/guides/${g.slug}`} className="group block">
              <LiquidGlassCard className="h-full p-6" tint={i % 2 ? "rose" : "neutral"}>
                <div className="flex items-start justify-between gap-3">
                  <span className="grid size-9 place-items-center rounded-xl bg-foreground text-background">
                    <Icon aria-hidden className="size-4" />
                  </span>
                  <span className="inline-flex items-center gap-1 text-xs text-muted">
                    <Clock aria-hidden className="size-3.5" /> {g.minutes} min
                  </span>
                </div>
                <h2 className="mt-4 text-lg font-semibold tracking-[-0.01em] text-foreground">
                  {g.title}
                </h2>
                <p className="mt-2 text-[13.5px] leading-6 text-muted">{g.description}</p>
                <span className="mt-4 inline-flex items-center gap-1.5 text-sm text-foreground transition-colors group-hover:text-foreground">
                  Read the guide
                  <ArrowRight aria-hidden className="size-3.5 transition-transform group-hover:translate-x-0.5" />
                </span>
              </LiquidGlassCard>
            </Link>
            );
          })}
        </div>

        <LiquidGlassCard className="mt-6 p-5" sheen={false}>
          <p className="text-[13px] leading-6 text-muted">
            The full reference lives in{" "}
            <Link href="/docs" className="underline decoration-foreground/30 underline-offset-2 hover:text-foreground">
              the docs
            </Link>{" "}
            and in{" "}
            <a
              href={REPO_CONFIG_DOC_URL}
              target="_blank"
              rel="noreferrer"
              className="underline decoration-foreground/30 underline-offset-2 hover:text-foreground"
            >
              docs/configuration.md
            </a>
            . Every guide is also available as Markdown at{" "}
            <code className="rounded bg-foreground/[0.06] px-1.5 py-0.5 font-mono text-[11.5px] text-foreground">
              /api/markdown/guides-&lt;slug&gt;
            </code>
            .
          </p>
        </LiquidGlassCard>
      </div>
    </div>
  );
}
