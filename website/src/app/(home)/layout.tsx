import type { Metadata, Viewport } from "next";
import { Geist, Geist_Mono } from "next/font/google";
import { baseMetadata, baseViewport } from "@/lib/metadata";
import { StructuredData } from "@/components/structured-data";
import { KitScripts } from "./kit-scripts";

/*
 * The landing page's own root layout. It carries the gallery design system
 * (public/assets: system.css and the motion, layout, UI and diagram layers)
 * and none of the inner pages' Tailwind, so the first page stays light.
 *
 * Plan line 1 — kind: software (developer tool; page type software, site-kind software).
 * Plan line 2 — the look is the owner's chosen Refero style (a gallery-white
 *   canvas #f5f5f7, ink #1d1d1f, one blue #0071e3 for the filled action,
 *   #0066cc for links, pill buttons, centred headlines, sections parted by
 *   ground tints), so hero centred, buttons pill, nav-centre, close-type,
 *   footer-columns and rhythm dark-band are set by that style, not dealt;
 *   moment word-highlight (dealt); no shader effect or scene (the style has
 *   no decorative grounds, and the page stays light).
 */

const geistSans = Geist({ variable: "--font-geist-sans", subsets: ["latin"] });
const geistMono = Geist_Mono({ variable: "--font-geist-mono", subsets: ["latin"] });

export const metadata: Metadata = baseMetadata;
export const viewport: Viewport = { ...baseViewport, viewportFit: "cover" };

const kitStyles = [
  "/assets/system.css",
  "/assets/ui/cards.css",
  "/assets/motion/motion.css",
  "/assets/layout/layout.css",
  "/assets/icons/icon.css",
  "/assets/ui/base.css",
  "/assets/diagrams/diagram.css",
  "/assets/moments/word-highlight/moment.css",
  "/assets/onlybash.css",
];

export default function HomeLayout({ children }: { children: React.ReactNode }) {
  return (
    <html
      lang="en"
      data-type="software"
      data-radius="soft"
      data-buttons="pill"
      data-motion=""
      className={`${geistSans.variable} ${geistMono.variable}`}
      suppressHydrationWarning
    >
      <head>
        <meta name="site-kind" content="software" />
        <meta name="page-type" content="software" />
        {kitStyles.map((href) => (
          <link key={href} rel="stylesheet" href={href} precedence="default" />
        ))}
        {/* The hero's entrance and the moments' guard, before the first paint (motion.md). */}
        <script
          dangerouslySetInnerHTML={{
            __html:
              "document.documentElement.classList.add('m-enter','mo-js');setTimeout(function(){document.documentElement.classList.add('m-enter-done')},700);setTimeout(function(){document.documentElement.classList.add('mo-safe')},2500)",
          }}
        />
        <StructuredData />
      </head>
      <body>
        {children}
        <KitScripts />
      </body>
    </html>
  );
}
