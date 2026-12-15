import providersJson from "@/data/providers.json";

export type ApiKind = "openai" | "anthropic" | "codex" | "fake";

export interface Provider {
  name: string;
  title: string;
  api: ApiKind;
  baseUrl?: string;
  local?: boolean;
  aliases?: string[];
  auth?: string;
  apiKeyEnv?: string[];
  hidden?: boolean;
  models?: string[];
  discoverModels?: boolean;
}

const raw = providersJson.providers as unknown as Record<string, Omit<Provider, "name">>;

export const providers: Provider[] = Object.entries(raw)
  .filter(([name, provider]) => name !== "fake" && !provider.hidden)
  .map(([name, provider]) => ({ name, ...provider }));
