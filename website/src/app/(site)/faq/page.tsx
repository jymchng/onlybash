import type { Metadata } from "next";
import { FaqList } from "@/components/faq-list";
import { SectionHeading } from "@/components/section-heading";
import { CopyMarkdownButton } from "@/components/copy-markdown-button";
import { faqs } from "@/lib/faq";

export const metadata: Metadata = {
  title: "FAQ — OnlyBash questions, answered simply",
  description:
    "What OnlyBash is, how it differs from Claude Code, running local models with no API key, supported providers, licensing, installation and safety.",
  alternates: { canonical: "/faq" },
  openGraph: {
    images: [{ url: "/og-image.png", width: 1200, height: 630, alt: "OnlyBash — an agent with a shell" }],
    title: "FAQ · OnlyBash",
    description:
      "What OnlyBash is, local models without a key, providers, licensing, install and safety.",
    type: "website",
    url: "/faq",
  },
};

export default function FaqPage() {
  return (
    <div className="px-4 pb-24 pt-14 sm:px-6 sm:pt-20">
      <div className="mx-auto max-w-3xl">
        <SectionHeading
          as="h1"
          title={
            <>
              Frequently asked <span className="text-headline-muted">questions</span>
            </>
          }
          description="Short, direct answers about what OnlyBash is and how to run it. Each answer stands on its own."
        />

        <div className="mt-6 flex flex-wrap items-center gap-3">
          <CopyMarkdownButton slug="faq" />
          <a
            href="/llms.txt"
            className="inline-flex h-10 items-center text-xs text-muted underline decoration-foreground/25 underline-offset-2 transition-colors hover:text-foreground"
          >
            llms.txt
          </a>
        </div>

        <FaqList className="mt-8" withStructuredData={true} />

        <p className="mt-10 text-[13px] leading-6 text-muted">
          Machine-readable copies:{" "}
          <a
            href="/llms.txt"
            className="underline decoration-foreground/25 underline-offset-2 hover:text-foreground"
          >
            /llms.txt
          </a>{" "}
          (summary and links) and{" "}
          <a
            href="/llms-full.txt"
            className="underline decoration-foreground/25 underline-offset-2 hover:text-foreground"
          >
            /llms-full.txt
          </a>{" "}
          (the whole site as Markdown). {faqs.length} questions answered.
        </p>
      </div>
    </div>
  );
}
