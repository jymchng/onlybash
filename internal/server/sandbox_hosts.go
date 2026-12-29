package server

import (
	"context"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// askHost reports whether a host that the settings do not name is refused.
// closed is what refuses it whatever the person says, "" for nothing.
type askHost func(host, closed string) bool

// asked is what a run's sandbox asks the conversation: for hosts, and for the
// paths of sandbox.filesystem.ask. dir is the folder whose settings govern it.
type asked struct {
	dir   string
	host  askHost
	paths func(path string) bool // allowed for the session
	lost  func(paths []string)   // hears of files that lost their cover while a command ran
	open  func(problem string)   // hears why commands run without a sandbox; "" when they do not
}

// sandboxHosts decides about hosts one by one: when the network was neither
// turned on nor, in so many words, off, or when it is on except for some.
// Nil: the network value alone counts. Where the settings close all but the
// listed hosts (strictAllowlist, allowManagedDomainsOnly), nothing opens another:
// not the network value, and not what the person allowed in the conversation.
func sandboxHosts(st *config.SandboxSettings, network bool, flag *config.Settings, refused askHost) sandbox.Hosts {
	allowed, denied := st.Network.AllowedDomains, st.Network.DeniedDomains
	closed := st.Network.ClosedBy()
	if closed != "" {
		network = false
	}
	if st.Backend == sandbox.BackendLandlock || network && len(denied) == 0 || !network && config.SandboxNetworkOff(flag) {
		return nil
	}
	return func(host string, port uint16) (bool, error) {
		host = config.CleanHost(host)
		if config.HostListed(denied, host, port) {
			return false, errs.Errorf("%s is on the list of denied hosts (sandbox.network.deniedDomains)", host)
		}
		if config.HostListed(allowed, host, port) {
			return true, nil
		}
		if network {
			return false, nil
		}
		if refused != nil && !refused(host, closed) && closed == "" {
			return true, nil // the person said yes to this very name
		}
		if closed != "" {
			return false, errs.Errorf("%s is not among the hosts that commands may connect to, and no other can be allowed here (%s)", host, closed)
		}
		return false, errs.Errorf("%s is not among the hosts that commands may connect to (sandbox.network.allowedDomains in %s)", host, config.SettingsPath())
	}
}

// SandboxHosts is sandboxHosts for a command that belongs to no conversation.
func SandboxHosts(st *config.SandboxSettings, network bool) sandbox.Hosts {
	return sandboxHosts(st, network, nil, nil)
}

// coverLost tells the person that commands could write protected files.
func coverLost(paths []string) string {
	return "While a command ran, another program replaced " + strings.Join(paths, ", ") +
		", which commands may not change. Until it ended, the command could write there. Look at the file before you go on; the next command cannot."
}

// asksPerson asks the conversation that task belongs to: what the person
// allowed there counts, and what is refused is offered to them.
func (e *Executor) asksPerson(ctx context.Context, task *core.Task, session *core.Session) asked {
	var mu sync.Mutex
	told := map[string]bool{}
	conversation, _ := conversationPath(ctx, e.srv.Store, session.ID, task)
	paths := func(path string) bool { return e.srv.modes.PathAllowed(conversation, path) }
	return asked{settingsDir(task), func(host, closed string) bool {
		if closed != "" {
			e.srv.modes.ListClosedHost(conversation, host, closed)
		} else if !e.srv.modes.RefuseHost(conversation, host) {
			return false
		}
		mu.Lock()
		first := !told[host]
		told[host] = true
		mu.Unlock()
		if first {
			e.recordEvent(context.WithoutCancel(ctx), task, session, core.Event{Type: core.EventHostRefused, Data: map[string]any{"host": host}})
		}
		return true
	}, paths, func(paths []string) {
		e.recordEvent(context.WithoutCancel(ctx), task, session, core.Event{Type: "settings.switches_off", Data: map[string]any{"message": coverLost(paths)}})
	}, func(problem string) { e.reportSettings(ctx, task, session, session.ID+" sandbox", problem) }}
}
