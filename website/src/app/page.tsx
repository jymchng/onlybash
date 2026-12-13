import { HeroSection } from "@/components/sections/hero";
import { SimpleSection } from "@/components/sections/simple";
import { ProvidersSection } from "@/components/sections/providers";
import { InstallSection } from "@/components/sections/install";
import { CtaSection } from "@/components/sections/cta";
import { FaqSection } from "@/components/sections/faq";
import { GsapOrbs } from "@/components/gsap-orbs";
import { GsapScroll } from "@/components/gsap-scroll";
import { GsapMagnetic } from "@/components/gsap-magnetic";

export default function Home() {
  return (
    <>
      <GsapOrbs />
      <GsapScroll />
      <GsapMagnetic />
      {/* Scroll progress rail: decorative, so hidden from assistive tech. */}
      <div aria-hidden className="fixed inset-x-0 top-0 z-[60] h-px">
        <div
          data-gsap-progress
          className="h-px origin-left scale-x-0 bg-foreground/40"
        />
      </div>
      <HeroSection />
      <InstallSection />
      <FaqSection />
      <SimpleSection />
      <ProvidersSection />
      <CtaSection />
    </>
  );
}
