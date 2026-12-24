package core

// MetaFileMentions is the task metadata key with the "@file" mentions, one
// path per line without its @, that a person typed in the prompt. The runtime
// adds those files to it. Like MetaNamedFiles, only the client a person types
// in sets it.
const MetaFileMentions = "file_mentions"

// MetaMentionsOff ("true") makes the runtime name the mentioned files and add
// none of them.
const MetaMentionsOff = "file_mentions_off"

// MaxFileMentions is how many mentions of one prompt count, as in Claude Code.
const MaxFileMentions = 100
