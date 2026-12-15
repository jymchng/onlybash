"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import Image from "next/image";
import { Menu, X } from "lucide-react";
import { LiquidGlassButton } from "@/components/ui/liquid-glass-button";
import { ThemeToggle } from "@/components/theme-toggle";
import { cn } from "@/lib/utils";
import { REPO_URL } from "@/lib/site";

// The Install button already covers the install anchor, so the nav does not
// repeat it.
const links = [
  { href: "/#tools", label: "Tools" },
  { href: "/#providers", label: "Providers" },
  { href: "/docs#api", label: "API" },
  { href: "/docs", label: "Docs" },
  { href: "/guides", label: "Guides" },
  { href: "/faq", label: "FAQ" },
];

export function SiteHeader() {
  const pathname = usePathname();
  const [open, setOpen] = useState(false);
  const [scrolled, setScrolled] = useState(false);

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 24);
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);

  return (
    <header className="sticky top-0 z-50 px-4 pt-4 sm:px-6">
      <div
        className={cn(
          "mx-auto flex max-w-6xl items-center justify-between gap-4 rounded-2xl border px-4 py-2.5 transition-all duration-300 sm:px-5",
          scrolled
            ? "border-[var(--glass-border-2)] bg-[var(--glass-bg-3)] shadow-[0_8px_30px_var(--glass-shadow)] backdrop-blur-2xl"
            : "border-[var(--glass-border)] bg-[var(--glass-bg)] backdrop-blur-xl",
        )}
      >
        <Link href="/" className="group flex items-center gap-2.5">
          <Image
            src="/onlybash-mark-light.png"
            alt=""
            width={30}
            height={30}
            priority
            className="size-[30px] rounded-lg dark:hidden"
          />
          <Image
            src="/onlybash-mark-dark.png"
            alt=""
            width={30}
            height={30}
            priority
            className="hidden size-[30px] rounded-lg dark:block"
          />
          <span className="font-[family-name:var(--font-display)] text-[18px] font-semibold tracking-[-0.025em] text-foreground">
            only<span className="text-muted">Bash</span>
          </span>
        </Link>

        <nav className="hidden items-center gap-1 lg:flex" aria-label="Primary">
          {links.map((l) => (
            <Link
              key={l.href}
              href={l.href}
              aria-current={
                !l.href.includes("#") && pathname.startsWith(l.href)
                  ? "page"
                  : undefined
              }
              className={cn(
                "inline-flex h-9 items-center rounded-full px-3 text-sm transition-colors hover:bg-foreground/[0.05] hover:text-foreground",
                !l.href.includes("#") && pathname.startsWith(l.href)
                  ? "bg-foreground/[0.06] font-medium text-foreground"
                  : "text-muted",
              )}
            >
              {l.label}
            </Link>
          ))}
        </nav>

        <div className="hidden items-center gap-2 lg:flex">
          <ThemeToggle />
          <a
            href={REPO_URL}
            target="_blank"
            rel="noreferrer"
            className="inline-flex h-9 items-center rounded-full px-3 text-sm text-muted transition-colors hover:text-foreground"
          >
            GitHub
          </a>
          <Link href="/#install">
            <LiquidGlassButton size="sm" tone="accent">
              Install
            </LiquidGlassButton>
          </Link>
        </div>

        <div className="flex items-center gap-2 lg:hidden">
          <ThemeToggle />
          <button
            type="button"
            onClick={() => setOpen((v) => !v)}
            aria-expanded={open}
            aria-label={open ? "Close menu" : "Open menu"}
            className="grid size-9 place-items-center rounded-xl border border-[var(--glass-border-3)] bg-[var(--glass-bg)] text-foreground"
          >
            {open ? <X className="size-4" /> : <Menu className="size-4" />}
          </button>
        </div>
      </div>

      {open && (
        <div className="mx-auto mt-2 max-w-6xl rounded-2xl border border-[var(--glass-border-2)] bg-[var(--glass-bg-3)] p-3 backdrop-blur-2xl lg:hidden">
          <nav className="flex flex-col" aria-label="Mobile">
            {links.map((l) => (
              <Link
                key={l.href}
                href={l.href}
                onClick={() => setOpen(false)}
                className="flex h-11 items-center rounded-xl px-3 text-sm text-muted hover:bg-foreground/[0.05] hover:text-foreground"
              >
                {l.label}
              </Link>
            ))}
            <a
              href={REPO_URL}
              target="_blank"
              rel="noreferrer"
              className="flex h-11 items-center rounded-xl px-3 text-sm text-muted hover:bg-foreground/[0.05] hover:text-foreground"
            >
              GitHub
            </a>
            <Link
              href="/#install"
              onClick={() => setOpen(false)}
              className="mt-2"
            >
              <LiquidGlassButton size="sm" tone="accent" className="w-full">
                Install
              </LiquidGlassButton>
            </Link>
          </nav>
        </div>
      )}
    </header>
  );
}
