import { ChevronDown } from "lucide-react";
import { faqs, type QA } from "@/lib/faq";
import { cn } from "@/lib/utils";

/**
 * Answer-first Q&A. Each question is an h3 with the direct answer in the
 * first sentence, so an engine can quote the answer without the page.
 * Renders FAQPage JSON-LD unless `withStructuredData` is false (the landing
 * page emits it once from the FAQ page).
 */
export function FaqList({
  items = faqs,
  withStructuredData = false,
  className,
}: {
  items?: QA[];
  withStructuredData?: boolean;
  className?: string;
}) {
  const jsonLd = {
    "@context": "https://schema.org",
    "@type": "FAQPage",
    mainEntity: items.map((f) => ({
      "@type": "Question",
      name: f.q,
      acceptedAnswer: {
        "@type": "Answer",
        // Detail is part of the answer for an engine that wants more than one line.
        text: [f.a, ...(f.detail ?? [])].join(" "),
      },
    })),
  };

  return (
    <div className={cn("space-y-3", className)}>
      {items.map((f, i) => (
        <details
          key={f.q}
          className="group rounded-2xl border border-[var(--glass-border-2)] bg-[var(--glass-bg)] px-5 py-4 backdrop-blur-xl"
          open={i === 0}
        >
          <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between gap-4 text-left">
            <h3 className="text-[15px] font-medium text-foreground">{f.q}</h3>
            <ChevronDown
              aria-hidden
              className="mt-0.5 size-4 shrink-0 text-muted transition-transform group-open:rotate-180"
            />
          </summary>
          <p className="mt-3 text-[14px] leading-7 text-muted">{f.a}</p>
          {f.detail?.map((d) => (
            <p key={d} className="mt-2 text-[14px] leading-7 text-muted">
              {d}
            </p>
          ))}
        </details>
      ))}

      {withStructuredData && (
        <script
          type="application/ld+json"
          dangerouslySetInnerHTML={{ __html: JSON.stringify(jsonLd) }}
        />
      )}
    </div>
  );
}
