package disk

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestProbe(t *testing.T) {
	for _, dir := range []string{`C:\Users\runneradmin`, os.Getenv("RUNNER_TEMP")} {
		for _, access := range []uint32{syscall.GENERIC_READ, syscall.GENERIC_WRITE, syscall.GENERIC_READ | syscall.GENERIC_WRITE, syscall.GENERIC_READ | 0x10000} {
			for n := range 3 {
				path := filepath.Join(dir, "probe.json")
				_ = os.WriteFile(path, []byte("rules"), 0o600)
				name, _ := syscall.UTF16PtrFromString(path)
				h, err := syscall.CreateFile(name, access, 0, nil, syscall.OPEN_EXISTING, 0, 0)
				_, e1 := os.ReadFile(path)
				time.Sleep(100 * time.Millisecond)
				_, e2 := os.ReadFile(path)
				f, e3 := os.OpenFile(path, os.O_RDONLY|nonblock, 0)
				if e3 == nil {
					f.Close()
				}
				_, e4 := ReadRegular(path, 100)
				t.Logf("%s access %x try %d: h=%x %v | read %v | later %v | open %v | regular %v", dir[:2], access, n, h, err, e1, e2, e3, e4)
				_ = syscall.CloseHandle(h)
				time.Sleep(50 * time.Millisecond)
			}
		}
	}
}
