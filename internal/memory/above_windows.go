package memory

import "io/fs"

// othersWrite is always true: outside the home folders every signed-in
// person may write to new folders of a disk, unless somebody changed that,
// and the mode of a file does not tell.
func othersWrite(fs.FileInfo) bool { return true }

// ownedLike is true in the home folder only, for the same reason.
func ownedLike(_, home fs.FileInfo) bool { return home != nil }
