"use client";

import { useGSAP } from "@gsap/react";
import gsap from "gsap";

gsap.registerPlugin(useGSAP);

/**
 * A slow ambient drift for the background orbs. The CSS keyframes still run;
 * this adds a second, slower motion on top so the field never looks static.
 */
export function GsapOrbs() {
  useGSAP(() => {
    const mm = gsap.matchMedia();

    mm.add("(prefers-reduced-motion: no-preference)", () => {
      gsap.utils.toArray<HTMLElement>(".ambient .orb").forEach((orb, i) => {
        const distance = 18 + i * 9;
        gsap.to(orb, {
          x: () => gsap.utils.random(-distance, distance),
          y: () => gsap.utils.random(-distance, distance),
          scale: () => gsap.utils.random(0.95, 1.08),
          duration: 9 + i * 3,
          ease: "sine.inOut",
          repeat: -1,
          yoyo: true,
          repeatRefresh: true,
          delay: i * 0.7,
        });
      });
    });
  });

  return null;
}
