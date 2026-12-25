# Status line

The built program in tmux at 100 and 60 columns, with a stand-in model. The
status line is a shell script with two lines of output, `padding` 1 and
`refreshInterval` 5. `.ansi` files have the colours (`cat` them).

- 01: it runs at the start, before the first prompt.
- 02: after an answer the counts are new.
- 03: `session_name` after `/rename`.
- 04: parts of the JSON that the command gets, cut at the window's edge.

# Themes and screen settings

The files with `screen-` in their names: the built program with a theme of its
own in `~/.claude/themes/dracula.json` and the settings `spinnerVerbs`
(replace, "Kneading"), `spinnerTipsEnabled` and `showTurnDuration` false,
`timeFormat` `%Y-%m-%d %I:%M %p`, `timeZone` UTC.

- 01: `/theme custom:dracula`, and `/theme` with the file in its list.
- 02: `:tada:` became the emoji, `:hea` has the menu open.
- 03: a turn with the word from the settings and no tip.
- 04: the times in the transcript view.
- 05, 06: `/theme auto` in a dark window and in a light one.
