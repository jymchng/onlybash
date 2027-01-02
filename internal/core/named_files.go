package core

// MetaNamedFiles is the task metadata key with the absolute paths, one per
// line, that a person typed or dropped in the prompt. view_image may open
// these outside the project (PRD-073, section 2). Only the client a person
// types in sets it: no task that a program makes may carry it.
const MetaNamedFiles = "named_files"

// MetaNarrowed marks a prompt from a terminal that opened a session and has
// flags of its own that take something away. They hold for that prompt: the
// session does not keep them, and goes on with those of the one before.
const MetaNarrowed = "narrowed_here"

// MaxNamedFiles is how many of them count.
const MaxNamedFiles = 20
