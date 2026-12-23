# PRD-079: Vim keys in the prompt

Status: implemented · Wave: owner request · Depends on: — · Enables: —

Research: Claude Code [Vim editor mode](https://code.claude.com/docs/en/interactive-mode#vim-editor-mode),
[keybindings](https://code.claude.com/docs/en/keybindings#vim-mode-interaction),
[`editorMode`](https://code.claude.com/docs/en/settings-reference#editormode) and its changelog, read on
2026-12-23.

## Problem

Claude Code has a vim mode for its prompt. OnlyBash accepts `editorMode` and does nothing with it.

## What Claude Code does

| Subject | Its words |
| --- | --- |
| Switch | "Enable vim-style editing via `/config` → Editor mode"; `editorMode`, "Default: `normal`"; `/vim` was "Removed in v2.1.92" |
| Footer | "the built-in `-- INSERT --` text below the prompt", off with `statusLine.hideVimModeIndicator`; scripts get `vim.mode`: `NORMAL`, `INSERT`, `VISUAL` or `VISUAL LINE` |
| Esc | "switches INSERT to NORMAL mode; it doesn't trigger `chat:cancel`"; "press Esc again to interrupt" |
| Enter | "still submits your prompt in INSERT mode, unlike standard Vim" |
| History | "if the cursor is at the beginning or end of input and can't move further, `j`/`k` and `↑`/`↓` navigate command history instead"; `/` is "same as `Ctrl+R`"; `?` "shows the help menu" |
| Remaps | "Vim keys aren't remappable through the keybindings file"; `vimInsertModeRemaps` maps two keys to `<Esc>` "within one second", from user and managed settings only |
| Pasted text | a delete that "reaches inside a `[Pasted text #N]` placeholder … removes the placeholder whole"; `p` puts it back |
| Questions | "When you press Escape in the `Other` row, the row switches to NORMAL mode or drops a half-typed vim command. Press Escape again in NORMAL mode to cancel" |
| Missing | "Block-wise visual mode with `Ctrl+V` is not supported" |

The keys are its tables: modes `i I a A o O v V`; motions `h j k l Space w e b 0 $ ^ gg G f F t T ; , %`; edits
`x r D C s S Y p P >> << J u .` and `d c y` with motions, doubled, or with the text objects `iw aw iW aW i" a" i' a' i(
a( i[ a[ i{ a{`; in VISUAL `d x y c s p P r ~ u U > < J o` and text objects. Its changelog adds `W`, `~` and counts.

## Design

- `internal/tui/vim.go` is the editor: a list of cells and a cursor. A cell is a character as a person sees it, a
  line break, or a whole placeholder, so nothing can be cut apart. It does not know the TUI.
- `internal/tui/vim_prompt.go` gives it the prompt before a NORMAL key and takes it back after. In INSERT mode keys
  go the way they always went; only esc (and a remap) is taken.
- Off, `model.vim` is nil and every hook is skipped.
- A key that `keybindings.json` gives an action never reaches vim: one bound to `interrupt` interrupts at once.

Where Claude Code's documentation is silent, Vim decides (`dw` at a line's end, `cw` on a blank, a count larger than
the lines left). Ours alone: `B`, `E` and the closing brackets as text objects (`ci)`), which go with documented
ones; the mode stays as it was after a prompt is sent; `>>` is two spaces.

## Not done

- `gj` and `gk`, which only the changelog mentions, and redo, which Claude Code does not document.
- `Ctrl+[` in terminals that encode modified keys: OnlyBash does not use the kitty protocol, and where it is not
  forced on, `Ctrl+[` is Esc.

## Tests

| What | Test |
| --- | --- |
| every command, with counts, several lines, wide characters and placeholders | `TestVimCommands`, `TestVimRandomKeys` |
| prompt, menus, history, search, editor, pastes, bursts, keybindings | `internal/tui/vim_prompt_test.go` |
| off: 1,000 keys do what the code before this PRD did with them | `TestKeysWithEditorModeNormal` |
| a key costs the same after 200 and after 4,000 entries | `TestLongConversationWorkDoesNotGrow` |
| settings | `TestEditorMode` |
