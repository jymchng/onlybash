"use client";

import Link from "next/link";
import { motion } from "framer-motion";
import { ArrowRight } from "lucide-react";
import { GithubIcon } from "@/components/github-icon";
import { LiquidGlassButton } from "@/components/ui/liquid-glass-button";
import { TerminalDemo } from "@/components/terminal-demo";
import { Typewriter } from "@/components/typewriter";
import { REPO_URL } from "@/lib/site";

/**
 * The landing hero. Copy is deliberately short: the details live on /docs,
 * /guides and /faq, and this page should read in one screen.
 *
 * The headline's second clause is the same ink one step lighter — no gradient,
 * no shine. The one authored motion is the tool name typing itself in.
 */
export function HeroSection() {
  return (
    <section className="relative px-4 pb-8 pt-12 sm:px-6 sm:pt-16" id="top">
      <div className="mx-auto grid min-w-0 max-w-6xl grid-cols-1 items-center gap-10 lg:grid-cols-[1.05fr_0.95fr] lg:gap-14">
        <div>
          <motion.h1
            initial={{ y: 14 }}
            animate={{ y: 0 }}
            transition={{ duration: 0.55 }}
            className="text-balance font-[family-name:var(--font-display)] text-[2.8rem] font-semibold leading-[1.04] tracking-[-0.035em] text-foreground sm:text-6xl"
          >
            An agent with
            <br />
            a shell.{" "}
            <span className="text-headline-muted">That&rsquo;s it.</span>
          </motion.h1>

          <motion.p
            initial={{ y: 8 }}
            animate={{ y: 0 }}
            transition={{ duration: 0.6, delay: 0.2 }}
            className="mt-6 font-mono text-sm text-muted"
          >
            tools:{" "}
            <Typewriter
              className="font-medium text-foreground"
              words={["bash", "task", "web_search", "web_fetch", "ask_user_question"]}
            />
          </motion.p>

          <motion.div
            initial={{ y: 12 }}
            animate={{ y: 0 }}
            transition={{ duration: 0.55, delay: 0.3 }}
            className="mt-8 flex flex-wrap items-center gap-3"
          >
            <Link href="/#install">
              <LiquidGlassButton size="lg" tone="accent">
                Install <ArrowRight aria-hidden className="size-4" />
              </LiquidGlassButton>
            </Link>
            <a href={REPO_URL} target="_blank" rel="noreferrer">
              <LiquidGlassButton
                size="lg"
                aria-label="GitHub repository"
                title="GitHub"
              >
                <GithubIcon className="size-4" />
              </LiquidGlassButton>
            </a>
          </motion.div>

          <p className="mt-8 text-sm text-muted">Keep it simple.</p>
        </div>

        <motion.div
          initial={{ y: 24 }}
          animate={{ y: 0 }}
          transition={{ duration: 0.7, delay: 0.15 }}
        >
          <TerminalDemo />
        </motion.div>
      </div>
    </section>
  );
}
