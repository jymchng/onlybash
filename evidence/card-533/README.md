# Browser UI, second day (card #533)

Pictures of the page tests at 390x844 and 1280x800, made with the stand-in server of `internal/webui` and
`ONLYBASH_TEST_SHOTS=DIR go test ./internal/webui`. All names in them are made up.

* `files/`: what `@` offers in a conversation, in a new one, and when it cannot be read (`TestFilesAfterAtOnThePage`).
  `TestFilesAfterAt` in `internal/web` asks the real daemon: ignored files, `Read` rules under `deny` and `ask`, paths out of
  the folder, and what of it reaches the model.
