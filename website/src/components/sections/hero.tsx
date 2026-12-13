"use client";

import Link from "next/link";
import { motion } from "framer-motion";
import { ArrowRight, Check } from "lucide-react";
import { GithubIcon } from "@/components/github-icon";
import { LiquidGlassButton } from "@/components/ui/liquid-glass-button";
import { TerminalDemo } from "@/components/terminal-demo";
import { Typewriter } from "@/components/typewriter";
import { providers } from "@/lib/providers";

export function HeroSection() {
  return (
    <section className="relative px-4 pb-12 pt-16 sm:px-6 sm:pt-24" id="top">
      <div className="mx-auto grid min-w-0 max-w-6xl grid-cols-1 items-center gap-10 lg:grid-cols-[1.05fr_0.95fr] lg:gap-14">
        <div>
          <motion.p
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.5 }}
            className="font-mono text-xs uppercase tracking-[0.18em] text-muted"
          >
            Keep it simple
          </motion.p>

          <motion.p
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            transition={{ duration: 0.6, delay: 0.25 }}
            className="mt-3 font-mono text-sm text-muted"
          >
            tools:{" "}
            <Typewriter
              className="font-medium text-foreground"
              words={["bash", "read", "write", "edit", "task", "web_fetch", "ask_user_question"]}
            />
          </motion.p>

          <motion.h1
            initial={{ opacity: 0, y: 14 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.55, delay: 0.05 }}
            className="mt-4 font-[family-name:var(--font-display)] text-[2.6rem] font-semibold leading-[1.04] tracking-[-0.035em] text-foreground sm:text-6xl"
          >
            An agent with
            <br />
            a shell. <span className="text-gradient">That&rsquo;s it.</span>
          </motion.h1>

          <motion.p
            initial={{ opacity: 0, y: 14 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.55, delay: 0.12 }}
            className="mt-5 max-w-lg text-base leading-7 text-muted sm:text-lg"
          >
            OnlyBash gives a model a short tool set, a sandbox, a budget and a
            transcript. No workflows, no pipelines, no plugin zoo.
          </motion.p>

          <motion.div
            initial={{ opacity: 0, y: 14 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.55, delay: 0.18 }}
            className="mt-8 flex flex-wrap items-center gap-3"
          >
            <Link href="/#install">
              <LiquidGlassButton size="lg" tone="accent">
                Get started <ArrowRight className="size-4" />
              </LiquidGlassButton>
            </Link>
            <a
              href="https://github.com/jymchng/onlybash"
              target="_blank"
              rel="noreferrer"
            >
              <LiquidGlassButton size="lg">
                <GithubIcon className="size-4" /> GitHub
              </LiquidGlassButton>
            </a>
          </motion.div>

          {/* Facts a visitor can scan in one line. */}
          <motion.ul
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            transition={{ duration: 0.5, delay: 0.3 }}
            className="mt-6 flex flex-wrap items-center gap-x-4 gap-y-2 text-[12px] text-muted"
          >
            {[
              "Open source · Apache-2.0",
              "One Go binary",
              `${providers.length} providers`,
              "Local models, no key",
              "Linux · macOS · Windows",
            ].map((fact) => (
              <li key={fact} className="inline-flex items-center gap-1.5">
                <Check aria-hidden className="size-3.5 text-foreground/60" />
                {fact}
              </li>
            ))}
          </motion.ul>
        </div>

        <motion.div
          initial={{ opacity: 0, y: 24, scale: 0.98 }}
          animate={{ opacity: 1, y: 0, scale: 1 }}
          transition={{ duration: 0.7, delay: 0.15 }}
        >
          <TerminalDemo />
        </motion.div>
      </div>
    </section>
  );
}
