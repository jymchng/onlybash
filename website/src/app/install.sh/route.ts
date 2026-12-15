import { INSTALL_SCRIPT_URL } from "@/lib/site";

/**
 * https://onlybash.uvwx.ai/install.sh
 *
 * Short, stable install URL. Redirects to the script in the repository, so
 * the repository stays the single source of truth: an update to install.sh is
 * live here immediately, with no copy to keep in sync.
 */
export function GET() {
  return new Response(null, {
    status: 302,
    headers: {
      Location: INSTALL_SCRIPT_URL,
      "Cache-Control": "public, max-age=300, stale-while-revalidate=86400",
      "Access-Control-Allow-Origin": process.env.CORS_ORIGIN ?? "*",
    },
  });
}
