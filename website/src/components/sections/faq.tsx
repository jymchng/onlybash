import Link from "next/link";
import { ArrowRight } from "lucide-react";
import { FaqList } from "@/components/faq-list";
import { Reveal } from "@/components/reveal";
import { SectionHeading } from "@/components/section-heading";
import { faqs } from "@/lib/faq";

/** The four questions most likely to be the search that lands here. */
const TOP = ["What is OnlyBash?", "How is OnlyBash different from Claude Code or Codex?", "Can OnlyBash run local models with no API key?", "Is OnlyBash free and open source?"];

export function FaqSection() {
  const items = faqs.filter((f) => TOP.includes(f.q));

  return (
    <section id="faq" className="scroll-mt-28 px-4 py-16 sm:px-6 sm:py-20">
      <div className="mx-auto max-w-3xl">
        <Reveal>
          <SectionHeading
            align="center"
            eyebrow="Answers"
            title={
              <>
                Questions, <span className="text-gradient">answered</span>
              </>
            }
            description="Direct answers you can read in a sentence. The rest are on the FAQ page."
          />
        </Reveal>

        <FaqList items={items} className="mt-8" withStructuredData={true} />

        <div className="mt-6 text-center">
          <Link
            href="/faq"
            className="inline-flex items-center gap-1.5 text-sm text-muted transition-colors hover:text-foreground"
          >
            All {faqs.length} questions <ArrowRight className="size-3.5" />
          </Link>
        </div>
      </div>
    </section>
  );
}
