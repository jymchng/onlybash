"use client";
import * as React from "react";
import { motion, type HTMLMotionProps } from "framer-motion";
import { Loader2 } from "lucide-react";
import { cn } from "@/lib/utils";

const SIZES = { sm: "h-8 px-4 text-xs", md: "h-10 px-6 text-sm", lg: "h-12 px-8 text-base" } as const;
const TONES = {
  light:
    "border-[var(--glass-border-3)] bg-[var(--glass-bg)] text-foreground hover:bg-surface",
  dark: "border-transparent bg-foreground text-background hover:opacity-90",
  accent: "border-transparent bg-accent text-white hover:bg-[#0077ed]",
} as const;

export interface LiquidGlassButtonProps extends Omit<HTMLMotionProps<"button">, "children" | "ref"> {
  children?: React.ReactNode;
  size?: keyof typeof SIZES;
  tone?: keyof typeof TONES;
  loading?: boolean;
}

export const LiquidGlassButton = React.forwardRef<HTMLButtonElement, LiquidGlassButtonProps>(
  ({ className, size = "md", tone = "light", loading = false, disabled, children, ...props }, ref) => {
    return (
      <motion.button
        ref={ref}
        type="button"
        disabled={disabled || loading}
        aria-busy={loading || undefined}
        whileHover={{ scale: 1.03 }}
        whileTap={{ scale: 0.95, scaleX: 1.04 }}
        transition={{ type: "spring", stiffness: 520, damping: 24 }}
        className={cn(
          "relative inline-flex items-center justify-center gap-2 overflow-hidden rounded-full border font-medium shadow-[0_1px_2px_var(--glass-shadow)] backdrop-blur-xl transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-foreground/40 focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:pointer-events-none disabled:opacity-50",
          SIZES[size],
          TONES[tone],
          className,
        )}
        {...props}
      >
        <span
          aria-hidden
          className="pointer-events-none absolute inset-x-4 top-px h-px bg-gradient-to-r from-transparent via-[var(--glass-highlight)] to-transparent"
        />
        {loading && <Loader2 aria-hidden className="size-4 animate-spin motion-reduce:animate-none" />}
        {children}
      </motion.button>
    );
  },
);
LiquidGlassButton.displayName = "LiquidGlassButton";
