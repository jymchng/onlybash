package runtime

import "golang.org/x/sys/windows"

// diskFree is how much this person can still write where dir is.
func diskFree(dir string) (free uint64, ok bool) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, false
	}
	return free, windows.GetDiskFreeSpaceEx(p, &free, nil, nil) == nil
}
