//go:build windows

package sandbox

import (
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/jymchng/onlybash/internal/errs"
)

var ntResumeProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")

// jobs are the jobs of the commands that run, by the id of their first process.
var jobs struct {
	sync.Mutex
	of map[int]windows.Handle
}

// Start starts cmd in a job object of its own, which holds everything it
// starts. Killing the command ends the job, and so does the end of this process,
// however it comes: Windows closes the job's last handle then. over is called
// when cmd has ended; what it left running goes on, as elsewhere.
func Start(cmd *exec.Cmd) (over func(), err error) {
	over = func() {}
	job, err := newJob()
	if err != nil { // then as before there were jobs
		return over, cmd.Start()
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	// It waits until it is in the job: what it started before would not be.
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
	if err := cmd.Start(); err != nil {
		_ = windows.CloseHandle(job)
		return over, err
	}
	pid := cmd.Process.Pid
	inJob, resumed := error(nil), uintptr(1)
	err = cmd.Process.WithHandle(func(h uintptr) {
		inJob = windows.AssignProcessToJobObject(job, windows.Handle(h))
		if inJob == nil {
			jobs.Lock()
			if jobs.of == nil {
				jobs.of = map[int]windows.Handle{}
			}
			jobs.of[pid] = job
			jobs.Unlock()
		}
		resumed, _, _ = ntResumeProcess.Call(h)
	})
	over = func() { endJob(pid) }
	if inJob != nil {
		_ = windows.CloseHandle(job)
	}
	if err != nil || resumed != 0 {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		over()
		return func() {}, errs.Errorf("the program could not be started: NtResumeProcess %#x, %v", resumed, err)
	}
	return over, nil
}

// newJob is a job whose processes end with its last handle.
func newJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	if err := limitJob(job, windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func limitJob(job windows.Handle, flags uint32) error {
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = flags
	_, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	return err
}

// endJob lets go of a job; what still runs in it is on its own.
func endJob(pid int) {
	jobs.Lock()
	defer jobs.Unlock()
	if job, ok := jobs.of[pid]; ok {
		delete(jobs.of, pid)
		_ = limitJob(job, 0)
		_ = windows.CloseHandle(job)
	}
}

// setProcessGroup is a no-op on Windows: Start does it.
func setProcessGroup(cmd *exec.Cmd) {}

// killProcessGroup ends the process and what it started. taskkill goes from
// parent to child: it does not find what Git Bash started through a process
// that is gone already.
func killProcessGroup(pid int) error {
	jobs.Lock()
	job, ok := jobs.of[pid]
	if ok {
		err := windows.TerminateJobObject(job, 1)
		jobs.Unlock()
		return err
	}
	jobs.Unlock()
	return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
}

func processGroupAlive(int) bool { return false } // no sandbox here, so no proxy
