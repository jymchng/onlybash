import { NextResponse } from "next/server";
import { HOME_MARKDOWN } from "@/lib/markdown-home";
import { DOCS_MARKDOWN } from "@/lib/markdown-docs";
import {
  CONTACT_MARKDOWN,
  PRIVACY_MARKDOWN,
  TERMS_MARKDOWN,
} from "@/lib/markdown-legal";
import { guides, guideToMarkdown } from "@/lib/guides";
import { faqMarkdown } from "@/lib/markdown-faq";

const PAGES: Record<string, string> = {
  home: HOME_MARKDOWN,
  docs: DOCS_MARKDOWN,
  contact: CONTACT_MARKDOWN,
  terms: TERMS_MARKDOWN,
  privacy: PRIVACY_MARKDOWN,
};

const GUIDE_PAGES = Object.fromEntries(
  guides.map((g) => [`guides-${g.slug}`, guideToMarkdown(g)]),
);

const ALL_PAGES: Record<string, string> = {
  ...PAGES,
  ...GUIDE_PAGES,
  faq: faqMarkdown(),
};

export function generateStaticParams() {
  return Object.keys(ALL_PAGES).map((slug) => ({ slug }));
}

export async function GET(
  _request: Request,
  { params }: { params: Promise<{ slug: string }> },
) {
  const { slug } = await params;
  const body = ALL_PAGES[slug];

  if (!body) {
    return NextResponse.json({ error: "not_found" }, { status: 404 });
  }

  return new NextResponse(body, {
    headers: {
      "Content-Type": "text/markdown; charset=utf-8",
      "Content-Disposition": `inline; filename="onlybash-${slug}.md"`,
      "Cache-Control": "public, max-age=3600, stale-while-revalidate=86400",
      "Access-Control-Allow-Origin": process.env.CORS_ORIGIN ?? "*",
    },
  });
}
