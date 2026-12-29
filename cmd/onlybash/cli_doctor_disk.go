package main

import (
	"cmp"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
)

// diskKinds are the parts of the OnlyBash folder, by the names in it. What is not
// among them counts as "other files".
var diskKinds = []struct {
	what  string
	names []string
	limit string // what bounds it
}{
	{"conversations", []string{"sessions", "tasks"}, "they stay until you delete them, or cleanupPeriodDays does"},
	{"list of conversations", []string{"daemon"}, ""},
	{"file snapshots", []string{"snapshots"}, "at most 5 GB; the oldest go first"},
	{"logs", []string{"daemon.log", "daemon.log.1", "crashes", "debug"}, "bounded"},
	{"plugins", []string{"plugins"}, "`onlybash plugin uninstall`"},
	{"clones for sessions of other hosts", []string{"workspaces", "bundles"}, "yours to delete: they can hold work"},
}

// diskMuch is from where on doctor says how to have less.
const diskMuch = 2 << 30

// printDisk says what takes how much room in the OnlyBash folder. It follows no
// link.
func printDisk(out io.Writer, home, data string, much int64) (issues []string) {
	sizes := map[string]int64{}
	kind := map[string]string{}
	for _, k := range diskKinds {
		for _, n := range k.names {
			kind[n] = k.what
		}
	}
	const other = "other files"
	conversations := 0
	for _, root := range slices.Compact([]string{home, data}) {
		if root == "" {
			continue
		}
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			path := filepath.Join(root, e.Name())
			if root == home && data != home && path == filepath.Clean(data) {
				continue // counted by itself
			}
			sizes[cmp.Or(kind[e.Name()], other)] += folderSize(path)
			if e.Name() == "sessions" {
				list, _ := os.ReadDir(path)
				for _, x := range list {
					if x.IsDir() && !strings.HasPrefix(x.Name(), "_") && !strings.HasPrefix(x.Name(), ".") {
						conversations++
					}
				}
			}
		}
	}
	var total int64
	for _, n := range sizes {
		total += n
	}
	fmt.Fprintf(out, "\nDisk\n- %s in %s\n", diskSize(total), home)
	for _, k := range diskKinds {
		n := sizes[k.what]
		if n == 0 {
			continue
		}
		line := "  " + diskSize(n) + " " + k.what
		if k.what == "conversations" {
			line += fmt.Sprintf(" (%d with those of subagents)", conversations)
		}
		if k.limit != "" {
			line += ": " + k.limit
		}
		fmt.Fprintln(out, line)
	}
	if n := sizes[other]; n > 0 {
		fmt.Fprintln(out, "  "+diskSize(n)+" "+other)
	}
	if days, err := config.CleanupDays(); err == nil && days == 0 && sizes["conversations"] > much {
		issues = append(issues, "the conversations take "+diskSize(sizes["conversations"])+" and are never deleted: `onlybash config set cleanupPeriodDays 90` deletes those that were not used for 90 days; ctrl+x twice in `onlybash agents` deletes a single one")
	}
	return issues
}

// folderSize is the length of all files at path; what cannot be read is left out.
func folderSize(path string) (sum int64) {
	_ = filepath.WalkDir(path, func(_ string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return nil
		}
		if fi, err := e.Info(); err == nil {
			sum += fi.Size()
		}
		return nil
	})
	return sum
}

func diskSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f kB", float64(n)/(1<<10))
}
