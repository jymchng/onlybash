"use client";

import { useGSAP } from "@gsap/react";
import gsap from "gsap";
import { ScrollTrigger } from "gsap/ScrollTrigger";

gsap.registerPlugin(useGSAP, ScrollTrigger);

/**
 * Scroll-linked motion layered on top of the existing reveals:
 *   - a progress rail that scrubs with scroll position
 *   - each [data-parallax] card drifting at a slightly different rate
 *
 * Everything is inside gsap.matchMedia so reduced-motion users get a static
 * page, and useGSAP reverts every ScrollTrigger on unmount.
 */
export function GsapScroll({ selector = "[data-parallax]" }: { selector?: string }) {
  useGSAP(() => {
    const mm = gsap.matchMedia();

    mm.add("(prefers-reduced-motion: no-preference)", () => {
      gsap.to("[data-gsap-progress]", {
        scaleX: 1,
        ease: "none",
        scrollTrigger: {
          trigger: document.body,
          start: "top top",
          end: "max",
          scrub: 0.3,
        },
      });

      gsap.utils.toArray<HTMLElement>(selector).forEach((card, i) => {
        const depth = (i % 3) - 1; // -1, 0, 1
        gsap.fromTo(
          card,
          { y: depth * 14 },
          {
            y: depth * -14,
            ease: "none",
            scrollTrigger: {
              trigger: card,
              start: "top bottom",
              end: "bottom top",
              scrub: 0.6,
            },
          },
        );
      });
    });
  });

  return null;
}
