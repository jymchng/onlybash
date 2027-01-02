# `/add-dir` without a folder (card #538)

2 January 2027, on Linux, with the stand-in model: `SHOTS=FOLDER COLS=100 ../probe/tm.sh onlybash TMP walk.steps`. `onlybash-100` and `onlybash-60` are this change, `claude-code-100` and `claude-code-60` Claude Code 2.1.355 with the same questions. Before, there was one line: `Usage: /add-dir <path>` (`../01-add-dir-without-a-folder.txt`).

Same: the title and text, `../other-project` while nothing is typed, the folders that go on from what is typed, `Tab` takes the marked one, `Enter` adds what is typed and not the marked row, a wrong path stays in the form with the reason, `Esc` says that nothing was added.

Different:

- Claude Code then asks whether you trust the folder. OnlyBash adds it; commands in its skills wait for `onlybash trust`.
- OnlyBash lists the folders by name, and hidden ones once the dot is typed.
- For a file Claude Code proposes the folder that it is in.
