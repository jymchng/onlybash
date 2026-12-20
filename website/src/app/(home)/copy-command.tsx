"use client";

import { useState } from "react";

/**
 * An icon-only button that puts a command on the clipboard. The owner asked
 * for no visible "Copy" wording on any copy button: the icon changes to a
 * tick once it worked, and the accessible name says what it does.
 */
export function CopyCommand({ text, label }: { text: string; label: string }) {
  const [done, setDone] = useState(false);
  return (
    <button
      type="button"
      className="ob-copy"
      aria-label={label}
      data-done={done || undefined}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text);
          setDone(true);
          setTimeout(() => setDone(false), 1600);
        } catch {
          setDone(false);
        }
      }}
    >
      <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">
        {done ? (
          <path d="m3.5 8.4 2.8 2.8 6.2-6.4" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
        ) : (
          <g fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round">
            <rect x="5.5" y="5.5" width="8" height="8" rx="1.5" />
            <path d="M10.5 3.5V3a.5.5 0 0 0-.5-.5H3a.5.5 0 0 0-.5.5v7a.5.5 0 0 0 .5.5h.5" />
          </g>
        )}
      </svg>
      <span className="ob-copy__status" role="status">
        {done ? "Command on the clipboard" : ""}
      </span>
    </button>
  );
}
