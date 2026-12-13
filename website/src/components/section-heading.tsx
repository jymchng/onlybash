import { cn } from "@/lib/utils";

/**
 * A page or section heading.
 *
 * `as="h1"` renders the document's single top-level heading (every page needs
 * exactly one); the default is a section `h2`. The styling is identical, so a
 * page's main heading can be an h1 without looking different.
 */
export function SectionHeading({
  eyebrow,
  title,
  description,
  align = "left",
  className,
  as = "h2",
}: {
  eyebrow?: string;
  title: React.ReactNode;
  description?: React.ReactNode;
  align?: "left" | "center";
  className?: string;
  as?: "h1" | "h2";
}) {
  const Heading = as;

  return (
    <div
      className={cn(
        "max-w-2xl",
        align === "center" && "mx-auto text-center",
        className,
      )}
    >
      {eyebrow && (
        <p className="inline-flex items-center gap-2 text-[11px] font-semibold uppercase tracking-[0.18em] text-muted">
          <span className="size-1 rounded-full bg-foreground" />
          {eyebrow}
        </p>
      )}
      <Heading className="mt-3 font-[family-name:var(--font-display)] text-3xl font-semibold tracking-[-0.02em] text-foreground sm:text-4xl">
        {title}
      </Heading>
      {description && (
        <p className="mt-4 text-base leading-7 text-muted">{description}</p>
      )}
    </div>
  );
}
