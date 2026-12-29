#!/usr/bin/env python3
"""Hold a conversation with OnlyBash and answer its permission questions.

    python3 ask.py "Say which files are here." "Make a file notes.txt."

Every argument is a message of one conversation. Only Python itself is needed.
"""
import json
import os
import subprocess
import sys

COMMAND = [os.environ.get("ONLYBASH", "onlybash"), "-p", "--verbose",
           "--input-format", "stream-json", "--output-format", "stream-json",
           "--permission-mode", "manual", "--permission-prompts", "host"]


def allowed(tool, value):
    """What this program permits: commands that make a file, nothing else."""
    return tool == "bash" and value.get("command", "").startswith("touch ")


def main():
    if "--help" in sys.argv or "-h" in sys.argv:  # no message: nothing is started
        print(__doc__)
        return 0
    run = subprocess.Popen(COMMAND, stdin=subprocess.PIPE, stdout=subprocess.PIPE, encoding="utf-8")

    def send(line):
        run.stdin.write(json.dumps(line) + "\n")
        run.stdin.flush()

    messages = sys.argv[1:] or ["Say hello."]
    for text in messages:
        send({"type": "user", "message": {"role": "user", "content": text}})

    results = 0
    for raw in run.stdout:
        line = json.loads(raw)
        if line["type"] == "control_request":
            ask = line["request"]
            yes = allowed(ask["tool_name"], ask["input"])
            print(("allowed: " if yes else "refused: ") + ask["description"])
            answer = {"behavior": "allow"} if yes else {"behavior": "deny", "message": "This program only lets you make files."}
            send({"type": "control_response",
                  "response": {"subtype": "success", "request_id": line["request_id"], "response": answer}})
        elif line["type"] == "result":
            print(("failed: " if line["is_error"] else "answer: ") + line["result"])
            results += 1
            if results == len(messages):
                run.stdin.close()  # not before: who has closed it can answer nothing
        # Other lines, and lines of types that do not exist yet, are left out.
    return run.wait()


if __name__ == "__main__":
    sys.exit(main())
