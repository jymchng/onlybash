"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { CheckCircle2, AlertCircle, Send } from "lucide-react";
import { LiquidGlassCard } from "@/components/ui/liquid-glass-card";
import { LiquidGlassButton } from "@/components/ui/liquid-glass-button";
import { cn } from "@/lib/utils";

interface ContactFormValues {
  name: string;
  email: string;
  subject: string;
  message: string;
  website: string;
}

type FieldErrors = Partial<Record<keyof ContactFormValues, string>>;

const empty: ContactFormValues = {
  name: "",
  email: "",
  subject: "",
  message: "",
  website: "",
};

const fieldClass =
  "w-full rounded-xl border border-[var(--glass-border-3)] bg-[var(--glass-bg)] px-3.5 py-2.5 text-sm text-foreground outline-none transition-colors placeholder:text-muted focus:border-foreground/40 focus:ring-2 focus:ring-foreground/10";

async function submitContact(values: ContactFormValues): Promise<{ ok: boolean }> {
  const res = await fetch("/api/contact", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(values),
  });

  if (res.status === 422) {
    const payload = (await res.json()) as { fields?: FieldErrors };
    throw Object.assign(new Error("validation_failed"), {
      fields: payload.fields ?? {},
    });
  }

  if (!res.ok) throw new Error("delivery_failed");
  return res.json();
}

export function ContactForm() {
  const [values, setValues] = useState<ContactFormValues>(empty);
  const [errors, setErrors] = useState<FieldErrors>({});
  const [sent, setSent] = useState(false);

  const mutation = useMutation({
    mutationFn: submitContact,
    onSuccess: () => {
      setSent(true);
      setValues(empty);
      setErrors({});
    },
    onError: (err: Error & { fields?: FieldErrors }) => {
      setErrors(err.fields ?? {});
    },
  });

  function update(field: keyof ContactFormValues) {
    return (event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
      setValues((v) => ({ ...v, [field]: event.target.value }));
      setSent(false);
    };
  }

  function onSubmit(event: React.FormEvent) {
    event.preventDefault();
    mutation.mutate(values);
  }

  const remaining = 4000 - values.message.length;

  return (
    <LiquidGlassCard className="p-6 sm:p-8" blur="lg">
      {sent ? (
        <div className="flex flex-col items-center gap-3 py-10 text-center">
          <CheckCircle2 className="size-10 text-foreground" />
          <h3 className="font-[family-name:var(--font-display)] text-xl font-semibold">
            Message sent
          </h3>
          <p className="max-w-sm text-sm leading-6 text-muted">
            Thanks — your message is on its way. If you left an email address,
            expect a reply there.
          </p>
          <LiquidGlassButton
            size="sm"
            className="mt-2"
            onClick={() => setSent(false)}
          >
            Send another
          </LiquidGlassButton>
        </div>
      ) : (
        <form onSubmit={onSubmit} noValidate className="space-y-4">
          <p className="text-xs text-muted">All fields are required.</p>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Name" error={errors.name} htmlFor="contact-name">
              <input
                id="contact-name"
                name="name"
                autoComplete="name"
                value={values.name}
                onChange={update("name")}
                maxLength={200}
                required
                className={cn(fieldClass, errors.name && "border-red-500/60")}
                placeholder="Ada Lovelace"
                aria-describedby={errors.name ? "contact-name-error" : undefined}
                aria-invalid={Boolean(errors.name)}
              />
            </Field>
            <Field label="Email" error={errors.email} htmlFor="contact-email">
              <input
                id="contact-email"
                name="email"
                type="email"
                autoComplete="email"
                value={values.email}
                onChange={update("email")}
                maxLength={320}
                required
                className={cn(fieldClass, errors.email && "border-red-500/60")}
                placeholder="you@example.com"
                aria-describedby={errors.email ? "contact-email-error" : undefined}
                aria-invalid={Boolean(errors.email)}
              />
            </Field>
          </div>

          <Field label="Subject" error={errors.subject} htmlFor="contact-subject">
            <input
              id="contact-subject"
              name="subject"
              value={values.subject}
              onChange={update("subject")}
              maxLength={200}
              required
              className={cn(fieldClass, errors.subject && "border-red-500/60")}
              placeholder="Deployment question"
              aria-describedby={errors.subject ? "contact-subject-error" : undefined}
              aria-invalid={Boolean(errors.subject)}
            />
          </Field>

          <Field label="Message" error={errors.message} htmlFor="contact-message">
            <textarea
              id="contact-message"
              name="message"
              value={values.message}
              onChange={update("message")}
              rows={6}
              maxLength={4000}
              required
              className={cn(
                fieldClass,
                "resize-y min-h-32",
                errors.message && "border-red-500/60",
              )}
              placeholder="How can we help?"
              aria-describedby={errors.message ? "contact-message-error" : undefined}
              aria-invalid={Boolean(errors.message)}
            />
            <span className="mt-1 block text-right font-mono text-[11px] text-muted">
              {remaining} left
            </span>
          </Field>

          {/* Honeypot. Moved off-screen rather than display:none, which some
              bots skip, and kept out of the tab order and the a11y tree. */}
          <div aria-hidden className="absolute -left-[9999px] top-auto h-px w-px overflow-hidden">
            <label htmlFor="contact-website">Website</label>
            <input
              id="contact-website"
              name="website"
              tabIndex={-1}
              autoComplete="off"
              value={values.website}
              onChange={update("website")}
            />
          </div>

          {mutation.isError && !Object.keys(errors).length && (
            <p role="alert" className="flex items-center gap-2 rounded-xl border border-red-500/30 bg-red-500/5 px-3 py-2 text-xs text-red-600 dark:text-red-400">
              <AlertCircle className="size-3.5 shrink-0" />
              Something went wrong sending the message. Please try again.
            </p>
          )}

          <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
            <p className="max-w-xs text-xs leading-5 text-muted">
              By sending you agree to our{" "}
              <a href="/terms" className="underline decoration-foreground/30 underline-offset-2 hover:text-foreground">
                Terms
              </a>{" "}
              and{" "}
              <a href="/privacy" className="underline decoration-foreground/30 underline-offset-2 hover:text-foreground">
                Privacy Policy
              </a>
              .
            </p>
            <LiquidGlassButton
              type="submit"
              tone="accent"
              loading={mutation.isPending}
              disabled={mutation.isPending}
            >
              <Send className="size-4" /> Send message
            </LiquidGlassButton>
          </div>
        </form>
      )}
    </LiquidGlassCard>
  );
}

function Field({
  label,
  htmlFor,
  error,
  children,
}: {
  label: string;
  htmlFor: string;
  error?: string;
  children: React.ReactNode;
}) {
  return (
    <div>
      <label
        htmlFor={htmlFor}
        className="mb-1.5 block text-xs font-medium text-foreground"
      >
        {label}
      </label>
      {children}
      {error && (
        <span
          id={`${htmlFor}-error`}
          role="alert"
          className="mt-1 flex items-center gap-1 text-xs text-red-600 dark:text-red-400"
        >
          <AlertCircle aria-hidden className="size-3" /> {error}
        </span>
      )}
    </div>
  );
}
