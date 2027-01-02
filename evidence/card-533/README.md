# Browser UI, second day (card #533)

Pictures of the page tests at 390x844 and 1280x800, made with the stand-in server of `internal/webui` and
`ONLYBASH_TEST_SHOTS=DIR go test ./internal/webui`. All names in them are made up.

* `files/`: what `@` offers in a conversation, in a new one, and when it cannot be read (`TestFilesAfterAtOnThePage`).
  `TestFilesAfterAt` in `internal/web` asks the real daemon: ignored files, `Read` rules under `deny` and `ask`, paths out of
  the folder, and what of it reaches the model.
* `commands/`: what `/` offers, a side question and a recap beside the conversation, a command that is for the terminal, and
  what fills the context (`TestCommandsOnThePage`; `TestCommands` and `TestAsideAndCompact` in `internal/web` ask the real daemon).
* `list/`: pinning and archiving behind ⋯, the list after it, and the model and effort before the first message
  (`TestArrangeAndBeginOnThePage`; `TestArrange` and `TestBeginWithModelAndEffort` in `internal/web`).
* `firefox/`: the way through the page in Firefox 162 (`TestPageInFirefox`): the list, a conversation, files after `@`, a long
  question and its choices after news came, the changes, and questions with choices.
