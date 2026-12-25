package script_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/jymchng/onlybash/internal/workflow/script"
)

// The engine has no open file but its three pipes and what Go's runtime opens
// in it: the limits of its cgroup, and the poller. Go hands no file of its own
// to a child, but one that this process was itself started with goes along, as
// on GitHub's runners, unless the engine closes it.
func TestTheEngineHasNoOpenFile(t *testing.T) {
	var pipe [2]int
	if err := syscall.Pipe(pipe[:]); err != nil { // without close-on-exec, like an inherited one
		t.Fatal(err)
	}
	defer syscall.Close(pipe[0])
	defer syscall.Close(pipe[1])
	looked := false
	r := script.Runner{Agent: func(context.Context, script.Call) (json.RawMessage, error) {
		engines, _ := filepath.Glob("/proc/[0-9]*/cmdline")
		for _, f := range engines {
			args, _ := os.ReadFile(f)
			dir := filepath.Dir(f)
			stat, _ := os.ReadFile(dir + "/status")
			if !strings.HasSuffix(string(args), "\x00"+script.EngineArg+"\x00") || !strings.Contains(string(stat), fmt.Sprintf("\nPPid:\t%d\n", os.Getpid())) {
				continue
			}
			looked = true
			fds, err := os.ReadDir(dir + "/fd")
			if err != nil {
				t.Error(err)
			}
			for _, fd := range fds {
				to, _ := os.Readlink(dir + "/fd/" + fd.Name())
				if n, _ := strconv.Atoi(fd.Name()); n > 2 && !strings.HasPrefix(to, "/sys/fs/cgroup/") && !strings.HasPrefix(to, "/proc/") && !strings.HasPrefix(to, "anon_inode:[event") {
					t.Errorf("the engine has %s open: %s", fd.Name(), to)
				}
			}
		}
		return json.RawMessage(`1`), nil
	}}
	if got, err := run(t, r, "return await agent('x')", ""); err != nil || got != "1" || !looked {
		t.Error(got, err, looked)
	}
}
