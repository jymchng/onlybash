# Tests that failed by chance, 20 to 31 December 2026 (card #535)

From the logs of the 2,816 runs of GitHub Actions between 20 December, 05:07, and 29 December, 15:20 (UTC): 955 jobs failed, and 92 of
those passed when they ran again on the same commit. The runs after that until 31 December, 06:30, had two more such jobs,
`TestOddTerminals` and `TestModelListsAskedOnce`. "Failed jobs, all commits" also counts the failures that nobody ran again and those that a change had
caused itself.

In this table are 47 tests and pages of the documentation with 97 such failures; a job can have two. 18 of them (43 failures) showed
a fault of the program, 28 (50) one of the test. One (4) is not looked at here. None was the machine's alone: where it was slow, the
test had taken a time for an order or for an amount of work.

| Test | Passed again on the same commit | Failed jobs, all commits | System | Days in December | Fault of | Reason | Mended by |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `TestDeclinedStartsNoShip` | 6 | 10 | Linux, Windows | 29 | program | between the end of a turn and what it wakes up nothing was pending for a moment, so the session looked finished | 6b0dc5c32 |
| `TestAboutOnThePage` | 6 | 8 | Linux | 29 | program | the page in the browser lost a message sent before the conversation was read | #1013 |
| `docs/control-socket.md` | 5 | 5 | Linux (e2e) | 29 | program | a message was refused: "the session has just begun another turn" | acac3ebe7 |
| `TestCrashIsRecordedAndTheNextDaemonStarts` | 4 | 5 | Linux, Windows | 24 to 26 | program | Windows: a file could not be replaced while somebody read it; Linux: the note about the crash was read half written | 960f3bae9, #1008 |
| `TestBackgroundShells` | 3 | 8 | Windows | 24 | program | commands that ended together were told of in any order | 4075100a2 |
| `TestConfinedWhileFilesAreReplaced` | 3 | 6 | Linux | 29 | program | a command did not start when a file was replaced at that moment | 54ecdf948 |
| `TestReleasedHandsOver` | 2 | 12 | Windows | 29 | program | Windows: a file "used by another process" while the old program hands over | #1008 |
| `TestWebDevices` | 2 | 4 | Windows | 29 | program | Windows: the list of devices "used by another process" | eb800ce9a, #1008 |
| `TestWaitEventsOfAnotherServerPostgres` | 2 | 2 | Linux | 29 | program | a look at the database that was cut off counted as done | a3c3d5c5d |
| `TestFinishedSubagentAnswersAgain` | 2 | 2 | Windows | 29 | program | a message that came during an answer replaced the answer | e7d376040; the test: #1005 |
| `TestOddTerminals` | 1 | 5 | Linux (e2e) | 29 | program | after a change of the size tmux kept rows joined | #1012 |
| `TestWebSocketServer` | 1 | 7 | Windows | 25 | program | the last answer before the connection ended was lost | b70390312 |
| `TestTerminalScreenReader` | 1 | 2 | Linux (e2e) | 29 | program | an Enter typed at the first line only began a new line | #1023 |
| `TestSummaryOfAPart` | 1 | 2 | Windows | 29 | program | two summaries at the same reading of the clock | eb800ce9a |
| `TestDriverPeriodicTakeover` | 1 | 1 | Linux | 28 | program | data race when a workflow is taken over | 13c36653b |
| `TestEndedStaysEnded` | 1 | 1 | Linux | 28 | program | a process that has ended looked alive again while its parent took note of it | 4278f34b7 |
| `TestEveryCommandStarts` | 1 | 1 | Linux (e2e) | 29 | program | a message was refused: "the session has just begun another turn" | acac3ebe7 |
| `TestLoginNotice` | 1 | 3 | Windows | 25 | program | Windows: two saves of the login within a tick of the clock looked like one | db8361b87 |
| `TestEventsWaitForTheCollector` | 7 | 9 | Linux | 28 | test | did not wait until the oldest event was left out | e66d40b47 |
| `TestFoldersWithoutNewConversations` | 4 | 13 | Windows | 29 | test | Windows: removed a folder that a program still looked at | 01006badb |
| `TestMonitorRunsWithTheConversation` | 4 | 6 | Linux | 26 to 29 | test | moved its clock before the timer was set | 83bd3c64c |
| `TestLongSessionTurnBudget` | 3 | 12 | Linux | 23 to 24 | test | counted what a pool and the writer of events allocate by chance | 79ce2dfea |
| `TestPrintStoppedEndsTheTurn` | 3 | 6 | Windows, macOS | 24 | test | took a time for the order: a slow computer stops the commands later | 533e0e724 |
| `TestSettingSourcesSkills` | 3 | 3 | Linux | 29 | test | saved a session that it had read while a turn wrote | eb800ce9a |
| `TestTerminalScroll` | 2 | 4 | Linux (e2e) | 28 | test | scrolled before the turn had ended | 023cdb007 |
| `TestPerformanceBudgetViewSearch` | 2 | 3 | Linux | 23 | test | measured time | 41fe03d02 |
| `TestPerformanceBudgetView` | 2 | 2 | Linux | 23 to 29 | test | measured time; later counted what several pools lose by chance with -race | 41fe03d02, #1023 |
| `TestModelListsAskedOnce` | 2 | 4 | Windows | 29 to 31 | test | 4 s, the limit of a list, passed before a hundred lists were through | #1023 |
| `TestPerformanceBudgetStore` | 1 | 7 | macOS | 23 | test | measured time | 10d3381cc |
| `TestEveryCommandFailsInWords` | 1 | 7 | Windows | 29 | test | 300 ms for a git that was slow | ea65f260e |
| `TestAlwaysSaysThatItLoads` | 1 | 3 | Linux | 29 | test | the same | ea65f260e |
| `TestViewImageRefused` | 1 | 3 | Windows | 23 | test | the random name of its folder held the number it looks for | 5c3860cda |
| `TestNoPersistenceStreamInputInterrupted` | 1 | 6 | Linux | 23 | test | race in a variable of its own | 4d7bdf511 |
| `TestLoginReplacedAtOnce` | 1 | 4 | Linux | 25 | test | took the length of a file for its content | 11a046aa7 |
| `TestConversationOutlivesAFullDisk` | 1 | 3 | Windows | 29 | test | Windows: its folder was still in use at the end | c11b92388 |
| `TestSkillCommandsRun` | 1 | 2 | Windows | 29 | test | 5 s of its own where the program gives 120 s; the first start of a shell is slow | 4fd72172d |
| `TestReadsDoNotWaitForTheDisk` | 1 | 1 | macOS | 23 | test | looked while the append still took its number, and gave it 10 ms; a busy Mac needed longer. Read from the code of that day, not made to happen | 4f90f7363 |
| `TestUnchangedSnapshotHashesNothing` | 1 | 1 | Windows | 23 | test | measured time | 41fe03d02 |
| `TestMessageTurnKeepsRestrictions` | 1 | 1 | Windows | 23 | test | 5 s for a turn | d2c09dc34 |
| `TestLegacySSEServer` | 1 | 1 | Linux | 23 | test | another test closed the connections that all share | 10d3381cc |
| `TestRulesForOneSubagentAndSkill` | 1 | 1 | Linux | 25 | test | did not wait for the subagent, which starts in the background | 5bde82e7c |
| `TestStreamPingsAndWaitsWithoutGoroutines` | 1 | 1 | Windows | 29 | test | counted the goroutines of the whole process | 6b0dc5c32 |
| `TestDeletedSessionLeavesTheFile` | 1 | 1 | Windows | 29 | test | Windows: its folder was still in use at the end | 3939d8504 |
| `TestNewConversationOnThePage` | 1 | 1 | Linux | 29 | test | waited at its end for a stream of events that the browser had opened again; the package ran into its 10 minutes | ea65f260e |
| `docs/OPERATIONS.md` | 1 | 1 | Linux (e2e) | 29 | test | asked for a free port, which another program took before it was used | c11b92388 |
| `TestHiddenProgram` | 1 | 2 | Linux | 29 | test | commands of the tests beside it counted: it needs a moment in which none runs | #1023 |
| `TestUpdateAgainWhileOldProgramsRun` | 4 | 10 | Windows | 29 | open | not looked at here: it belongs to card #523 | open |

"Mended by" is a commit, or the pull request that holds the repair. None of the failed commits had it.

## Not run again, and not caused by the change

Nobody started a second attempt of these jobs. All but `TestMarketplaceWithoutEnd` failed on more than one branch, or on `main`.

| Test | Failed jobs | System | Days in December | Fault of | Reason | Mended by |
| --- | --- | --- | --- | --- | --- | --- |
| `TestForkedSkillRules` | 5 | Windows | 24 | program | a subagent in the background still wrote after the daemon had stopped | 74a97d75f |
| `TestGermanPermissions` | 2 | Windows | 29 | program | a long folder made a line of /permissions wider than the window; the test's folder has a name of random length | 4fd72172d |
| `TestMarketplaceWithoutEnd` | 1 | Windows | 31 | program | the folder of a download was deleted once, while git was still ending, and stayed | round-0.8.218 |
| `TestLiveOutputAtEnd` | 12 | Linux, Windows, macOS | 23 to 24 | test | took one event for a burst that lasts longer than a tick on a slow computer | 79ce2dfea |
| `TestLoadSettingsAgainIsCheap` | 3 | Windows | 28 to 29 | test | counted 404 and 410 allocations for 400; now it counts the difference | 279332dc1 |
| `TestStatusLine` | 2 | Windows | 28 | test | started a Python, which can take longer than a status line has | 4278f34b7 |

## Later on 31 December

Four more in one morning, each in one job of `Test (linux, race, Postgres)` and on a change that has nothing to do with it. All four are faults
of the test. Run by themselves, many at once, on `ubuntu-latest` (branch deleted):

| Test | Failed before | Failed after | Reason |
| --- | --- | --- | --- |
| `TestLostServerComesBack/turned_off` | 43 of 4176 | 0 of 1238 | counted every request as a try to connect again. The one it saw was a `GET`: the lost connection had just begun to open its event stream, and the server came to it only after the server was turned off |
| `TestHostSwitchesItsVersion` | 34 of 2713 | 0 of 3208 | its stand-in for a daemon answered without reading the message. The tests of this package keep no connections, so it then closed this one while the last bytes of the message were still written: "broken pipe". The daemon reads a message before it answers |
| `TestACopyThatIsBehindTakesOverPostgres` | 3 of 809 | 0 of 1104 | looked for the event of a turn's end as soon as the turn's state was "completed". The state is stored first, and the event after it |
| `TestTurnsOutlastALongOutagePostgres` | 2 of 1511 | 0 of 754 | gave that same event 200 ms after an outage; it came up to 464 ms after the state. It fails so seldom that the count alone would not prove the repair; the delay that was measured does |

## Six packages, 20 times each with `-race`

On `ubuntu-latest` with PostgreSQL 16, two runs of a package at once on one machine. Before: 29 December (run 52542558339). After: 30 December,
with #1005, #1008, #1012, #1013, #1023 and this change (run 52820035312). Both ran on a branch of their own, which is deleted.

| Package | Failed before | Failed after | What failed before |
| --- | --- | --- | --- |
| `internal/server` | 18 of 20 | 0 of 20 | `TestHiddenProgram` |
| `internal/runtime` | 0 of 20 | 0 of 20 | |
| `internal/tui` | 0 of 20 | 0 of 20 | |
| `internal/webui` | 2 of 20 | 0 of 20 | `TestAboutOnThePage` |
| `internal/store` | 2 of 20 | 0 of 20 | `TestAppendEventsRoundTripsPostgres`: two runs on one database waited for each other. It never failed so in CI. |
| `test/handover` | 0 of 20 | 0 of 20 | |

## Without the repair the test fails

| Test | Without | With |
| --- | --- | --- |
| `TestSentBeforeTheConversationIsRead` (#1013) | 3 of 3 failed | 0 of 10 |
| `TestAppendEventsRoundTripsPostgres`, two runs at once, 100 times each | 13 and 14 failed | 0 and 0 |
| `TestHiddenProgram`, beside a program that counts | 5 of 5 failed | 0 of 5 |
| `TestAllocatedWithPools` | failed | 0 of 10 |
| `TestACopyThatIsBehindTakesOverPostgres`, the event stored 300 ms later | 5 of 5 failed | 0 of 5 |
