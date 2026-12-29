package server

import (
	"sort"

	"github.com/jymchng/onlybash/internal/core"
)

// modeNotes keeps permission modes that the store may not have (card #500), as
// files SESSION@MODE. A note counts until its mode, or a later one, is stored,
// whatever the clock says.
type modeNotes struct{ files noteFiles }

// read is the noted modes by session; of several the one that allows least.
func (n modeNotes) read() (map[string]core.PermissionMode, error) {
	noted, err := n.files.read()
	out := make(map[string]core.PermissionMode, len(noted))
	for id, modes := range noted {
		for _, mode := range modes {
			m, ok := core.ParsePermissionMode(mode)
			if !ok || m == "" {
				m = core.PermManual // of a later version
			}
			if was, ok := out[id]; ok {
				m = core.NarrowPermissionMode(m, was)
			}
			out[id] = m
		}
	}
	return out, err
}

func (n modeNotes) sessions() ([]string, error) {
	noted, err := n.files.read()
	ids := make([]string, 0, len(noted))
	for id := range noted {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, err
}

func (n modeNotes) keep(id string, m core.PermissionMode) error { return n.files.keep(id, string(m)) }

func (n modeNotes) drop(id string) { n.files.drop(id) }
