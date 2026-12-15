import type { Metadata, Viewport } from "next";
import { Geist, Geist_Mono, Sora } from "next/font/google";
import "./globals.css";
import { QueryProvider } from "@/components/query-provider";
import { Ambient } from "@/components/ambient";
import { ThemeScript } from "@/components/theme-script";
import { SiteHeader } from "@/components/site-header";
import { SiteFooter } from "@/components/site-footer";
import { SITE_DESCRIPTION, SITE_OG_DESCRIPTION, SITE_TITLE, SITE_URL } from "@/lib/site";
import { StructuredData } from "@/components/structured-data";
import { REPO_URL } from "@/lib/site";

const geistSans = Geist({
  variable: "--font-geist-sans",
  subsets: ["latin"],
});

const geistMono = Geist_Mono({
  variable: "--font-geist-mono",
  subsets: ["latin"],
});

const sora = Sora({
  variable: "--font-display",
  subsets: ["latin"],
  weight: ["400", "500", "600", "700"],
});

export const metadata: Metadata = {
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

export const viewport: Viewport = {
  themeColor: [
    { media: "(prefers-color-scheme: light)", color: "#f5f5f7" },
    { media: "(prefers-color-scheme: dark)", color: "#0a0a0b" },
  ],
  width: "device-width",
  initialScale: 1,
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html
      lang="en"
      className={`${geistSans.variable} ${geistMono.variable} ${sora.variable} h-full antialiased`}
      suppressHydrationWarning
    >
      <head>
        <ThemeScript />
        <StructuredData />
      </head>
      <body className="min-h-full flex flex-col">
        <Ambient />
        <QueryProvider>
          <SiteHeader />
          <main className="flex-1">{children}</main>
          <SiteFooter />
        </QueryProvider>
      </body>
    </html>
  );
}
