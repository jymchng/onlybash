import { REPO_URL, LICENSE_NAME } from "./site";

import { faqs, ONE_LINER } from "@/lib/faq";

/** The FAQ page as Markdown, generated from the same source as the page. */
export function faqMarkdown(): string {
  const body = faqs
    .map((f) =>
      [
        `## ${f.q}`,
        "",
        f.a,
        "",
        ...(f.detail ?? []).flatMap((d) => [d, ""]),
      ].join("\n"),
    )
    .join("\n");

  return [
    "# OnlyBash FAQ",
    "",
    `> ${ONE_LINER}`,
    "",
    "Direct answers about OnlyBash. Every answer stands on its own.",
    "",
    body,
    "---",
    "",
    `${LICENSE_NAME} licensed · ${REPO_URL}`,
  ].join("\n");
}
