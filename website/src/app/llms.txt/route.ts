import { NextResponse } from "next/server";
import { llmsTxt } from "@/lib/llms";
import { SITE_URL } from "@/lib/site";

export function GET() {
  return new NextResponse(llmsTxt(), {
    headers: {
      "Content-Type": "text/plain; charset=utf-8",
      "Cache-Control": "public, max-age=3600, stale-while-revalidate=86400",
      "Access-Control-Allow-Origin": process.env.CORS_ORIGIN ?? "*",
      Link: `<${SITE_URL}/llms-full.txt>; rel="alternate"; type="text/plain"`,
    },
  });
}
