import { guides } from "@/lib/guides";
import { faqs, ONE_LINER } from "@/lib/faq";
import { providers } from "@/lib/providers";
import { SITE_DESCRIPTION, SITE_NAME, SITE_URL } from "@/lib/site";

/**
 * /llms.txt — the convention (llmstxt.org) answer engines and coding
 * assistants read first: what the project is, the facts worth quoting, and
 * links to the fuller Markdown.
 */
export function llmsTxt(): string {
  const guideLines = guides
    .map((g) => `- [${g.title}](${SITE_URL}/guides/${g.slug}): ${g.description}`)
    .join("\n");

  const faqLines = faqs
    .map((f) => `### ${f.q}\n\n${f.a}`)
    .join("\n\n");

  return `# ${SITE_NAME}

> ${ONE_LINER}

${SITE_DESCRIPTION}

## Quick facts

- Language: Go (1.26+)
- Licence: Apache-2.0
- Binaries: Linux, macOS, Windows on amd64 and arm64
- Install: curl -fsSL https://raw.githubusercontent.com/jymchng/onlybash/main/install.sh | sh
- Repository: https://github.com/jymchng/onlybash
- Documentation: ${SITE_URL}/docs
- Built-in providers: ${providers.length} (Anthropic, OpenAI, ChatGPT, Gemini, xAI, Mistral, DeepSeek, Groq, OpenRouter, Azure, Ollama, LM Studio and more)
- Local models: no API key required (Ollama, LM Studio, vLLM, llama.cpp)
- Tools: bash, shell_output, kill_shell, read, write, edit, transcript, task, send_message, ask_user_question, exit_plan_mode, web_fetch, web_search, skill

## Frequently asked

${faqLines}

## Guides

${guideLines}

## Documentation

- [FAQ](${SITE_URL}/faq): the questions below, as a page
- [Documentation](${SITE_URL}/docs): CLI, flags, slash commands, environment, HTTP API, AMP protocol
- [Full documentation as Markdown](${SITE_URL}/llms-full.txt): everything above in one file
- [API reference](${SITE_URL}/api/markdown/docs)

## Machine-readable

- [Markdown: home](${SITE_URL}/api/markdown/home)
- [Markdown: documentation](${SITE_URL}/api/markdown/docs)
- [Markdown: FAQ](${SITE_URL}/api/markdown/faq)
- [Provider catalogue (JSON)](${SITE_URL}/api/providers)
- [Sitemap](${SITE_URL}/sitemap.xml)
`;
}
