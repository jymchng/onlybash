package sandbox

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"math"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jymchng/onlybash/internal/errs"
)

// Many turns that run commands use up the processes and open files that this
// computer, or a container, allows (card #530). The daemon needs some itself: a
// Go program that cannot have one more thread ends, and every turn with it. So a
// command waits while there is little room, what it starts comes up against the
// limit on processes before the daemon does (but not in the sandbox, whose
// processes are counted apart), and the daemon has its threads from the start.

const (
	// Kept free for the daemon, or a quarter where the limit is low.
	processReserve = 512
	// What a command that was just let in will use here.
	processesEach, filesEach = 10, 12
	// So many run however little room there is: it may not be commands that take it.
	roomForSome = 4
	// A limit above these is not looked at: counting costs more than it is worth.
	processesPlenty, filesPlenty = 16_000, 60_000
	// A command keeps some of the daemon's threads busy: one waits for its end,
	// others store what it prints.
	threadsEach = 4
	roomFor     = 200 * time.Millisecond // how long a count is good for
)

// room is what is in use of one limit.
type room struct {
	what, how   string
	used, limit int
	each        int
	free        int // to be kept
}

func (r room) full(more int) bool { return r.used+(more+1)*r.each > r.limit-r.free }

func reserve(limit int) int { return min(processReserve, limit/4) }

// processesFree is what commands leave the daemon of a limit on processes (ulimit -u).
func processesFree(limit int) int { return reserve(limit) / 2 }

// commandProcesses is how many processes this person may have for a command to
// start one more.
func commandProcesses(limit int) int { return limit - processesFree(limit) }

type rooms struct {
	mu    sync.Mutex
	at    time.Time
	all   []room
	since int           // commands let in since then
	runs  int           // now
	most  int           // so many at once; 0: any number
	count func() []room // a test's own
}

var commandRoom = rooms{count: countRooms}

// enter lets a command in when there is room, or says what is full.
func (r *rooms) enter(now time.Time) (full *room) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now.Sub(r.at) >= roomFor {
		r.all, r.at, r.since = r.count(), now, 0
	}
	if r.most > 0 && r.runs >= r.most {
		return &room{what: "commands at once", how: "ulimit -u, or the pids limit of the container or service", used: r.runs, limit: r.most}
	}
	for _, one := range r.all {
		if r.runs >= roomForSome && one.full(r.since) {
			return &one
		}
	}
	r.since++
	r.runs++
	return nil
}

func (r *rooms) leave() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs--
}

// wait returns when a command may start; leave is for its end.
func (r *rooms) wait(ctx context.Context, most time.Duration) (leave func(), err error) {
	until := time.Now().Add(most)
	for {
		now := time.Now()
		full := r.enter(now)
		if full == nil {
			return r.leave, nil
		}
		if now.After(until) {
			return nil, errs.Errorf("nothing was run: %d of the %d %s that OnlyBash may have here are in use, and it waited %s for some to end. Try again later, stop what is not needed, or raise the limit (%s): %w",
				full.used, full.limit, full.what, most, full.how, ErrUnavailable)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(roomFor):
		}
	}
}

func waitForRoom(ctx context.Context) (leave func(), err error) {
	return commandRoom.wait(ctx, roomWait)
}

func countRooms() (all []room) {
	var l unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_NOFILE, &l) == nil && l.Cur < filesPlenty {
		if fds, err := os.ReadDir("/proc/self/fd"); err == nil {
			all = append(all, room{"open files", "ulimit -n", len(fds), int(l.Cur), filesEach, min(64, int(l.Cur)/8)})
		}
	}
	if n, ok := processLimit(); ok {
		all = append(all, room{"processes and threads", "ulimit -u", threadsOf(os.Getuid()), n, processesEach, processesFree(n)})
	}
	if used, limit, ok := groupProcesses("/proc/self/cgroup", "/sys/fs/cgroup"); ok {
		all = append(all, room{"processes and threads", "the pids limit of the container or service", used, limit, processesEach, reserve(limit)})
	}
	return all
}

// processLimit is how many processes and threads this person may have; not ok when
// there is none worth looking at. The kernel does not hold root to it.
func processLimit() (int, bool) {
	var l unix.Rlimit
	if os.Getuid() == 0 || unix.Getrlimit(unix.RLIMIT_NPROC, &l) != nil || l.Cur >= processesPlenty {
		return 0, false
	}
	return int(l.Cur), true
}

// leaveRoom has the process that was just started, and what it starts, come up
// against the limit on processes before the daemon does.
func leaveRoom(pid int) {
	if n, ok := processLimit(); ok {
		var l unix.Rlimit
		if unix.Prlimit(pid, unix.RLIMIT_NPROC, nil, &l) == nil && l.Cur == uint64(n) {
			l.Cur = uint64(commandProcesses(n))
			_ = unix.Prlimit(pid, unix.RLIMIT_NPROC, &l, nil)
		}
	}
}

func threadsOf(uid int) (n int) {
	dirs, _ := os.ReadDir("/proc")
	for _, d := range dirs {
		if c := d.Name()[0]; c < '0' || c > '9' {
			continue
		}
		var st unix.Stat_t
		if unix.Stat("/proc/"+d.Name(), &st) != nil || int(st.Uid) != uid {
			continue
		}
		raw, err := os.ReadFile("/proc/" + d.Name() + "/stat")
		if err != nil {
			continue
		}
		// After the name in brackets, the 18th field is the number of threads.
		f := bytes.Fields(raw[bytes.LastIndexByte(raw, ')')+1:])
		if len(f) > 17 {
			t, _ := strconv.Atoi(string(f[17]))
			n += max(t, 1)
		}
	}
	return n
}

// groupProcesses is the tightest pids limit of the control groups (version 2) this
// process is in.
func groupProcesses(self, root string) (used, limit int, ok bool) {
	raw, err := os.ReadFile(self)
	if err != nil {
		return 0, 0, false
	}
	_, group, found := strings.Cut("\n"+string(raw), "\n0::")
	if !found {
		return 0, 0, false
	}
	group, _, _ = strings.Cut(group, "\n")
	left := math.MaxInt
	for dir := path.Clean("/" + group); ; dir = path.Dir(dir) {
		most, err1 := numberIn(root + dir + "/pids.max") // "max" is no number
		now, err2 := numberIn(root + dir + "/pids.current")
		if err := cmp.Or(err1, err2); err == nil && most < processesPlenty && most-now < left {
			left, used, limit, ok = most-now, now, most, true
		}
		if dir == "/" {
			return used, limit, ok
		}
	}
}

func numberIn(file string) (int, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(raw)))
}

// LowLimits says which limits of this process are too low for hundreds of turns.
func LowLimits() (say []string) {
	var l unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_NOFILE, &l) == nil && l.Cur < 4096 {
		say = append(say, fmt.Sprintf("%d open files (ulimit -n)", l.Cur))
	}
	if n, ok := processLimit(); ok && n < 4096 {
		say = append(say, fmt.Sprintf("%d processes and threads (ulimit -u)", n))
	}
	if _, n, ok := groupProcesses("/proc/self/cgroup", "/sys/fs/cgroup"); ok && n < 4096 {
		say = append(say, fmt.Sprintf("%d processes and threads (the pids limit of the container or service)", n))
	}
	return say
}

// TakeThreads has this process make the threads it needs while it can, where
// processes are few. Go keeps them for later.
func TakeThreads() {
	most := 0
	if n, ok := processLimit(); ok {
		most = n
	}
	if _, n, ok := groupProcesses("/proc/self/cgroup", "/sys/fs/cgroup"); ok && (most == 0 || n < most) {
		most = n
	}
	var p [2]int
	if most == 0 || unix.Pipe2(p[:], unix.O_CLOEXEC) != nil {
		return
	}
	n := min(512, most/6)
	commandRoom.mu.Lock()
	commandRoom.most = max(roomForSome, n/threadsEach)
	commandRoom.mu.Unlock()
	var in, out sync.WaitGroup
	for range n {
		in.Add(1)
		out.Go(func() {
			in.Done()
			_, _ = unix.Read(p[0], make([]byte, 1)) // blocks the thread, so the next needs another
		})
	}
	in.Wait()
	_ = unix.Close(p[1])
	out.Wait()
	_ = unix.Close(p[0])
}
