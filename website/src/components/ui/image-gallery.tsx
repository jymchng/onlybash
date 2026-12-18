"use client";

/**
 * Adapted from the cpnui `image-gallery` component (MIT): selectable
 * thumbnails, an active-image announcement and bounded previous/next
 * navigation, restyled for the site's neutral palette and 952×584 terminal
 * captures. The registry has no xterm.js terminal component, so the live
 * terminal is rendered directly with @xterm/xterm (see terminal-replay.tsx).
 */
import * as React from "react";
import Image from "next/image";
import { ChevronLeft, ChevronRight } from "lucide-react";
import { cn } from "@/lib/utils";
import { TUI_SHOT_HEIGHT, TUI_SHOT_WIDTH } from "@/lib/tui";

export interface GalleryImage {
  src: string;
  alt: string;
  label?: string;
}

export interface ImageGalleryProps {
  images: GalleryImage[];
  index?: number;
  onChange?: (index: number) => void;
  className?: string;
}

export function ImageGallery({
  images,
  index = 0,
  onChange,
  className,
}: ImageGalleryProps) {
  const [active, setActive] = React.useState(index);
  const current = images[Math.min(active, Math.max(0, images.length - 1))];

  const select = (next: number) => {
    const safe = (next + images.length) % images.length;
    setActive(safe);
    onChange?.(safe);
  };

  if (!current) {
    return (
      <div
        role="status"
        className="grid aspect-[952/584] place-items-center rounded-xl text-sm text-muted"
      >
        No screenshots available.
      </div>
    );
  }

  return (
    <div className={cn("w-full min-w-0 max-w-full space-y-3", className)}>
      <div className="relative aspect-[952/584] w-full min-w-0 overflow-hidden rounded-xl bg-[#1d1d1f] ring-1 ring-white/[0.06]">
        <Image
          key={current.src}
          src={current.src}
          alt={current.alt}
          fill
          sizes="(max-width: 768px) 100vw, 900px"
          className="object-contain"
        />
        <button
          type="button"
          aria-label="Previous screenshot"
          onClick={() => select(active - 1)}
          className="absolute left-3 top-1/2 grid size-9 -translate-y-1/2 place-items-center rounded-full border border-white/15 bg-black/45 text-[#f5f5f7] backdrop-blur-md transition-colors hover:bg-black/65 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-white"
        >
          <ChevronLeft className="size-4" aria-hidden />
        </button>
        <button
          type="button"
          aria-label="Next screenshot"
          onClick={() => select(active + 1)}
          className="absolute right-3 top-1/2 grid size-9 -translate-y-1/2 place-items-center rounded-full border border-white/15 bg-black/45 text-[#f5f5f7] backdrop-blur-md transition-colors hover:bg-black/65 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-white"
        >
          <ChevronRight className="size-4" aria-hidden />
        </button>
        <span
          aria-live="polite"
          className="absolute bottom-3 right-3 rounded-full border border-white/15 bg-black/55 px-2.5 py-1 font-mono text-[11px] text-[#f5f5f7] backdrop-blur-md tnum"
        >
          {active + 1} / {images.length}
        </span>
      </div>

      <div
        role="group"
        aria-label="Choose a screenshot"
        className="scroll-thin flex w-full min-w-0 max-w-full gap-2 overflow-x-auto px-0.5 pb-1"
      >
        {images.map((image, i) => (
          <button
            key={`${image.src}-${i}`}
            type="button"
            aria-label={`Show screenshot ${i + 1}${image.label ? `: ${image.label}` : ""}`}
            aria-pressed={active === i}
            onClick={() => select(i)}
            className={cn(
              "relative aspect-[952/584] w-24 shrink-0 overflow-hidden rounded-lg border-2 transition-colors sm:w-28",
              active === i
                ? "border-[#f5f5f7]"
                : "border-transparent opacity-60 hover:opacity-100",
            )}
          >
            <Image
              src={image.src}
              alt=""
              fill
              sizes="112px"
              className="object-cover"
            />
          </button>
        ))}
      </div>
      <span className="sr-only">
        Screenshot {active + 1} of {images.length}: {current.alt} (image{" "}
        {TUI_SHOT_WIDTH}×{TUI_SHOT_HEIGHT})
      </span>
    </div>
  );
}
