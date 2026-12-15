/**
 * Every external URL and address the site shows, in one place.
 *
 * Change a value here and every page, Markdown export, JSON-LD block and
 * email link follows. Nothing outside this file should spell out a project
 * URL or address — import the constant instead.
 */

/** The site's canonical origin. A deployment sets NEXT_PUBLIC_SITE_URL. */
export const SITE_URL = (
  process.env.NEXT_PUBLIC_SITE_URL ?? "https://onlybash.uvwx.ai"
).replace(/\/+$/, "");

export const SITE_NAME = "OnlyBash";

/** The one contact address for the project. */
export const CONTACT_EMAIL = "hi@uvwx.ai";
export const CONTACT_EMAIL_URL = `mailto:${CONTACT_EMAIL}`;

/** Owner and name of the repository; everything GitHub-pointing derives from these. */
const REPO_OWNER = "jymchng";
const REPO_NAME = "onlybash";

/**
 * Where the repository and its pages live. The repo URL is the one place the
 * GitHub path is written; everything below is derived from it.
 */
export const REPO_URL = `https://github.com/${REPO_OWNER}/${REPO_NAME}`;
export const REPO_RELEASES_URL = `${REPO_URL}/releases`;
export const REPO_ISSUES_URL = `${REPO_URL}/issues`;
export const REPO_CHANGELOG_URL = `${REPO_URL}/blob/main/CHANGELOG.md`;
export const REPO_LICENSE_URL = `${REPO_URL}/blob/main/LICENSE`;
export const REPO_SECURITY_URL = `${REPO_URL}/blob/main/SECURITY.md`;
export const REPO_CONFIG_DOC_URL = `${REPO_URL}/blob/main/docs/configuration.md`;
export const REPO_GO_MODULE = `github.com/${REPO_OWNER}/${REPO_NAME}`;

/** The license this project ships under. */
export const LICENSE_NAME = "Apache-2.0";
export const LICENSE_URL = "https://www.apache.org/licenses/LICENSE-2.0";

/** Where the installer lives in the repository (the canonical script). */
export const INSTALL_SCRIPT_URL = `https://raw.githubusercontent.com/${REPO_OWNER}/${REPO_NAME}/main/install.sh`;

/** The short URL the installer is fetched from; the site redirects it to
 * INSTALL_SCRIPT_URL (see src/app/install.sh/route.ts). */
export const INSTALL_URL = `${SITE_URL}/install.sh`;

/** The one-line install command shown everywhere on the site. */
export const INSTALL_COMMAND = `curl -fsSL ${INSTALL_URL} | sh`;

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
