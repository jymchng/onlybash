/**
 * The site's canonical origin. Everything in metadata, sitemap.xml, robots.txt
 * and the JSON-LD graph derives from this, so a deployment only needs to set
 * NEXT_PUBLIC_SITE_URL.
 */
export const SITE_URL = (
  process.env.NEXT_PUBLIC_SITE_URL ?? "https://onlybash.uvwx.ai"
).replace(/\/+$/, "");

export const SITE_NAME = "OnlyBash";

export const SITE_TITLE = "OnlyBash — Autonomous agent infrastructure in Go";

export const SITE_DESCRIPTION =
  "An Agent API over a model-first runtime, wired together by a distributed session fabric. Standardise how agents communicate, not how they think or execute.";

/** Absolute URL for a path, for canonical links and the sitemap. */
export function absoluteUrl(path = "/"): string {
  return `${SITE_URL}${path.startsWith("/") ? path : `/${path}`}`;
}
