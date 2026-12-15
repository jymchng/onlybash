/**
 * The site's canonical origin. Everything in metadata, sitemap.xml, robots.txt
 * and the JSON-LD graph derives from this, so a deployment only needs to set
 * NEXT_PUBLIC_SITE_URL.
 */
export const SITE_URL = (
  process.env.NEXT_PUBLIC_SITE_URL ?? "https://onlybash.uvwx.ai"
).replace(/\/+$/, "");

export const SITE_NAME = "OnlyBash";

/** The one contact address for the project. */
export const CONTACT_EMAIL = "hi@uvwx.ai";

/**
 * The installer's canonical location, in the repository. The short URL
 * https://onlybash.uvwx.ai/install.sh redirects here (src/app/install.sh).
 */
export const INSTALL_SCRIPT_URL =
  "https://raw.githubusercontent.com/jymchng/onlybash/main/install.sh";

/** The one-line install command shown everywhere on the site. */
export const INSTALL_COMMAND = `curl -fsSL ${SITE_URL}/install.sh | sh`;

export const SITE_TITLE = "OnlyBash — Autonomous agent infrastructure in Go";

/** The search-result snippet: 120-160 characters. */
export const SITE_DESCRIPTION =
  "Open-source autonomous agent infrastructure in Go. An Agent API, a sandboxed runtime with a shell and budget, and a session fabric that spans machines.";

/**
 * The social-card description. Social previews truncate around 125
 * characters on mobile, so this is deliberately shorter than the SERP one.
 */
export const SITE_OG_DESCRIPTION =
  "Open-source agent infrastructure in Go: an Agent API over a sandboxed runtime with a metered budget, plus a session fabric.";

/** Absolute URL for a path, for canonical links and the sitemap. */
export function absoluteUrl(path = "/"): string {
  return `${SITE_URL}${path.startsWith("/") ? path : `/${path}`}`;
}
