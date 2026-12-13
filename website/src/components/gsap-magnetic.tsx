"use client";

import { useGSAP } from "@gsap/react";
import gsap from "gsap";

gsap.registerPlugin(useGSAP);

/**
 * Magnetic hover: the card leans a few pixels toward the pointer and springs
 * back on leave. Only x/y/rotation are touched, so the framer-motion
 * transforms on the same element are unaffected.
 */
export function GsapMagnetic({ selector = "[data-magnetic]" }: { selector?: string }) {
  useGSAP(() => {
    const mm = gsap.matchMedia();

    mm.add("(prefers-reduced-motion: no-preference) and (pointer: fine)", () => {
      const cleanups = gsap.utils.toArray<HTMLElement>(selector).map((el) => {
        const xTo = gsap.quickTo(el, "x", { duration: 0.5, ease: "power3.out" });
        const yTo = gsap.quickTo(el, "y", { duration: 0.5, ease: "power3.out" });
        const rTo = gsap.quickTo(el, "rotation", { duration: 0.6, ease: "power3.out" });

        const onMove = (event: PointerEvent) => {
          const rect = el.getBoundingClientRect();
          const dx = (event.clientX - rect.left) / rect.width - 0.5;
          const dy = (event.clientY - rect.top) / rect.height - 0.5;
          xTo(dx * 8);
          yTo(dy * 6);
          rTo(dx * 1.2);
        };
        const onLeave = () => {
          xTo(0);
          yTo(0);
          rTo(0);
        };

        el.addEventListener("pointermove", onMove);
        el.addEventListener("pointerleave", onLeave);
        return () => {
          el.removeEventListener("pointermove", onMove);
          el.removeEventListener("pointerleave", onLeave);
        };
      });

      return () => cleanups.forEach((fn) => fn());
    });
  });

  return null;
}
