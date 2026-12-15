import { cn } from "@/lib/utils";

/**
 * A page or section heading.
 *
 * `as="h1"` renders the document's single top-level heading (every page needs
 * exactly one); the default is a section `h2`. The styling is identical, so a
 * page's main heading can be an h1 without looking different.
 *
 * There is no kicker above the heading: the heading and its description carry
 * the section on their own, and an uppercase label would only repeat them.
 */
export function SectionHeading({
  title,
  description,
  align = "left",
  className,
  as = "h2",
}: {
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
      <Heading className="text-balance font-[family-name:var(--font-display)] text-3xl font-semibold tracking-[-0.02em] text-foreground sm:text-4xl">
        {title}
      </Heading>
      {description && (
        <p className="mt-4 text-base leading-7 text-muted">{description}</p>
      )}
    </div>
  );
}
