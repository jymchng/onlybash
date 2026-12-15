import { CONTACT_EMAIL, REPO_ISSUES_URL, REPO_SECURITY_URL, REPO_URL, SITE_URL, LICENSE_NAME } from "./site";

export const CONTACT_MARKDOWN = `# Contact OnlyBash

Bug reports, deployment questions, security disclosures or a hello — send a
message and it lands straight in our inbox.

## Get in touch

The contact form asks for your **name**, **email**, **subject** and
**message**, and sends it to the maintainers. Submissions are delivered to a
private inbox; see the [Privacy Policy](/privacy) for how they are handled.

Form: ${SITE_URL}/contact, or email ${CONTACT_EMAIL}

## Before you write

For reproducible bugs, include your OS, the output of \`onlybash version\` and
the provider you used.

## Issues and discussions

Public bugs belong on GitHub: ${REPO_ISSUES_URL}

## Security

Report vulnerabilities privately via the contact form with "security" in the
subject. See SECURITY.md:
${REPO_SECURITY_URL}

---

${LICENSE_NAME} licensed · ${REPO_URL}
`;

export const TERMS_MARKDOWN = `# Terms of Service

Last updated 11 December 2026

These terms govern your access to and use of the OnlyBash software, website and
related services. By using them, you agree to these terms.

## 1. Acceptance of terms

By accessing this website, downloading, installing, running or otherwise using
OnlyBash (the "Software") or any related services (together, the "Services"),
you agree to be bound by these Terms of Service (the "Terms"). If you do not
agree, do not use the Services.

## 2. "As is" and no warranty

The Services are provided **"AS IS"** and **"AS AVAILABLE"**, without warranty of
any kind, express, implied or statutory, including without limitation any
warranty of merchantability, fitness for a particular purpose, title,
non-infringement, accuracy, or uninterrupted or error-free operation. No advice
or information, whether oral or written, obtained from the maintainers or
through the Services creates any warranty not expressly stated here.

You are solely responsible for evaluating the Software's suitability, for
testing it before use, and for any results obtained from it.

## 3. Assumption of risk; autonomous agents

OnlyBash runs autonomous software agents that can execute shell commands, read
and write files, use the network and incur costs with third-party model
providers. You acknowledge that such systems may behave unexpectedly, produce
incorrect output, or take actions with real-world consequences.

You are solely responsible for: (a) configuring sandboxes, budgets, approvals
and access controls; (b) the commands executed and actions taken by agents you
run; (c) any charges incurred with model providers or other third parties; and
(d) the security and integrity of your systems, data and credentials.

## 4. Limitation of liability

To the maximum extent permitted by applicable law, the maintainers,
contributors, authors and copyright holders of the Software (collectively, the
"Providers") shall not be liable for any direct, indirect, incidental, special,
consequential, exemplary or punitive damages, or any loss of profits, revenue,
data, goodwill, business opportunity, or other intangible losses, arising out
of or relating to your use of, or inability to use, the Services, whether based
on warranty, contract, tort (including negligence), strict liability or any
other legal theory, and whether or not the Providers have been advised of the
possibility of such damages.

Without limiting the foregoing, the Providers are not responsible for any loss
or damage arising from: (a) actions or omissions of autonomous agents; (b)
third-party model providers, their outputs, availability, pricing or terms; (c)
your failure to secure your environment; (d) data loss or corruption; or (e)
any interruption of the Services.

Where liability cannot be excluded, the Providers' total aggregate liability
shall not exceed the greater of (i) the amount you paid the Providers for the
Services in the twelve months preceding the claim, or (ii) one hundred US
dollars (USD $100), and the Software is distributed free of charge, so in most
cases this amount is zero.

## 5. Indemnification

You agree to indemnify, defend and hold harmless the Providers from and against
any and all claims, liabilities, damages, losses, costs and expenses (including
reasonable legal fees) arising out of or in any way connected with your use of
the Services, your agents' actions, your violation of these Terms, or your
violation of any rights of another party.

## 6. Third-party services

The Services integrate with third-party model providers and infrastructure.
Your use of those services is governed by their own terms and privacy policies.
The Providers do not control and are not responsible for third-party services,
their content, availability, outputs or practices.

## 7. License

The Software is open source and licensed under the ${LICENSE_NAME} License. In the event of
a conflict between these Terms and the ${LICENSE_NAME} License regarding use of the
Software itself, the ${LICENSE_NAME} License governs.

## 8. Changes to these terms

The Providers may revise these Terms at any time. Changes take effect when
posted on this page. Your continued use of the Services after changes are
posted constitutes acceptance of the revised Terms.

## 9. No employment or agency

Nothing in these Terms creates any partnership, joint venture, agency,
fiduciary or employment relationship between you and the Providers.

## 10. Contact

Questions about these Terms? Use the contact form at
${SITE_URL}/contact or email ${CONTACT_EMAIL}.

---

This document is provided for informational purposes and is not legal advice.
Consult a qualified attorney for advice about your particular situation.
`;

export const PRIVACY_MARKDOWN = `# Privacy Policy

Last updated 11 December 2026

The short version: we collect only what you send us through the contact form,
we do not run analytics or advertising, and we never sell your data.

## 1. Who we are

OnlyBash is open-source software. This policy explains how this website handles
personal data. The Software itself runs on your own machines and under your
control — we do not operate it for you.

## 2. What we collect

**Contact form.** Name, email address, subject and message. We use these solely
to read and reply to your message.

**Server logs.** Our hosting provider may record routine request metadata (IP
address, user agent, timestamp) for security and reliability. These logs are
retained briefly and are not used for profiling.

**No analytics, no cookies for tracking.** We do not use third-party analytics,
advertising pixels or cross-site trackers. The only local storage this site
writes is your light or dark theme preference, which stays in your browser.

## 3. How we use it

- To respond to your message.
- To protect the site against abuse and spam.
- To meet legal obligations where required.

We do not sell, rent or share your personal data for marketing.

## 4. Where contact messages go

Contact form submissions are transmitted to us through the Telegram messaging
platform's Bot API and stored in a private Telegram chat. Telegram's own
privacy policy applies to that transmission. We do not retain a separate
database of contact messages beyond our Telegram history.

## 5. Third-party services

The site is hosted on a third-party platform; browsing it is subject to that
host's processing of request metadata. The Software you run sends data to
whichever model providers you configure — that is under your control and
governed by their policies.

## 6. Retention

Contact messages are kept for as long as needed to handle your enquiry and any
follow-up, after which they may be deleted. You can ask us to delete them at
any time.

## 7. Your rights

Depending on where you live, you may have the right to access, correct, or
delete the personal data we hold about you, to object to or restrict
processing, and to withdraw consent. To exercise any of these, use the contact
form: ${SITE_URL}/contact. We aim to respond within a reasonable
period.

## 8. Security

We take reasonable measures to protect the data we hold, but no method of
transmission or storage is completely secure. We cannot guarantee absolute
security.

## 9. Children

The Services are not directed to children under 13, and we do not knowingly
collect personal data from them. If you believe a child has provided us data,
contact us and we will delete it.

## 10. Changes

We may update this policy from time to time. Material changes will be reflected
by the "last updated" date above.

## 11. Contact

Privacy questions or requests: use the contact form with "privacy" in the
subject at ${SITE_URL}/contact, or email ${CONTACT_EMAIL}.

---

This document is provided for informational purposes and is not legal advice.
Consult a qualified attorney for advice about your particular situation.
`;
