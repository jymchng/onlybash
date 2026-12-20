"use client";
import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";
import { cn } from "@/lib/utils";

const glass = cva(
  "relative overflow-hidden rounded-[18px] border",
  {
    variants: {
      blur: { sm: "", md: "", lg: "" },
      tint: {
        neutral: "border-[var(--glass-border)] bg-[var(--glass-bg)]",
        blue: "border-[var(--glass-border-2)] bg-[var(--glass-bg-2)]",
        rose: "border-[var(--glass-border-3)] bg-[var(--glass-bg-3)]",
      },
    },
    defaultVariants: { blur: "md", tint: "neutral" },
  },
);

export interface LiquidGlassCardProps
  extends React.HTMLAttributes<HTMLDivElement>,
    VariantProps<typeof glass> {
  sheen?: boolean;
}

export const LiquidGlassCard = React.forwardRef<HTMLDivElement, LiquidGlassCardProps>(
  ({ className, blur, tint, sheen = false, children, onPointerMove, ...props }, ref) => {
    const inner = React.useRef<HTMLDivElement>(null);
    React.useImperativeHandle(ref, () => inner.current as HTMLDivElement);
    const handleMove = (event: React.PointerEvent<HTMLDivElement>) => {
      onPointerMove?.(event);
      const el = inner.current;
      if (!sheen || !el) return;
      const rect = el.getBoundingClientRect();
      el.style.setProperty("--sheen-x", `${event.clientX - rect.left}px`);
      el.style.setProperty("--sheen-y", `${event.clientY - rect.top}px`);
    };
    return (
      <div
        ref={inner}
        onPointerMove={handleMove}
        className={cn(glass({ blur, tint }), "group", className)}
        {...props}
      >
        {sheen && (
          <div
            aria-hidden
            className="pointer-events-none absolute inset-0 opacity-0 transition-opacity duration-300 group-hover:opacity-100"
            style={{
              background:
                "radial-gradient(240px circle at var(--sheen-x, 50%) var(--sheen-y, 0%), var(--sheen-color), transparent 70%)",
            }}
          />
        )}
        <div className="relative">{children}</div>
      </div>
    );
  },
);
LiquidGlassCard.displayName = "LiquidGlassCard";
