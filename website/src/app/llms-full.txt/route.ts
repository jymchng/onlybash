import { NextResponse } from "next/server";
import { guides, guideToMarkdown } from "@/lib/guides";
import { faqs, ONE_LINER } from "@/lib/faq";
import { HOME_MARKDOWN } from "@/lib/markdown-home";
import { DOCS_MARKDOWN } from "@/lib/markdown-docs";
import { SITE_URL } from "@/lib/site";

/**
 * /llms-full.txt — the whole site in one Markdown file, for a model with a
 * larger context that wants everything at once.
 */
function llmsFull(): string {
  const parts: string[] = [
    `# OnlyBash — complete documentation`,
    ``,
    `> ${ONE_LINER}`,
    ``,
    `Canonical: ${SITE_URL}`,
    `Repository: https://github.com/jymchng/onlybash`,
    ``,
    `---`,
    ``,
    HOME_MARKDOWN,
    ``,
    `---`,
    ``,
    DOCS_MARKDOWN,
    ``,
    `---`,
    ``,
    `# Frequently asked questions`,
    ``,
    ...faqs.flatMap((f) => [
      `## ${f.q}`,
      ``,
      f.a,
      ``,
      ...(f.detail ?? []).flatMap((d) => [d, ``]),
    ]),
  ];

  for (const g of guides) {
    parts.push(`---`, ``, guideToMarkdown(g), ``);
  }

  return parts.join("\n");
}

export function GET() {
  return new NextResponse(llmsFull(), {
    headers: {
      "Content-Type": "text/plain; charset=utf-8",
      "Cache-Control": "public, max-age=3600, stale-while-revalidate=86400",
      "Access-Control-Allow-Origin": process.env.CORS_ORIGIN ?? "*",
    },
  });
}
