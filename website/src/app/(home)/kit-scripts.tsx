"use client";

import { useEffect } from "react";

/**
 * Loads the design system's scripts once React has hydrated the page, in
 * order, so they enhance markup React already owns instead of racing it.
 * Without JavaScript the page reads in full: these only add motion.
 */
const KIT_SCRIPTS = [
  "/assets/system.js",
  "/assets/motion/motion.js",
  "/assets/layout/layout.js",
  "/assets/diagrams/mount.js",
];

export function KitScripts() {
  useEffect(() => {
    let cancelled = false;
    (async () => {
      for (const src of KIT_SCRIPTS) {
        if (cancelled || document.querySelector(`script[src="${src}"]`)) continue;
        await new Promise<void>((resolve) => {
          const el = document.createElement("script");
          el.type = "module";
          el.src = src;
          el.onload = () => resolve();
          el.onerror = () => resolve();
          document.body.appendChild(el);
        });
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);
  return null;
}
