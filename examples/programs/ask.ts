// Hold a conversation with OnlyBash and answer its permission questions.
//
//   node ask.ts "Say which files are here." "Make a file notes.txt."
//
// Every argument is a message of one conversation. Only Node.js itself is
// needed: 22.18 and later run TypeScript as it is.
import { spawn } from "node:child_process";
import { createInterface } from "node:readline";

if (process.argv.includes("--help") || process.argv.includes("-h")) { // no message: nothing is started
  console.log('node ask.ts "MESSAGE" ...');
  process.exit(0);
}

type Ask = { subtype: "can_use_tool"; tool_name: string; tool_use_id: string; input: Record<string, unknown>; description: string };
type Line =
  | { type: "control_request"; request_id: string; request: Ask }
  | { type: "result"; subtype: string; is_error: boolean; result: string; session_id: string }
  | { type: "system" | "assistant" | "user" };

// What this program permits: commands that make a file, nothing else.
const allowed = (ask: Ask): boolean => ask.tool_name === "bash" && String(ask.input.command).startsWith("touch ");

const run = spawn(
  process.env.ONLYBASH ?? "onlybash",
  ["-p", "--verbose", "--input-format", "stream-json", "--output-format", "stream-json", "--permission-mode", "manual", "--permission-prompts", "host"],
  { stdio: ["pipe", "pipe", "inherit"] },
);
const ended = new Promise<number>((done) => run.on("close", (code) => done(code ?? 1)));
const send = (line: object): void => void run.stdin.write(JSON.stringify(line) + "\n");

const messages = process.argv.length > 2 ? process.argv.slice(2) : ["Say hello."];
for (const text of messages) send({ type: "user", message: { role: "user", content: text } });

let results = 0;
for await (const raw of createInterface({ input: run.stdout })) {
  const line = JSON.parse(raw) as Line;
  if (line.type === "control_request") {
    const yes = allowed(line.request);
    console.log((yes ? "allowed: " : "refused: ") + line.request.description);
    const answer = yes ? { behavior: "allow" } : { behavior: "deny", message: "This program only lets you make files." };
    send({ type: "control_response", response: { subtype: "success", request_id: line.request_id, response: answer } });
  } else if (line.type === "result") {
    console.log((line.is_error ? "failed: " : "answer: ") + line.result);
    if (++results === messages.length) run.stdin.end(); // not before: who has closed it can answer nothing
  }
  // Other lines, and lines of types that do not exist yet, are left out.
}
process.exitCode = await ended;
