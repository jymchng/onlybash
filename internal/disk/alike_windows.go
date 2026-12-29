package disk

import (
	"io/fs"
	"os"
	"syscall"
	"unsafe"
)

var replaceFile = syscall.NewLazyDLL("kernel32.dll").NewProc("ReplaceFileW")

// alike reports whether tmp can take old's place: old has one name.
// ReplaceFile gives tmp the rest: access list, attributes, streams.
func alike(_, old *os.File, _ fs.FileInfo) bool {
	var info syscall.ByHandleFileInformation
	return syscall.GetFileInformationByHandle(syscall.Handle(old.Fd()), &info) == nil && info.NumberOfLinks == 1
}

func rename(_ Dir, _, _ string, tmp, old *os.File) error {
	from, err := syscall.UTF16PtrFromString(tmp.Name())
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(old.Name())
	if err != nil {
		return err
	}
	// Without a backup name both files keep their names when it fails.
	return patiently(inUse, func() error {
		if ok, _, err := replaceFile.Call(uintptr(unsafe.Pointer(to)), uintptr(unsafe.Pointer(from)), 0, 0, 0, 0); ok == 0 {
			return err
		}
		return nil
	})
}
