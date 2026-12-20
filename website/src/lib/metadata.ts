import type { Metadata, Viewport } from "next";
import { REPO_URL, SITE_DESCRIPTION, SITE_OG_DESCRIPTION, SITE_TITLE, SITE_URL } from "@/lib/site";

/** Metadata shared by both root layouts: the landing page's and the inner pages'. */
export const baseMetadata: Metadata = {
  metadataBase: new URL(SITE_URL),
  title: {
    default: SITE_TITLE,
    template: "%s · OnlyBash",
  },
  description: SITE_DESCRIPTION,
  keywords: [
    "agents",
    "Go",
    "autonomous agents",
    "agent API",
    "agent runtime",
    "sandbox",
    "LLM",
    "infrastructure",
    "Claude Code alternative",
    "local LLM",
    "Ollama",
    "MCP",
  ],
  applicationName: "OnlyBash",
  authors: [{ name: "OnlyBash", url: REPO_URL }],
  creator: "OnlyBash",
  publisher: "OnlyBash",
  alternates: {
    canonical: "/",
    types: { "text/markdown": `${SITE_URL}/api/markdown/home` },
  },
  openGraph: {
    type: "website",
    siteName: "OnlyBash",
    url: SITE_URL,
    title: SITE_TITLE,
    description: SITE_OG_DESCRIPTION,
    locale: "en_US",
    images: [
      {
        url: "/og-image.png",
        width: 1200,
        height: 630,
        alt: "OnlyBash — an agent with a shell, autonomous agent infrastructure in Go",
      },
    ],
  },
  // twitter.title and twitter.description are left to each page: Next.js
  // falls back to that page's own title and description, so a shared card
  // does not overwrite every page's headline.
  twitter: {
    card: "summary_large_image",
    images: ["/og-image.png"],
  },
  category: "technology",
  robots: {
    index: true,
    follow: true,
    googleBot: { index: true, follow: true, "max-image-preview": "large" },
  },
  icons: {
    icon: [{ url: "/icon.png", type: "image/png", sizes: "64x64" }],
    apple: [{ url: "/onlybash-mark-light.png", sizes: "512x512" }],
  },
};

export const baseViewport: Viewport = {
  themeColor: "#f5f5f7",
  width: "device-width",
  initialScale: 1,
};

