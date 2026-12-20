import type { Metadata } from "next";
import { SectionHeading } from "@/components/section-heading";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { CopyMarkdownButton } from "@/components/copy-markdown-button";
import { CONTACT_EMAIL, CONTACT_EMAIL_URL, LICENSE_NAME } from "@/lib/site";

export const metadata: Metadata = {
  alternates: { canonical: "/terms" },
  title: "Terms of Service — use, warranty and liability",
  description:
    "The terms governing use of OnlyBash and this website. Provided as-is, without warranty, with liability excluded to the maximum extent permitted by law.",
  openGraph: {
    url: "/terms",
    images: [{ url: "/og-image.png", width: 1200, height: 630, alt: "OnlyBash — an agent with a shell" }],
    title: "Terms of Service · OnlyBash",
    description:
      "Provided as-is, without warranty, with liability excluded to the maximum extent permitted by law.",
    type: "article",
  },
};

const updated = "11 December 2026";

export default function TermsPage() {
  return (
    <div className="px-4 pb-24 pt-14 sm:px-6 sm:pt-20">
      <div className="mx-auto max-w-3xl">
        <SectionHeading
            as="h1"
          title={
            <>
              Terms of <span className="text-headline-muted">Service</span>
            </>
          }
          description={`Last updated ${updated}. These terms govern your access to and use of the OnlyBash software, website and related services. By using them, you agree to these terms.`}
        />

        <div className="mt-4">
          <CopyMarkdownButton slug="terms" />
        </div>

        <LiquidGlassCard className="mt-6 p-6 sm:p-9" blur="lg">
          <div className="space-y-7 text-[15px] leading-7 text-muted">
            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                1. Acceptance of terms
              </h2>
              <p className="mt-2">
                By accessing this website, downloading, installing, running or
                otherwise using OnlyBash (the &ldquo;Software&rdquo;) or any related
                services (together, the &ldquo;Services&rdquo;), you agree to be bound
                by these Terms of Service (the &ldquo;Terms&rdquo;). If you do not
                agree, do not use the Services.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                2. &ldquo;As is&rdquo; and no warranty
              </h2>
              <p className="mt-2">
                The Services are provided <strong>&ldquo;AS IS&rdquo;</strong> and{" "}
                <strong>&ldquo;AS AVAILABLE&rdquo;</strong>, without warranty of any
                kind, express, implied or statutory, including without limitation any
                warranty of merchantability, fitness for a particular purpose,
                title, non-infringement, accuracy, or uninterrupted or error-free
                operation. No advice or information, whether oral or written,
                obtained from the maintainers or through the Services creates any
                warranty not expressly stated here.
              </p>
              <p className="mt-2">
                You are solely responsible for evaluating the Software&rsquo;s
                suitability, for testing it before use, and for any results obtained
                from it.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                3. Assumption of risk; autonomous agents
              </h2>
              <p className="mt-2">
                OnlyBash runs autonomous software agents that can execute shell
                commands, read and write files, use the network and incur costs with
                third-party model providers. You acknowledge that such systems may
                behave unexpectedly, produce incorrect output, or take actions with
                real-world consequences.
              </p>
              <p className="mt-2">
                You are solely responsible for: (a) configuring sandboxes, budgets,
                approvals and access controls; (b) the commands executed and actions
                taken by agents you run; (c) any charges incurred with model
                providers or other third parties; and (d) the security and
                integrity of your systems, data and credentials.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                4. Limitation of liability
              </h2>
              <p className="mt-2">
                To the maximum extent permitted by applicable law, the maintainers,
                contributors, authors and copyright holders of the Software
                (collectively, the &ldquo;Providers&rdquo;) shall not be liable for
                any direct, indirect, incidental, special, consequential, exemplary
                or punitive damages, or any loss of profits, revenue, data, goodwill,
                business opportunity, or other intangible losses, arising out of or
                relating to your use of, or inability to use, the Services, whether
                based on warranty, contract, tort (including negligence), strict
                liability or any other legal theory, and whether or not the Providers
                have been advised of the possibility of such damages.
              </p>
              <p className="mt-2">
                Without limiting the foregoing, the Providers are not responsible
                for any loss or damage arising from: (a) actions or omissions of
                autonomous agents; (b) third-party model providers, their outputs,
                availability, pricing or terms; (c) your failure to secure your
                environment; (d) data loss or corruption; or (e) any interruption of
                the Services.
              </p>
              <p className="mt-2">
                Where liability cannot be excluded, the Providers&rsquo; total
                aggregate liability shall not exceed the greater of (i) the amount
                you paid the Providers for the Services in the twelve months
                preceding the claim, or (ii) one hundred US dollars (USD $100), and
                the Software is distributed free of charge, so in most cases this
                amount is zero.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                5. Indemnification
              </h2>
              <p className="mt-2">
                You agree to indemnify, defend and hold harmless the Providers from
                and against any and all claims, liabilities, damages, losses, costs
                and expenses (including reasonable legal fees) arising out of or in
                any way connected with your use of the Services, your agents&rsquo;
                actions, your violation of these Terms, or your violation of any
                rights of another party.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                6. Third-party services
              </h2>
              <p className="mt-2">
                The Services integrate with third-party model providers and
                infrastructure. Your use of those services is governed by their own
                terms and privacy policies. The Providers do not control and are not
                responsible for third-party services, their content, availability,
                outputs or practices.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                7. License
              </h2>
              <p className="mt-2">
                The Software is open source and licensed under the {LICENSE_NAME}{" "}
                License. In the event of a conflict between these Terms and the{" "}
                {LICENSE_NAME} License regarding use of the Software itself, the{" "}
                {LICENSE_NAME} License governs.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                8. Changes to these terms
              </h2>
              <p className="mt-2">
                The Providers may revise these Terms at any time. Changes take
                effect when posted on this page. Your continued use of the Services
                after changes are posted constitutes acceptance of the revised
                Terms.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                9. No employment or agency
              </h2>
              <p className="mt-2">
                Nothing in these Terms creates any partnership, joint venture,
                agency, fiduciary or employment relationship between you and the
                Providers.
              </p>
            </section>

            <section>
              <h2 className="font-[family-name:var(--font-display)] text-xl font-semibold text-foreground">
                10. Contact
              </h2>
              <p className="mt-2">
                Questions about these Terms?{" "}
                <a
                  href="/contact"
                  className="underline decoration-foreground/30 underline-offset-2 hover:text-foreground"
                >
                  Contact us
                </a>{" "}
                or email{" "}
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
