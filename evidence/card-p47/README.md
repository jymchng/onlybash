# Card P47: worktrees that link folders or hold only some

The built program in tmux at 100 and 60 columns, with a throwaway home, a stand-in model and a trusted
repository whose settings have `"symlinkDirectories": ["node_modules", "packages"]` and `"sparsePaths": ["packages/api"]`.

| File | Shows |
| --- | --- |
| `01` | `onlybash -w one` |
| `02` | in the worktree: `node_modules` is a link, `packages` has only `api`, `git status` is clean |
| `03` | auto mode blocks a command that writes into the linked folder |
| `04` | after `/exit`: `packages` was not linked because git tracks it; the worktree is removed, and `node_modules/lib/x.js` of the checkout was still there |

With `"sandbox": {"mode": "workspace-write"}` and that command allowed, the kernel refused it: "Read-only file system".
