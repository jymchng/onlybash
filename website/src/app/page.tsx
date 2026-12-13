import { HeroSection } from "@/components/sections/hero";
import { SimpleSection } from "@/components/sections/simple";
import { ProvidersSection } from "@/components/sections/providers";
import { InstallSection } from "@/components/sections/install";
import { CtaSection } from "@/components/sections/cta";
import { FaqSection } from "@/components/sections/faq";

export default function Home() {
  return (
    <>
      <HeroSection />
      <InstallSection />
      <FaqSection />
      <SimpleSection />
      <ProvidersSection />
      <CtaSection />
    </>
  );
}
