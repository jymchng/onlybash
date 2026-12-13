/**
 * A sheen that sweeps across the gradient half of the headline.
 *
 * Additive: framer-motion owns the entrance, this only tints an overlay.
 * The sweep is a CSS animation (see .gsap-sheen in globals.css) rather than a
 * GSAP tween: the overlay lives inside framer-motion's animated <h1>, where a
 * JS tween applied its first frame and then never ticked. CSS keyframes are
 * unaffected by the parent's JS animation, and they stop under
 * prefers-reduced-motion.
 */
export function GsapSheen({ children }: { children: React.ReactNode }) {
  return (
    // The wrapper clips the sweep. Without overflow-hidden here the overlay's
    // translateX(130%) escaped the inline-block and widened the page on narrow
    // screens (it overflowed by 197px at 390px wide).
    <span className="relative inline-block max-w-full overflow-hidden align-baseline">
      {children}
      <span
        aria-hidden
        className="gsap-sheen pointer-events-none absolute inset-0 overflow-hidden rounded-sm"
      />
    </span>
  );
}
