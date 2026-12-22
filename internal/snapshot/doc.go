// Package snapshot records what a project's files looked like before and
// after each turn, and puts them back on request (PRD-059).
//
// Each project gets one bare git repository of its own under
// <data>/snapshots. The project's own repository is only ever read: its
// index, refs, HEAD, config and object store stay as they are, and its
// hooks, filters and config never run. Blobs the project already has are
// borrowed from its object store rather than copied; trees and changed
// files are always written to the snapshot store.
//
// Restoring is built so that a person's work is never lost: only paths a
// dropped turn changed are touched, anything else that touched them since
// makes them a conflict, a file is replaced only while it still holds what
// the safety snapshot recorded, and the restore itself can be undone.
package snapshot
