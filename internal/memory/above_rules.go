package memory

import (
	"context"
	"os"
	"slices"
)

// AboveRules lists the rules with paths of the folders above a project,
// outermost first (card #483). Load says of each whether it may load: only
// after the yes that the other rules there need. Where other people may
// write, nothing is read.
func AboveRules(ctx context.Context, dirs []string) (out []Entry) {
	l := &loader{ctx: ctx}
	l.home, _ = os.UserHomeDir()
	for _, dir := range dirs {
		folders := ruleFolders
		if l.home != "" && sameFolder(l.home, dir) {
			folders = slices.DeleteFunc(slices.Clone(folders), func(f string) bool { return f == userRules }) // the person's own, in Entries
		}
		folders = slices.DeleteFunc(slices.Clone(folders), func(f string) bool {
			return l.refuseAbove(File{Root: dir, Name: f}) != ""
		})
		list := ruleIndex(ctx, dir, dir, folders, nil)
		for i := range list {
			list[i].File.Above = true
		}
		sortEntries(list)
		out = append(out, list...)
	}
	return out
}
