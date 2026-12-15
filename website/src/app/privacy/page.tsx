import type { Metadata } from "next";
import { SectionHeading } from "@/components/section-heading";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { CopyMarkdownButton } from "@/components/copy-markdown-button";
import { CONTACT_EMAIL, CONTACT_EMAIL_URL } from "@/lib/site";

export const metadata: Metadata = {
  alternates: { canonical: "/privacy" },
  title: "Privacy Policy — what OnlyBash collects",
  description:
    "What OnlyBash collects, why, where it is stored, and the choices you have. No analytics, no advertising, no selling of data.",
  openGraph: {
    url: "/privacy",
    images: [{ url: "/og-image.png", width: 1200, height: 630, alt: "OnlyBash — an agent with a shell" }],
    title: "Privacy Policy · OnlyBash",
    description:
      "What OnlyBash collects, why, where it is stored, and the choices you have.",
    type: "article",
  },
};

const updated = "11 December 2026";

export default function PrivacyPage() {
  return (
    <div className="px-4 pb-24 pt-14 sm:px-6 sm:pt-20">
      <div className="mx-auto max-w-3xl">
        <SectionHeading
            as="h1"
          title={
            <>
              Privacy <span className="text-headline-muted">Policy</span>
            </>
          }
          description={`Last updated ${updated}. The short version: we collect only what you send us through the contact form, we do not run analytics or advertising, and we never sell your data.`}
        />

        <div className="mt-4">
          <CopyMarkdownButton slug="privacy" />
        </div>

        <LiquidGlassCard className="mt-6 p-6 sm:p-9" blur="lg">
          <div className="space-y-7 text-[15px] leading-7 text-muted">
            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                1. Who we are
              </h2>
              <p className="mt-2">
                OnlyBash is open-source software. This policy explains how this
                website handles personal data. The Software itself runs on your own
                machines and under your control — we do not operate it for you.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                2. What we collect
              </h2>
              <p className="mt-2">
                <strong>Contact form.</strong> Name, email address, subject and
                message. We use these solely to read and reply to your message.
              </p>
              <p className="mt-2">
                <strong>Server logs.</strong> Our hosting provider may record routine
                request metadata (IP address, user agent, timestamp) for security and
                reliability. These logs are retained briefly and are not used for
                profiling.
              </p>
              <p className="mt-2">
                <strong>No analytics, no cookies for tracking.</strong> We do not use
                third-party analytics, advertising pixels or cross-site trackers. The
                only local storage this site writes is your light or dark theme
                preference, which stays in your browser.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                3. How we use it
              </h2>
              <ul className="mt-2 space-y-1.5">
                <li>To respond to your message.</li>
                <li>To protect the site against abuse and spam.</li>
                <li>To meet legal obligations where required.</li>
              </ul>
              <p className="mt-2">
                We do not sell, rent or share your personal data for marketing.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                4. Where contact messages go
              </h2>
              <p className="mt-2">
                Contact form submissions are transmitted to us through the Telegram
                messaging platform&rsquo;s Bot API and stored in a private Telegram
                chat. Telegram&rsquo;s own privacy policy applies to that
                transmission. We do not retain a separate database of contact
                messages beyond our Telegram history.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                5. Third-party services
              </h2>
              <p className="mt-2">
                The site is hosted on a third-party platform; browsing it is subject
                to that host&rsquo;s processing of request metadata. The Software
                you run sends data to whichever model providers you configure — that
                is under your control and governed by their policies.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                6. Retention
              </h2>
              <p className="mt-2">
                Contact messages are kept for as long as needed to handle your
                enquiry and any follow-up, after which they may be deleted. You can
                ask us to delete them at any time.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                7. Your rights
              </h2>
              <p className="mt-2">
                Depending on where you live, you may have the right to access,
                correct, or delete the personal data we hold about you, to object to
                or restrict processing, and to withdraw consent. To exercise any of
                these,{" "}
                <a
                  href="/contact"
                  className="underline decoration-foreground/30 underline-offset-2 hover:text-foreground"
                >
                  contact us
                </a>
                . We aim to respond within a reasonable period.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                8. Security
              </h2>
              <p className="mt-2">
                We take reasonable measures to protect the data we hold, but no
                method of transmission or storage is completely secure. We cannot
                guarantee absolute security.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                9. Children
              </h2>
              <p className="mt-2">
                The Services are not directed to children under 13, and we do not
                knowingly collect personal data from them. If you believe a child has
                provided us data, contact us and we will delete it.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                10. Changes
              </h2>
              <p className="mt-2">
                We may update this policy from time to time. Material changes will be
                reflected by the &ldquo;last updated&rdquo; date above.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                11. Contact
              </h2>
              <p className="mt-2">
                Privacy questions or requests:{" "}
                <a
                  href="/contact"
                  className="underline decoration-foreground/30 underline-offset-2 hover:text-foreground"
                >
                  use the contact form
                </a>{" "}
                with &ldquo;privacy&rdquo; in the subject, or email{" "}
                <a
                  href={CONTACT_EMAIL_URL}
                  className="underline decoration-foreground/30 underline-offset-2 hover:text-foreground"
                >
                  {CONTACT_EMAIL}
                </a>
                .
              </p>
            </section>

            <p className="border-t border-[var(--glass-border-2)] pt-6 text-xs text-muted">
              This document is provided for informational purposes and is not legal
              advice. Consult a qualified attorney for advice about your particular
              situation.
            </p>
          </div>
        </LiquidGlassCard>
      </div>
    </div>
  );
}
