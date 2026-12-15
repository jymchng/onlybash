import Link from "next/link";
import Image from "next/image";

interface FooterLink {
  href: string;
  label: string;
  external?: boolean;
}

const columns: { title: string; links: FooterLink[] }[] = [
  {
    title: "Product",
    links: [
      { href: "/#simple", label: "Tools" },
      { href: "/#providers", label: "Providers" },
      { href: "/#api", label: "Agent API" },
      { href: "/#install", label: "Install" },
    ],
  },
  {
    title: "Docs",
    links: [
      { href: "/docs", label: "Documentation" },
      { href: "/guides", label: "All guides" },
      { href: "/faq", label: "FAQ" },
      { href: "/guides/configuration", label: "Configuration" },
      { href: "/guides/local-provider", label: "Local providers" },
    ],
  },
  {
    title: "Company",
    links: [
      { href: "/contact", label: "Contact" },
      { href: "mailto:hi@uvwx.ai", label: "hi@uvwx.ai", external: true },
      { href: "/terms", label: "Terms of Service" },
      { href: "/privacy", label: "Privacy Policy" },
    ],
  },
  {
    title: "Project",
    links: [
      { href: "https://github.com/jymchng/onlybash", label: "GitHub", external: true },
      { href: "https://github.com/jymchng/onlybash/releases", label: "Releases", external: true },
      { href: "https://github.com/jymchng/onlybash/blob/main/CHANGELOG.md", label: "Changelog", external: true },
      { href: "https://github.com/jymchng/onlybash/blob/main/LICENSE", label: "License", external: true },
    ],
  },
];

export function SiteFooter() {
  return (
    <footer className="mt-24 border-t border-[var(--glass-border-2)] px-4 pb-10 pt-12 sm:px-6">
      <div className="mx-auto max-w-6xl">
        <div className="grid gap-10 sm:grid-cols-2 lg:grid-cols-[1.4fr_repeat(4,1fr)]">
          <div>
            <Link href="/" className="inline-flex items-center gap-3">
              <Image
                src="/onlybash-mark-light.png"
                alt=""
                width={40}
                height={40}
                className="size-10 rounded-xl dark:hidden"
              />
              <Image
                src="/onlybash-mark-dark.png"
                alt=""
                width={40}
                height={40}
                className="hidden size-10 rounded-xl dark:block"
              />
              <span className="font-[family-name:var(--font-display)] text-xl font-semibold tracking-[-0.02em] text-foreground">
                only<span className="text-muted">Bash</span>
              </span>
            </Link>
            <p className="mt-4 max-w-xs text-sm leading-6 text-muted">
              Autonomous agent infrastructure in Go. An Agent API over a
              model-first runtime, wired together by a distributed session
              fabric.
            </p>
          </div>

          {columns.map((col) => (
            <div key={col.title}>
              <h3 className="text-xs font-semibold uppercase tracking-[0.16em] text-muted">
                {col.title}
              </h3>
              <ul className="mt-3 space-y-2">
                {col.links.map((l) => (
                  <li key={l.href}>
                    {l.external ? (
                      <a
                        href={l.href}
                        target="_blank"
                        rel="noreferrer"
                        className="text-sm text-muted transition-colors hover:text-foreground"
                      >
                        {l.label}
                      </a>
                    ) : (
                      <Link
                        href={l.href}
                        className="text-sm text-muted transition-colors hover:text-foreground"
                      >
                        {l.label}
                      </Link>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>

        <div className="mt-12 flex flex-col gap-3 border-t border-[var(--glass-border-2)] pt-6 text-xs text-muted sm:flex-row sm:items-center sm:justify-between">
          <p>
            Standardise how agents communicate, but do not standardise how they think
            or execute.
          </p>
          <p className="font-mono">MIT licensed · Built in Go</p>
        </div>
      </div>
    </footer>
  );
}
