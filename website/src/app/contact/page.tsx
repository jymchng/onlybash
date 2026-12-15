import type { Metadata } from "next";
import { SectionHeading } from "@/components/section-heading";
import { ContactForm } from "@/components/contact-form";
import { CopyMarkdownButton } from "@/components/copy-markdown-button";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { Mail, MessagesSquare } from "lucide-react";
import { GithubIcon } from "@/components/github-icon";
import { CONTACT_EMAIL } from "@/lib/site";

export const metadata: Metadata = {
  alternates: { canonical: "/contact" },
  title: "Contact the OnlyBash maintainers and team",
  description: "Ask a question, report a bug or talk about deploying OnlyBash. Security disclosures are welcome and answered privately by the maintainers.",
  openGraph: {
    images: [{ url: "/og-image.png", width: 1200, height: 630, alt: "OnlyBash — an agent with a shell" }],
    title: "Contact · OnlyBash",
    description: "Ask a question, report a bug or talk about deploying OnlyBash. Security disclosures are welcome.",
    type: "website",
  },
};

export default function ContactPage() {
  return (
    <div className="px-4 pb-24 pt-14 sm:px-6 sm:pt-20">
      <div className="mx-auto max-w-4xl">
        <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <SectionHeading
            as="h1"
            eyebrow="Contact"
            title={
              <>
                Talk to the <span className="text-gradient">maintainers</span>
              </>
            }
            description="Bug reports, deployment questions, security disclosures or a hello — send a message and it lands straight in our inbox."
          />
          <CopyMarkdownButton slug="contact" className="shrink-0" />
        </div>

        <div className="mt-10 grid min-w-0 grid-cols-1 gap-4 lg:grid-cols-[1.3fr_0.7fr]">
          <ContactForm />

          <div className="min-w-0 space-y-3">
            <LiquidGlassCard className="p-5">
              <div className="flex items-center gap-2 text-sm font-medium">
                <Mail className="size-4" /> Before you write
              </div>
              <p className="mt-2 text-[13px] leading-6 text-muted">
                Prefer email? Write to{" "}
                <a
                  href={`mailto:${CONTACT_EMAIL}`}
                  className="text-foreground underline decoration-foreground/30 underline-offset-2"
                >
                  {CONTACT_EMAIL}
                </a>
                .
              </p>
              <p className="mt-2 text-[13px] leading-6 text-muted">
                For reproducible bugs, include your OS, the output of{" "}
                <code className="rounded bg-foreground/[0.06] px-1 py-0.5 font-mono text-[11px]">
                  onlybash version
                </code>{" "}
                and the provider you used.
              </p>
            </LiquidGlassCard>
            <LiquidGlassCard className="p-5" tint="rose">
              <div className="flex items-center gap-2 text-sm font-medium">
                <GithubIcon className="size-4" /> Issues and discussions
              </div>
              <p className="mt-2 text-[13px] leading-6 text-muted">
                Public bugs belong on GitHub.{" "}
                <a
                  href="https://github.com/jymchng/onlybash/issues"
                  target="_blank"
                  rel="noreferrer"
                  className="underline decoration-foreground/30 underline-offset-2 hover:text-foreground"
                >
                  Open an issue
                </a>
                .
              </p>
            </LiquidGlassCard>
            <LiquidGlassCard className="p-5">
              <div className="flex items-center gap-2 text-sm font-medium">
                <MessagesSquare className="size-4" /> Security
              </div>
              <p className="mt-2 text-[13px] leading-6 text-muted">
                Report vulnerabilities privately via the contact form with
                &ldquo;security&rdquo; in the subject. See{" "}
                <a
                  href="https://github.com/jymchng/onlybash/blob/main/SECURITY.md"
                  target="_blank"
                  rel="noreferrer"
                  className="underline decoration-foreground/30 underline-offset-2 hover:text-foreground"
                >
                  SECURITY.md
                </a>
                .
              </p>
            </LiquidGlassCard>
          </div>
        </div>
      </div>
    </div>
  );
}
