import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { ArrowLeft, ArrowRight, Clock } from "lucide-react";
import { guideBySlug, guides } from "@/lib/guides";
import { GuideBody } from "@/components/guide-body";
import { CopyMarkdownButton } from "@/components/copy-markdown-button";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { Breadcrumbs } from "@/components/breadcrumbs";

export function generateStaticParams() {
  return guides.map((g) => ({ slug: g.slug }));
}

export async function generateMetadata({
  params,
}: {
  params: Promise<{ slug: string }>;
}): Promise<Metadata> {
  const { slug } = await params;
  const guide = guideBySlug(slug);
  if (!guide) return { title: "Guide not found" };

  return {
    title: `${guide.title} — OnlyBash guide`,
    description: `${guide.description} A step-by-step guide with the settings to copy.`,
    alternates: {
      canonical: `/guides/${guide.slug}`,
      types: { "text/markdown": `/api/markdown/guides-${guide.slug}` },
    },
    openGraph: {
      title: `${guide.title} — OnlyBash guide`,
      images: [{ url: "/og-image.png", width: 1200, height: 630, alt: "OnlyBash — an agent with a shell" }],
      description: guide.description,
      type: "article",
      url: `/guides/${guide.slug}`,
    },
  };
}

export default async function GuidePage({
  params,
}: {
  params: Promise<{ slug: string }>;
}) {
  const { slug } = await params;
  const guide = guideBySlug(slug);
  if (!guide) notFound();

  const index = guides.findIndex((g) => g.slug === slug);
  const prev = index > 0 ? guides[index - 1] : null;
  const next = index < guides.length - 1 ? guides[index + 1] : null;

  return (
    <div className="px-4 pb-24 pt-14 sm:px-6 sm:pt-20">
      <div className="mx-auto max-w-3xl">
        <Breadcrumbs
          items={[
            { href: "/", label: "Home" },
            { href: "/guides", label: "Guides" },
            { href: `/guides/${guide.slug}`, label: guide.title },
          ]}
        />

        <p className="mt-6 text-[11px] font-semibold uppercase tracking-[0.18em] text-muted">
          {guide.eyebrow}
        </p>
        <h1 className="mt-2 font-[family-name:var(--font-display)] text-3xl font-semibold tracking-[-0.03em] text-foreground sm:text-4xl">
          {guide.title}
        </h1>
        <p className="mt-3 text-base leading-7 text-muted">{guide.description}</p>

        <div className="mt-4 flex flex-wrap items-center gap-3">
          <span className="inline-flex items-center gap-1 text-[11px] text-muted/80">
            <Clock className="size-3" /> {guide.minutes} min read
          </span>
          <CopyMarkdownButton slug={`guides-${guide.slug}`} />
        </div>

        <div className="mt-8 h-px w-full hairline" />

        <article className="mt-8">
          <GuideBody blocks={guide.blocks} />
        </article>

        <nav className="mt-12 flex flex-col gap-3 sm:flex-row sm:justify-between">
          {prev ? (
            <Link href={`/guides/${prev.slug}`}>
              <LiquidGlassCard className="flex h-full items-center gap-3 p-4">
                <ArrowLeft className="size-4 text-muted" />
                <span>
                  <span className="block text-[10px] uppercase tracking-[0.14em] text-muted/70">
                    Previous
                  </span>
                  <span className="text-sm text-foreground">{prev.title}</span>
                </span>
              </LiquidGlassCard>
            </Link>
          ) : (
            <span />
          )}
          {next && (
            <Link href={`/guides/${next.slug}`}>
              <LiquidGlassCard className="flex h-full items-center gap-3 p-4 text-right">
                <span>
                  <span className="block text-[10px] uppercase tracking-[0.14em] text-muted/70">
                    Next
                  </span>
                  <span className="text-sm text-foreground">{next.title}</span>
                </span>
                <ArrowRight className="size-4 text-muted" />
              </LiquidGlassCard>
            </Link>
          )}
        </nav>
      </div>
    </div>
  );
}
