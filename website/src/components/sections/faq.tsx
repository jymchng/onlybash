import Link from "next/link";
import { ArrowRight } from "lucide-react";
import { Reveal } from "@/components/reveal";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";

/** A pointer, not an essay: the answers live on /faq (with FAQPage markup). */
export function FaqSection() {
  return (
    <section id="faq" className="scroll-mt-28 px-4 py-4 sm:px-6">
      <div className="mx-auto max-w-3xl">
        <Reveal>
          <LiquidGlassCard className="flex flex-wrap items-center justify-between gap-3 p-5">
            <Link
              href="/faq"
              className="inline-flex h-11 items-center gap-1.5 text-sm text-foreground"
            >
              Questions? Read the FAQ <ArrowRight aria-hidden className="size-3.5" />
            </Link>
          </LiquidGlassCard>
        </Reveal>
      </div>
    </section>
  );
}
