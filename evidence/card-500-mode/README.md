# A stricter permission mode while the store does not take it (card #500)

The program of this branch, a stand-in model, a throwaway PostgreSQL 16. The
daemon used it as its store (`ONLYBASH_DB_URL`).

1. `01`: a conversation in auto mode.
2. PostgreSQL is made read-only (`default_transaction_read_only`), then
   shift+tab. `02` at 100 columns, `03` at 60: manual applies, and the line says
   that it is not stored.
3. `kill -9` of the daemon, PostgreSQL takes writes again, `onlybash -c`. `04`:
   manual mode. The database had `auto` until then; a moment later it has
   `manual`, and the note is gone.

`05` is the same with the state file on a disk that is full.

Before this change (v0.8.204) the server answered step 2 with an error, the
terminal took that for "still auto" and sent auto with the next prompt, and a
restart came back in the looser mode: `TestStricterModeOutlivesATroubledStore`
and `TestStricterModeIsSentAgain` fail there.
