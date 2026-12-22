// Package hooks runs a person's own commands at points of an agent run, in
// Claude Code's settings format (PRD-058): it reads the hooks of each
// settings file, decides which of them a person has approved, and runs the
// ones that match an event.
//
// Nothing here runs before a person approved exactly that content. The rule
// is enforced in one place: Load marks a Source approved only when the
// approval store holds the hash of its definitions and of every script they
// name, and a Runner runs handlers of approved sources only, after checking
// the scripts once more.
package hooks
