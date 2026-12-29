package startedby

import "golang.org/x/sys/unix"

func limited() bool {
	var l unix.Rlimit
	return unix.Getrlimit(unix.RLIMIT_MSGQUEUE, &l) == nil && LimitOfDaemon(l.Max)
}

// LimitOfDaemon reports whether a hard limit for message queues is one that a
// daemon set for what it starts: others are whole kilobytes, or none.
func LimitOfDaemon(most uint64) bool {
	return most == unix.RLIM_INFINITY-1 || most != unix.RLIM_INFINITY && (most+1)%1024 == 0
}
