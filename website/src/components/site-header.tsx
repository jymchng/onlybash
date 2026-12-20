"use client";

import { useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import Image from "next/image";
import { Menu, X } from "lucide-react";
import { cn } from "@/lib/utils";
import { REPO_URL } from "@/lib/site";

/**
 * The inner pages' bar: the landing page's nav in Tailwind, a white frosted
 * strip with the name on the left, the sections in the middle and the one
 * filled action on the right.
 */
const links = [
  { href: "/#install", label: "Install" },
  { href: "/#tools", label: "Tools" },
  { href: "/#providers", label: "Providers" },
  { href: "/docs", label: "Docs" },
  { href: "/guides", label: "Guides" },
  { href: "/faq", label: "FAQ" },
];

export function SiteHeader() {
  const pathname = usePathname();
  const [open, setOpen] = useState(false);
  const current = (href: string) => !href.includes("#") && pathname.startsWith(href);

  return (
    <header className="sticky top-0 z-50 border-b border-[var(--glass-border-2)] bg-white/80 backdrop-blur-xl backdrop-saturate-150">
      <div className="mx-auto flex h-14 max-w-[1280px] items-center justify-between gap-4 px-5 sm:px-8">
        <Link href="/" className="flex h-11 items-center gap-2 text-[17px] font-semibold tracking-[-0.02em] text-foreground">
          <Image src="/onlybash-mark-light.png" alt="" width={24} height={24} priority className="size-6 rounded-md" />
          OnlyBash
        </Link>

        <nav className="hidden items-center gap-1 lg:flex" aria-label="Primary">
          {links.map((l) => (
            <Link
              key={l.href}
              href={l.href}
              aria-current={current(l.href) ? "page" : undefined}
              className={cn(
                "inline-flex h-11 items-center px-3 text-[14px] transition-colors hover:text-foreground",
                current(l.href) ? "font-medium text-foreground" : "text-foreground/80",
              )}
            >
              {l.label}
            </Link>
          ))}
        </nav>

        <div className="hidden items-center gap-2 lg:flex">
          <a href={REPO_URL} className="inline-flex h-11 items-center px-3 text-[14px] text-foreground/80 transition-colors hover:text-foreground">
            GitHub
          </a>
          <Link
            href="/#install"
            className="inline-flex h-9 items-center rounded-full bg-accent px-[18px] text-[14px] font-medium text-white transition-colors hover:bg-[#0077ed] active:scale-[0.98]"
          >
            Install OnlyBash
          </Link>
        </div>

        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          aria-label={open ? "Close menu" : "Open menu"}
          className="grid size-11 place-items-center rounded-full text-foreground lg:hidden"
        >
          {open ? <X className="size-5" /> : <Menu className="size-5" />}
        </button>
      </div>

      {open && (
        <nav className="border-t border-[var(--glass-border-2)] bg-white px-5 pb-5 pt-2 lg:hidden" aria-label="Mobile">
          {links.map((l) => (
            <Link
              key={l.href}
              href={l.href}
              onClick={() => setOpen(false)}
              className="flex h-12 items-center border-b border-[var(--glass-border-2)] text-[17px] text-foreground"
            >
              {l.label}
            </Link>
          ))}
          <a href={REPO_URL} className="flex h-12 items-center border-b border-[var(--glass-border-2)] text-[17px] text-foreground">
            GitHub
          </a>
          <Link
            href="/#install"
            onClick={() => setOpen(false)}
            className="mt-4 flex h-12 items-center justify-center rounded-full bg-accent text-[17px] font-medium text-white"
          >
            Install OnlyBash
          </Link>
        </nav>
      )}
    </header>
  );
}
