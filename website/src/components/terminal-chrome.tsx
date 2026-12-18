import { cn } from "@/lib/utils";

/**
 * The window chrome drawn above a terminal capture: three muted dots and the
 * product name, so the landing gallery and the /docs#terminal replay read as
 * the same window.
 */
export function TerminalChrome({
  title = "onlybash",
  className,
}: {
  title?: string;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "relative flex h-11 items-center border-b border-white/[0.08] bg-[#1d1d1f] px-4",
        className,
      )}
    >
      <div className="flex items-center gap-1.5" aria-hidden>
        <span className="size-2.5 rounded-full bg-[#4e4e52]" />
        <span className="size-2.5 rounded-full bg-[#3e3e43]" />
        <span className="size-2.5 rounded-full bg-[#303035]" />
      </div>
      <span className="pointer-events-none absolute inset-x-14 truncate text-center font-mono text-[11px] tracking-[0.02em] text-[#8e8e93]">
        {title}
      </span>
    </div>
  );
}
