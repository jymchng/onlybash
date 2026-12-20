/* eslint-disable @next/next/no-html-link-for-pages -- the landing page has its own root layout, so a
   link to an inner page crosses root layouts and is a full page load either way; plain <a> keeps
   this page free of the client router. */
import type { Metadata } from "next";
import { CopyCommand } from "./copy-command";
import {
  INSTALL_COMMAND,
  LICENSE_URL,
  REPO_CHANGELOG_URL,
  REPO_GO_MODULE,
  REPO_ISSUES_URL,
  REPO_LICENSE_URL,
  REPO_RELEASES_URL,
  REPO_SECURITY_URL,
  REPO_URL,
  SITE_URL,
} from "@/lib/site";

export const metadata: Metadata = {
  alternates: {
    canonical: "/",
    types: { "text/markdown": `${SITE_URL}/api/markdown/home` },
  },
};

const ARROW = (
  <svg className="m-arrow" viewBox="0 0 12 12" aria-hidden="true">
    <path className="m-arrow__stem" d="M1 6h8" />
    <path className="m-arrow__head" d="M4.5 2.5 8 6l-3.5 3.5" />
  </svg>
);

/** Every tool an agent can be offered (internal/runtime/tools.go), with when it is on. */
const TOOLS: { name: string; when: string }[] = [
  { name: "bash", when: "Always" },
  { name: "shell_output", when: "Always" },
  { name: "kill_shell", when: "Always" },
  { name: "transcript", when: "Always" },
  { name: "todo_write", when: "Always" },
  { name: "task", when: "Delegation" },
  { name: "send_message", when: "Fabric" },
  { name: "ask_user_question", when: "Interactive" },
  { name: "exit_plan_mode", when: "Interactive" },
  { name: "web_search", when: "Web tools" },
  { name: "web_fetch", when: "Web tools" },
  { name: "skill", when: "Skills present" },
  { name: "auto_memory", when: "Auto-memory" },
  { name: "structured_output", when: "--json-schema" },
  { name: "finish", when: "Guided mode" },
  { name: "read, write, edit", when: "Off by default" },
];

type ProviderTile = { name: string; icon?: string; glyph?: "terminal" | "cpu" | "plug"; local?: boolean };

/** internal/config/defaults/providers.json, in its own order. */
const PROVIDERS: ProviderTile[] = [
  { name: "Anthropic", icon: "anthropic.svg" },
  { name: "OpenAI", icon: "openai.svg" },
  { name: "ChatGPT plan", icon: "openai.svg" },
  { name: "OpenCode Zen", icon: "opencode-icon.svg" },
  { name: "Command Code", glyph: "terminal" },
  { name: "Gemini", icon: "gemini.svg" },
  { name: "xAI", icon: "x-ai.svg" },
  { name: "Mistral", icon: "mistral.svg" },
  { name: "DeepSeek", icon: "deepseek.svg" },
  { name: "Groq", icon: "groq.svg" },
  { name: "OpenRouter", icon: "openrouter-mono.svg" },
  { name: "Together AI", icon: "togetherai-mono.svg" },
  { name: "Fireworks AI", icon: "fireworks-ai-mono.svg" },
  { name: "Cerebras", icon: "cerebras.svg" },
  { name: "Moonshot AI", icon: "moonshot-ai-icon.svg" },
  { name: "Azure OpenAI", icon: "azure.svg" },
  { name: "Ollama", icon: "ollama.svg", local: true },
  { name: "LM Studio", icon: "lmstudio.svg", local: true },
  { name: "vLLM", icon: "vllm.svg", local: true },
  { name: "llama.cpp", glyph: "cpu", local: true },
  { name: "Any compatible API", glyph: "plug" },
];

function Glyph({ kind }: { kind: NonNullable<ProviderTile["glyph"]> }) {
  const d = {
    terminal: "M12 19h8M4 17l6-6l-6-6",
    cpu: "M12 20v2m0-20v2m5 16v2m0-20v2M2 12h2m-2 5h2M2 7h2m16 5h2m-2 5h2M20 7h2M7 20v2M7 2v2M6 4h12a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2m3 4h6a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1V9a1 1 0 0 1 1-1",
    plug: "M12 22v-5m3-9V2m2 6a1 1 0 0 1 1 1v4a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V9a1 1 0 0 1 1-1zM9 8V2",
  }[kind];
  return (
    <svg className="ob-glyph" viewBox="0 0 24 24" aria-hidden="true">
      <path d={d} fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

const HUB = {
  layout: "hub",
  alt: "The onlybash daemon at the centre, with the terminal UI, one-shot runs, the HTTP API, the event stream, MCP servers and other machines connected to it.",
  center: { label: "onlybash daemon", icon: "ui:server" },
  spokes: [
    { label: "Terminal UI", icon: "ui:terminal" },
    { label: "onlybash -p", icon: "ui:code" },
    { label: "HTTP API", icon: "ui:network" },
    { label: "Event stream", icon: "ui:radio" },
    { label: "MCP servers", icon: "ui:plug" },
    { label: "Other machines", icon: "ui:layers" },
  ],
};

export default function Home() {
  return (
    <>
      <header className="nav nav--centre">
        <div className="wrap nav__bar">
          <a className="skip-link" href="#top">
            Skip to content
          </a>
          <a className="nav__logo" href="#top">
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img className="ob-logo" src="/onlybash-mark-light.png" alt="" width="24" height="24" />
            OnlyBash
          </a>
          <nav className="nav__links" aria-label="Main">
            <div className="nav__item">
              <a className="nav__link" href="#install">Install</a>
            </div>
            <div className="nav__item">
              <a className="nav__link" href="#tools">Tools</a>
            </div>
            <div className="nav__item">
              <a className="nav__link" href="#providers">Providers</a>
            </div>
            <div className="nav__item">
              <a className="nav__link" href="/docs">Docs</a>
            </div>
            <div className="nav__item">
              <a className="nav__link" href="/guides">Guides</a>
            </div>
          </nav>
          <div className="nav__actions">
            <a className="nav__link" href={REPO_URL}>GitHub</a>
            <a className="btn btn--primary" href="#install">Install<span className="ob-wide"> OnlyBash</span></a>
          </div>
          <button className="nav__toggle" type="button" aria-expanded="false" aria-label="Menu">
            <svg width="18" height="18" viewBox="0 0 18 18" aria-hidden="true">
              <path d="M2 5h14M2 13h14" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
            </svg>
          </button>
        </div>
      </header>

      <main id="top">
        <section className="hero hero--centred" data-enter aria-labelledby="hero-h">
          <div className="wrap">
            <div className="hero-text">
              <div className="hero__c">
                <a className="pill" href={LICENSE_URL}>
                  <span>Free and open source</span>
                  <span className="muted">Apache-2.0 licence</span>
                </a>
                <h1 id="hero-h">Open-source coding agent for your terminal</h1>
                <p className="hero__lead">
                  OnlyBash gives a model a shell, a sandbox and a budget. One Go binary, a 7&nbsp;MB
                  download, with 21 providers or a model on your own machine.
                </p>
                <div className="btn-row">
                  <a className="btn btn--primary" href="#install">
                    Install OnlyBash
                    {ARROW}
                  </a>
                  <a className="btn btn--secondary" href={REPO_URL}>
                    Read the source
                  </a>
                </div>
              </div>
              <div
                className="hero__window"
                role="img"
                aria-label="OnlyBash in a terminal: asked for the newest Go release, it searches the web, fetches go.dev and answers Go 1.27.0."
              >
                <div className="ly-piece ob-term" aria-hidden="true">
                  <div className="ob-term__bar">
                    <span className="ob-term__dots">
                      <i />
                      <i />
                      <i />
                    </span>
                    <span>
                      <b>onlybash</b> · ~/projects/api
                    </span>
                  </div>
                  <div className="ob-term__screen">
                    <p>
                      <span className="t-w">❯</span> Find the Go release history page, fetch it and tell me
                      the newest version in one line.
                    </p>
                    <p>
                      <span className="t-w">●</span> Web Search<span className="t-d">(Go release history go.dev)</span>
                    </p>
                    <p className="t-in">
                      <span className="t-d">⎿</span> Did 1 search · 10 results
                    </p>
                    <p>
                      <span className="t-w">●</span> Fetch<span className="t-d">(https://go.dev/doc/devel/release)</span>
                    </p>
                    <p className="t-in">
                      <span className="t-d">⎿</span> Received 88.4KB (200 OK)
                    </p>
                    <p className="t-d">Thought for 9s, used 2 tools</p>
                    <p>
                      <span className="t-w">●</span> The newest Go version listed is <b>Go 1.27.0</b>.
                    </p>
                    <p className="t-d">✻ Brewed for 9s · 12.6k tokens · $0.04</p>
                    <p className="t-rule" />
                    <p className="t-d">
                      <span className="t-w">❯</span> Try &ldquo;how does &lt;filepath&gt; work?&rdquo;
                    </p>
                    <p className="t-rule ob-desk" />
                    <p className="t-d ob-desk">⏵⏵ auto mode on (shift+tab to cycle) · ← for agents</p>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </section>

        <section className="section" id="install" aria-labelledby="install-h">
          <div className="wrap">
            <div className="section-head">
              <h2 id="install-h">
                One line installs OnlyBash. <span className="muted">Linux, macOS and Windows.</span>
              </h2>
              <p>
                The script downloads the release for your system, checks it against checksums.txt and puts
                onlybash in ~/.local/bin. Nothing else to install.
              </p>
            </div>
            <div className="grid grid--top ob-install">
              <div className="span-7 stack-4">
                <div className="ob-cmd">
                  <code>{INSTALL_COMMAND}</code>
                  <CopyCommand text={INSTALL_COMMAND} label="Put the install command on the clipboard" />
                </div>
                <ul className="rows ob-rows">
                  <li>
                    <span className="rows__name">From source, with Go 1.26 or later</span>
                    <code className="rows__value">go install {REPO_GO_MODULE}/cmd/onlybash@latest</code>
                  </li>
                  <li>
                    <span className="rows__name">Windows</span>
                    <a className="rows__value link" href={REPO_RELEASES_URL}>
                      Download the .zip from releases
                    </a>
                  </li>
                  <li>
                    <span className="rows__name">Staying current</span>
                    <code className="rows__value">onlybash update</code>
                  </li>
                  <li>
                    <span className="rows__name">Questions before you start</span>
                    <a className="rows__value link" href="/faq">
                      Read the FAQ
                    </a>
                  </li>
                </ul>
              </div>
              <div className="span-4 start-9 ob-platforms" role="img" aria-label="Builds for Linux, macOS and Windows, on amd64 and arm64, written in Go">
                <div className="ob-plat">
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img src="/assets/icons/linux-tux.svg" alt="" width="34" height="40" />
                  <span>Linux</span>
                </div>
                <div className="ob-plat">
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img src="/assets/icons/apple.svg" alt="" width="33" height="40" />
                  <span>macOS</span>
                </div>
                <div className="ob-plat">
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img src="/assets/icons/windows.svg" alt="" width="40" height="40" />
                  <span>Windows</span>
                </div>
                <div className="ob-plat">
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img src="/assets/icons/go.svg" alt="" width="64" height="24" />
                  <span>amd64 and arm64</span>
                </div>
              </div>
            </div>
          </div>
        </section>

        <section className="section ground-surface" id="tools" aria-labelledby="tools-h">
          <div className="wrap">
            <div className="section-head">
              <h2 id="tools-h">
                The full tool list. <span className="muted">Five are always on.</span>
              </h2>
              <p>
                The bash tool does most of the work. The rest switch on with a flag or a setting, and risky
                shell commands wait for your approval.
              </p>
            </div>
            <div className="grid grid--top">
              <ul className="span-6 ob-tools" aria-label="Tools">
                {TOOLS.map((t) => (
                  <li key={t.name}>
                    <code>{t.name}</code>
                    <span>{t.when}</span>
                  </li>
                ))}
              </ul>
              <div
                className="span-6 start-7 ob-frame"
                role="img"
                aria-label="OnlyBash asking before it runs a shell command: touch c.txt, with Yes, Yes and don't ask again, and No."
              >
                <div className="ob-term ob-term--light" aria-hidden="true">
                  <div className="ob-term__bar">
                    <span className="ob-term__dots">
                      <i />
                      <i />
                      <i />
                    </span>
                    <span>
                      <b>onlybash</b> · manual mode
                    </span>
                  </div>
                  <div className="ob-term__screen">
                    <p>
                      <span className="t-w">❯</span> Run the shell command: touch c.txt
                    </p>
                    <p>
                      <span className="t-w">●</span> Bash<span className="t-d">(touch c.txt)</span>
                    </p>
                    <p className="t-rule" />
                    <p className="t-in">Bash command</p>
                    <p className="t-in t-w">touch c.txt</p>
                    <p className="t-in">Do you want to proceed?</p>
                    <p className="t-in t-sel">❯ 1. Yes</p>
                    <p className="t-in">&nbsp;&nbsp;2. Yes, and don&rsquo;t ask again for `touch` commands</p>
                    <p className="t-in">&nbsp;&nbsp;3. No, and tell OnlyBash what to do differently</p>
                    <p className="t-in t-d">↑/↓ to navigate · enter to submit · esc to cancel</p>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </section>

        <section className="section statement ground-inverse" id="workflow" data-moment="word-highlight" aria-label="How OnlyBash works">
          <div className="wrap">
            <p className="mo-wh__text">
              OnlyBash gives a model a shell, a short tool set, a sandbox, a budget and a transcript it can edit.
              It never hands the model <strong>a workflow</strong>.
            </p>
          </div>
        </section>

        <section className="section" id="providers" aria-labelledby="providers-h">
          <div className="wrap">
            <div className="section-head">
              <h2 id="providers-h">
                Works with 21 providers. <span className="muted">Or a model on your laptop.</span>
              </h2>
              <p>
                Sign in with a ChatGPT plan, set an API key, or point OnlyBash at Ollama, LM Studio, vLLM or
                llama.cpp. Each provider&rsquo;s models are listed for you.{" "}
                <a className="link" href="/guides/connect-provider">
                  Read the provider guide
                </a>
              </p>
            </div>
            <ul className="ob-providers" aria-label="Providers">
              {PROVIDERS.map((p) => (
                <li key={p.name}>
                  {p.icon ? (
                    // eslint-disable-next-line @next/next/no-img-element
                    <img src={`/assets/icons/${p.icon}`} alt="" width="32" height="32" loading="lazy" />
                  ) : (
                    <Glyph kind={p.glyph!} />
                  )}
                  <span>{p.name}</span>
                  {p.local ? <span className="ob-local">Local</span> : null}
                </li>
              ))}
            </ul>
          </div>
        </section>

        <section className="section" id="api" aria-labelledby="api-h">
          <div className="wrap">
            <div className="grid grid--top">
              <div className="span-5 stack-4">
                <h2 id="api-h">One daemon, every client</h2>
                <p className="t-lead">
                  The terminal UI is one client of a local daemon. Your scripts use the same HTTP API, follow its
                  event stream, or run one task with onlybash -p.
                </p>
                <p>Sessions on other machines join over NATS, and MCP servers add their tools.</p>
                <p>
                  <a className="link" href="/docs#api">
                    Read the API reference
                  </a>
                </p>
              </div>
              <div className="span-6 start-7 panel ob-diagram">
                <div className="dg" data-diagram="">
                  <script type="application/json" dangerouslySetInnerHTML={{ __html: JSON.stringify(HUB) }} />
                </div>
              </div>
            </div>
          </div>
        </section>
      </main>

      <footer className="footer closing" id="contact" aria-labelledby="close-h">
        <div className="wrap">
          <div className="closing__cta close--type">
            <div className="section-head">
              <h2 id="close-h">Install OnlyBash</h2>
              <p>Free under Apache-2.0. One binary, about 7&nbsp;MB to download.</p>
            </div>
            <a className="btn btn--primary btn--xl btn--wide" href="#install">
              Install OnlyBash
              {ARROW}
            </a>
          </div>
          <div className="closing__links">
            <div className="grid">
              <div className="span-4 stack-4">
                <a className="nav__logo" href="#top">
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img className="ob-logo" src="/onlybash-mark-light.png" alt="" width="24" height="24" />
                  OnlyBash
                </a>
                <p className="footer__lede">An open-source coding agent and agent runtime, written in Go.</p>
              </div>
              <div className="span-2 footer__col">
                <h3>Learn</h3>
                <ul>
                  <li><a href="/docs">Docs</a></li>
                  <li><a href="/guides">Guides</a></li>
                  <li><a href="/faq">FAQ</a></li>
                  <li><a href="/llms.txt">llms.txt</a></li>
                </ul>
              </div>
              <div className="span-2 footer__col">
                <h3>Project</h3>
                <ul>
                  <li><a href={REPO_URL}>GitHub</a></li>
                  <li><a href={REPO_RELEASES_URL}>Releases</a></li>
                  <li><a href={REPO_CHANGELOG_URL}>Changelog</a></li>
                  <li><a href={REPO_ISSUES_URL}>Issues</a></li>
                </ul>
              </div>
              <div className="span-2 footer__col">
                <h3>Trust</h3>
                <ul>
                  <li><a href={REPO_LICENSE_URL}>Licence</a></li>
                  <li><a href={REPO_SECURITY_URL}>Security</a></li>
                  <li><a href="/privacy">Privacy</a></li>
                  <li><a href="/terms">Terms</a></li>
                </ul>
              </div>
              <div className="span-2 footer__col">
                <h3>Talk</h3>
                <ul>
                  <li><a href="/contact">Contact</a></li>
                </ul>
              </div>
            </div>
            <div className="footer__legal">
              <span>&copy; 2026 OnlyBash</span>
              <div className="socials" />
              <span className="credits">Product names and logos are trademarks of their owners</span>
            </div>
          </div>
        </div>
      </footer>
    </>
  );
}
