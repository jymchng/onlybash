package main

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/remote"
	"github.com/jymchng/onlybash/internal/termtext"
)

// hostsWait bounds the look at all hosts, which are asked at once.
var hostsWait = 10 * time.Second

// printHosts says of each host in settings remoteHosts whether it answers. A
// computer that is switched off is no fault of the installation; a refused
// token, a wrong setting or another protocol is.
func printHosts(ctx context.Context, stdout io.Writer) []string {
	reg := remote.FromSettings()
	reg.Version, reg.GOOS = version, remoteGOOS
	defer reg.Close()
	names := reg.Names()
	if len(names) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, hostsWait)
	defer cancel()
	found := make([]remote.Check, len(names))
	took, late := make([]time.Duration, len(names)), make([]bool, len(names))
	var all sync.WaitGroup
	for i, name := range names {
		all.Go(func() {
			start := time.Now()
			found[i] = reg.Check(ctx, name, true)
			took[i], late[i] = time.Since(start), ctx.Err() != nil
		})
	}
	all.Wait()
	var issues []string
	fmt.Fprintln(stdout, "\nOther computers")
	for i, name := range names {
		chk := found[i]
		if chk.Usable() {
			fmt.Fprintf(stdout, "- %s: %s, %s, answered in %s\n", name, chk.Status, termtext.Printable(chk.Version), took[i].Round(time.Millisecond))
			continue
		}
		why := termtext.Printable(chk.Reason)
		if late[i] {
			why = fmt.Sprintf("no answer within %s", hostsWait)
		}
		fmt.Fprintf(stdout, "- %s: %s (%s)\n", name, chk.Status, why)
		switch do := hostAdvice(name, chk.Status); chk.Status {
		case remote.StatusUnreachable:
			fmt.Fprintf(stdout, "  %s\n", do)
		default:
			issues = append(issues, fmt.Sprintf("the host %s: %s. %s", name, why, do))
		}
	}
	return issues
}

func hostAdvice(name, status string) string {
	switch status {
	case remote.StatusUnauthorized:
		return "Give it the right token: `onlybash remote login " + name + "`"
	case remote.StatusIncompatible:
		return "Update OnlyBash on both computers: `onlybash update`"
	case remote.StatusMisconfigure:
		return "Correct remoteHosts." + name + " in the settings; `onlybash remote test " + name + "` shows each step"
	}
	return "Is it switched on and in the network? `onlybash remote test " + name + "` shows each step"
}
