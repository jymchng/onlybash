# Claude Code: updating, and going back (card 209)

Read on 2026-12-23 in Claude Code's documentation and changelog; not tried in the program.

- setup.md, "Auto-updates": updates "download and install in the background, then take effect the next time
  you start Claude Code". Nothing that runs is stopped.
- agent-view.md, "The supervisor process": a session that is working "keeps running"; "**After an
  auto-update**: the supervisor restarts itself onto the new version and moves idle sessions over in the
  background". "Session state persists on disk through auto-updates and supervisor restarts."
- agent-view.md, `claude daemon status`: warns when the supervisor runs another version than the `claude` you
  invoked, shows both, and names the command that switches.
- setup.md, "Install a specific version": the installer takes a version number (`bash -s 2.1.89`), which is
  also how to go back. The stable channel can move an installation down to an older version.
- Changelog, on failed updates: "Fixed Windows auto-update failures that could leave `claude.exe` missing;
  failed updates now restore the preserved executable automatically"; "Fixed failed auto-updates leaving
  large staged downloads behind".
- Changelog, on mixed versions: "Background sessions: an older daemon no longer silently restarts workers
  spawned by a newer version onto the older binary"; "Fixed background-agent roster issues: […] older
  binaries not preserving fields written by newer versions".

OnlyBash does the same: `onlybash update` stops no running turn or background shell; the daemon switches when
it is idle.
