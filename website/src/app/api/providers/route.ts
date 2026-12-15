import { NextResponse } from "next/server";
import { providers } from "@/lib/providers";

export function GET() {
  return NextResponse.json(
    {
      provider: "anthropic",
      model: "claude-sonnet-5-5",
      providers: providers.map((p) => ({
        name: p.name,
        title: p.title,
        api: p.api,
        baseUrl: p.baseUrl ?? null,
        local: Boolean(p.local),
        auth: p.auth ?? "key",
        keyEnv: p.apiKeyEnv ?? [],
        models: p.models ?? [],
        source: "settings",
      })),
    },
    {
      headers: {
        "Cache-Control": "public, max-age=3600, stale-while-revalidate=86400",
      },
    },
  );
}
