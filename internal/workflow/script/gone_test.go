package script

import (
	"errors"
	"strings"
	"testing"
)

// TestGoneWithoutMemory: Go's collector does not check every refusal of memory.
// It then reads address 0 on a system stack, and nothing says "out of memory".
func TestGoneWithoutMemory(t *testing.T) {
	crash := errors.New("exit status 2")
	for stderr, want := range map[string]string{
		"SIGSEGV: segmentation violation\nPC=0x43855d m=5 sigcode=1 addr=0x0\n\ngoroutine 0 gp=0xa09aaf850e0 m=5 [idle]:\nruntime.(*spanQueue).tryDrain(": outOfMemory,
		"fatal error: runtime: cannot allocate memory\n": outOfMemory,
		"panic: runtime error: invalid memory address or nil pointer dereference\n[signal SIGSEGV: segmentation violation code=0x1]\n\ngoroutine 1 [running]:\n": "ended by itself",
	} {
		if err := gone(crash, stderr); !strings.Contains(err.Error(), want) {
			t.Errorf("%v; want %q for\n%s", err, want, stderr)
		}
	}
}
