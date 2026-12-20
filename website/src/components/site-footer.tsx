import Link from "next/link";
import Image from "next/image";
import {
  REPO_CHANGELOG_URL,
  REPO_ISSUES_URL,
  REPO_LICENSE_URL,
  REPO_RELEASES_URL,
  REPO_SECURITY_URL,
  REPO_URL,
} from "@/lib/site";

/** The inner pages' footer: the landing page's link columns, dense and small. */
const columns: { title: string; links: { href: string; label: string }[] }[] = [
  {
    title: "Learn",
    links: [
      { href: "/docs", label: "Docs" },
      { href: "/guides", label: "Guides" },
      { href: "/faq", label: "FAQ" },
      { href: "/llms.txt", label: "llms.txt" },
    ],
  },
  {
    title: "Project",
    links: [
      { href: REPO_URL, label: "GitHub" },
      { href: REPO_RELEASES_URL, label: "Releases" },
      { href: REPO_CHANGELOG_URL, label: "Changelog" },
      { href: REPO_ISSUES_URL, label: "Issues" },
    ],
  },
  {
    title: "Trust",
    links: [
      { href: REPO_LICENSE_URL, label: "Licence" },
      { href: REPO_SECURITY_URL, label: "Security" },
      { href: "/privacy", label: "Privacy" },
      { href: "/terms", label: "Terms" },
    ],
  },
  {
    title: "Talk",
    links: [{ href: "/contact", label: "Contact" }],
  },
];

export function SiteFooter() {
  return (
    <footer className="mt-24 bg-[#f5f5f7] px-5 pb-10 pt-12 text-[12px] sm:px-8">
      <div className="mx-auto max-w-[1280px] border-t border-[var(--glass-border-3)] pt-10">
        <div className="grid gap-8 sm:grid-cols-2 lg:grid-cols-[2fr_repeat(4,1fr)]">
          <div>
            <Link href="/" className="inline-flex h-11 items-center gap-2 text-[17px] font-semibold tracking-[-0.02em] text-foreground">
              <Image src="/onlybash-mark-light.png" alt="" width={24} height={24} className="size-6 rounded-md" />
              OnlyBash
            </Link>
            <p className="mt-2 max-w-xs text-[14px] leading-6 text-muted">
              An open-source coding agent and agent runtime, written in Go. Free under Apache-2.0.
            </p>
          </div>
          {columns.map((col) => (
            <div key={col.title}>
              <h3 className="text-[12px] font-semibold text-foreground">{col.title}</h3>
              <ul className="mt-2">
                {col.links.map((l) => (
                  <li key={l.href}>
                    {l.href.startsWith("/") ? (
                      <Link href={l.href} className="inline-flex h-9 items-center text-muted transition-colors hover:text-foreground hover:underline">
                        {l.label}
                      </Link>
                    ) : (
                      <a href={l.href} className="inline-flex h-9 items-center text-muted transition-colors hover:text-foreground hover:underline">
                        {l.label}
                      </a>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
        <div className="mt-10 flex flex-col gap-2 border-t border-[var(--glass-border-3)] pt-5 text-muted sm:flex-row sm:justify-between">
          <p>&copy; 2026 OnlyBash</p>
          <p>Product names and logos are trademarks of their owners</p>
        </div>
      </div>
    </footer>
  );
}
