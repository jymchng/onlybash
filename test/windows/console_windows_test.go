//go:build e2e

package windows

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// job holds everything a walk starts: it ends with the walk.
type job struct{ h windows.Handle }

func newJob(t *testing.T) *job {
	t.Helper()
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE}}
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		t.Fatal(err)
	}
	return &job{h}
}

// end stops what is left and waits until it is gone, and its files are free.
func (j *job) end() {
	_ = windows.TerminateJobObject(j.h, 1)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end) && len(j.programs()) > 0; {
		time.Sleep(50 * time.Millisecond)
	}
	_ = windows.CloseHandle(j.h)
}

// programs are the processes of the walk, by their id.
func (j *job) programs() map[uint32]string {
	var list struct {
		assigned, count uint32
		ids             [1000]uintptr
	}
	const basicProcessIDList = 3
	if err := windows.QueryInformationJobObject(j.h, basicProcessIDList, uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil); err != nil {
		return nil
	}
	found := map[uint32]string{}
	for _, id := range list.ids[:min(int(list.count), len(list.ids))] {
		p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(id))
		if err != nil {
			continue
		}
		name := make([]uint16, 1000)
		n := uint32(len(name))
		_ = windows.QueryFullProcessImageName(p, 0, &name[0], &n)
		_ = windows.CloseHandle(p)
		found[uint32(id)] = windows.UTF16ToString(name[:n])
	}
	return found
}

// console is a window of a walk with a shell in it.
type console struct {
	*walk
	*screen
	pty     windows.Handle
	in, out *os.File
	name    string
	sent    []string
	missed  int
}

// open starts a shell in a pseudo console, as Windows Terminal does.
func (w *walk) open(name, line string, width, height int) *console {
	w.t.Helper()
	must := func(err error) {
		w.t.Helper()
		if err != nil {
			w.t.Fatal(name, err)
		}
	}
	var inR, inW, outR, outW windows.Handle
	must(windows.CreatePipe(&inR, &inW, nil, 0))
	must(windows.CreatePipe(&outR, &outW, nil, 0))
	c := &console{walk: w, name: name, in: os.NewFile(uintptr(inW), "in"), out: os.NewFile(uintptr(outR), "out")}
	c.screen = newScreen(width, height, func(s string) { go func() { _, _ = c.in.WriteString(s) }() })
	must(windows.CreatePseudoConsole(windows.Coord{X: int16(width), Y: int16(height)}, inR, outW, 0, &c.pty))
	_, _ = windows.CloseHandle(inR), windows.CloseHandle(outW)

	attrs, err := windows.NewProcThreadAttributeList(1)
	must(err)
	defer attrs.Delete()
	must(attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&c.pty)), unsafe.Sizeof(c.pty)))
	start := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	start.Cb = uint32(unsafe.Sizeof(start))
	start.Flags = windows.STARTF_USESTDHANDLES // else it would get the ones of the test
	command, err := windows.UTF16PtrFromString(line)
	must(err)
	dir, err := windows.UTF16PtrFromString(w.project)
	must(err)
	var block []uint16
	for _, kv := range w.env {
		u, err := windows.UTF16FromString(kv)
		must(err)
		block = append(block, u...)
	}
	block = append(block, 0)
	var p windows.ProcessInformation
	must(windows.CreateProcess(nil, command, nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT|windows.CREATE_SUSPENDED, &block[0], dir, &start.StartupInfo, &p))
	must(windows.AssignProcessToJobObject(w.job.h, p.Process))
	_, err = windows.ResumeThread(p.Thread)
	must(err)
	_, _ = windows.CloseHandle(p.Thread), windows.CloseHandle(p.Process)

	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, err := c.out.Read(buf)
			_, _ = c.screen.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	w.consoles = append(w.consoles, c)
	return c
}

// close is the X of the window.
func (c *console) close() {
	if c.pty != 0 {
		windows.ClosePseudoConsole(c.pty)
		c.pty = 0
		_ = c.in.Close()
	}
}

func (c *console) resizeTo(width, height int) {
	c.t.Helper()
	c.screen.resize(width, height)
	if err := windows.ResizePseudoConsole(c.pty, windows.Coord{X: int16(width), Y: int16(height)}); err != nil {
		c.t.Fatal(err)
	}
}

// keys as a terminal sends them. An escape comes as Windows Terminal sends it,
// as a key that goes down and up: a lone 0x1b joins the next character.
var keys = strings.NewReplacer("<enter>", "\r", "<esc>", "\x1b[27;1;27;1;0;1_\x1b[27;1;27;0;0;1_", "<up>", "\x1b[A", "<down>", "\x1b[B", "<ctrl+c>", "\x03", "<ctrl+b>", "\x02", "<ctrl+o>", "\x0f", "<ctrl+u>", "\x15", "<tab>", "\t", "<shift+tab>", "\x1b[Z")

// press types text at once; <enter> and the like are keys, each on its own.
func (c *console) press(text string) {
	c.t.Helper()
	c.sent = append(c.sent, text)
	for text != "" {
		part := text
		if i := strings.IndexByte(text[1:], '<'); text[0] != '<' && i >= 0 {
			part = text[:i+1]
		} else if text[0] == '<' {
			part = text[:strings.IndexByte(text, '>')+1]
		}
		text = text[len(part):]
		if _, err := c.in.WriteString(keys.Replace(part)); err != nil {
			c.t.Fatal(err)
		}
		time.Sleep(250 * time.Millisecond) // a key right behind text counts as pasted
	}
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// shows waits until all texts are on the screen, wherever their rows break. One
// that never comes is a failure, and the walk goes on: the screens after it
// say more.
func (c *console) shows(texts ...string) bool {
	c.t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		now, missing := oneLine(c.show(false)), ""
		for _, text := range texts {
			if !strings.Contains(now, oneLine(text)) {
				missing = text
				break
			}
		}
		if missing == "" {
			return true
		}
		if time.Now().After(end) {
			c.t.Errorf("%s: the screen never showed %q\nkeys sent: %q\n%s", c.name, missing, c.sent, c.show(false))
			c.save("MISSING")
			if c.missed++; c.missed > 1 {
				c.t.FailNow()
			}
			return false
		}
	}
}

// save keeps the screen, once it stands still, as a file for a person to look at.
func (c *console) save(name string) {
	c.t.Helper()
	last, since := c.show(true), time.Now()
	for end := time.Now().Add(5 * time.Second); time.Since(since) < 400*time.Millisecond && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if now := c.show(true); now != last {
			last, since = now, time.Now()
		}
	}
	c.count++
	file := fmt.Sprintf("%s-%02d-%s-%s", c.prefix, c.count, c.name, name)
	for ending, text := range map[string]string{".txt": c.show(false), ".ansi": last} {
		if err := os.WriteFile(screens(c.t)+`\`+file+ending, []byte(text), 0o600); err != nil {
			c.t.Error(err)
		}
	}
}
