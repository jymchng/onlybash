import type { Metadata, Viewport } from "next";
import { Geist, Geist_Mono, Sora } from "next/font/google";
import "./globals.css";
import { QueryProvider } from "@/components/query-provider";
import { Ambient } from "@/components/ambient";
import { ThemeScript } from "@/components/theme-script";
import { SiteHeader } from "@/components/site-header";
import { SiteFooter } from "@/components/site-footer";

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

const siteUrl = process.env.NEXT_PUBLIC_SITE_URL ?? "https://onlybash.dev";
const title = "OnlyBash — Autonomous agent infrastructure in Go";
const description =
  "An Agent API over a model-first runtime, wired together by a distributed session fabric. Standardise how agents communicate, not how they think or execute.";

export const metadata: Metadata = {
  metadataBase: new URL(siteUrl),
  title: {
    default: title,
    template: "%s · OnlyBash",
  },
  description,
  keywords: ["agents", "Go", "agent API", "agent runtime", "sandbox", "LLM", "infrastructure"],
  applicationName: "OnlyBash",
  authors: [{ name: "OnlyBash", url: "https://github.com/jymchng/onlybash" }],
  creator: "OnlyBash",
  publisher: "OnlyBash",
  alternates: {
    canonical: "/",
  },
  openGraph: {
    type: "website",
    siteName: "OnlyBash",
    url: siteUrl,
    title,
    description:
      "An Agent API over a model-first runtime, wired together by a distributed session fabric.",
    locale: "en_US",
    images: [
      {
        url: "/opengraph-image",
        width: 1200,
        height: 630,
        alt: "OnlyBash — Autonomous agent infrastructure in Go",
      },
      {
        url: "/onlybash-wordmark-dark.png",
        width: 1982,
        height: 528,
        alt: "OnlyBash",
      },
    ],
  },
  twitter: {
    card: "summary_large_image",
    title,
    description:
      "An Agent API over a model-first runtime, wired together by a distributed session fabric.",
    images: ["/opengraph-image"],
  },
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
