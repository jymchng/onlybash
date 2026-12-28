# The journal of the state file and older versions (card #481)

`walk.txt`: the program of this branch (NEW) and the released v0.8.201, linux/amd64,
with a throwaway home and a stand-in model. The state file has 300 agents with a long
description, so that it is larger than 1 MiB. The daemon is killed while the journal
holds a new conversation, a permission mode put back from `bypassPermissions` to
`manual`, and the removal of a schedule. v0.8.201 refuses the file and changes nothing;
the new program then has all three. After a clean stop v0.8.201 reads everything.

The second part damages the first line of the journal, and then makes it name another
state file.
