import { HeroSection } from "@/components/sections/hero";
import { SimpleSection } from "@/components/sections/simple";
import { ProvidersSection } from "@/components/sections/providers";
import { ApiSection } from "@/components/sections/api";
import { InstallSection } from "@/components/sections/install";
import { CtaSection } from "@/components/sections/cta";
import { FaqSection } from "@/components/sections/faq";
import { CopyMarkdownButton } from "@/components/copy-markdown-button";

export default function Home() {
  return (
    <>
      <HeroSection />
      <div className="mx-auto max-w-6xl px-4 sm:px-6">
        <div className="flex flex-wrap items-center justify-between gap-3 py-2">
          <p className="font-mono text-[11px] text-muted/80">
            Prefer plain text? This page is available as Markdown.
          </p>
          <CopyMarkdownButton slug="home" />
        </div>
        <div className="h-px w-full hairline" />
      </div>
      <InstallSection />
      <FaqSection />
      <SimpleSection />
      <ProvidersSection />
      <ApiSection />
      <CtaSection />
    </>
  );
}
