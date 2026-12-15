import Link from "next/link";
import { ArrowRight, BookOpen } from "lucide-react";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { LiquidGlassButton } from "@/components/ui/liquid-glass-button";
import { Reveal } from "@/components/reveal";

export function CtaSection() {
  return (
    <section className="px-4 py-8 sm:px-6">
      <div className="mx-auto max-w-5xl">
        <Reveal>
          <LiquidGlassCard
            blur="lg"
            tint="rose"
            className="rounded-[2rem] px-6 py-8 sm:px-10"
          >
            {/* The layout lives here, not on the card: LiquidGlassCard wraps
                its children in a positioned div, so flex classes on the card
                have no siblings to space. */}
            <div className="flex flex-col gap-6 lg:flex-row lg:items-center lg:justify-between lg:gap-12">
            <h2 className="max-w-xl text-balance font-[family-name:var(--font-display)] text-2xl font-semibold tracking-[-0.03em] text-foreground">
              Give your agents a shell, not a workflow.
            </h2>
            <div className="flex flex-wrap gap-2 lg:shrink-0">
              <Link href="/#install">
                <LiquidGlassButton tone="accent">
                  Install <ArrowRight className="size-4" />
                </LiquidGlassButton>
              </Link>
              <Link href="/guides">
                <LiquidGlassButton aria-label="Guides" title="Guides">
                  <BookOpen className="size-4" />
                </LiquidGlassButton>
              </Link>
            </div>
            </div>
          </LiquidGlassCard>
        </Reveal>
      </div>
    </section>
  );
}
