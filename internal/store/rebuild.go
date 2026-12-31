package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// A damaged state file does not cost the list of conversations (card #493): what
// can be read of it and of its journal is taken, then what only the last good copy
// has. The folders of the conversations have the rest; internal/server reads them.

// goodPath is the last good copy of the state file at path: another name of that
// file, made when it was read or just written, so that it costs no writing and,
// while it is the newest one, no room.
func goodPath(path string) string { return path + ".last" }

// goodEvery is how old the copy may get while the daemon runs.
const goodEvery = time.Hour

// keepGood gives the state file, which is whole, its second name. force: the copy
// has something that a person deleted, so it goes even when there is no new one.
func (m *Memory) keepGood(force bool) {
	good := goodPath(m.path)
	if !force && time.Since(m.goodAt) < goodEvery {
		return
	}
	err := linkSynced(m.path, good)
	if err != nil && force {
		err = disk.Remove(good)
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	}
	if err == nil {
		m.goodAt = time.Now()
	}
}

// linkSynced makes to another name of the file at from, once it is on the disk.
func linkSynced(from, to string) error {
	if a, err := os.Stat(from); err == nil {
		if b, err := os.Stat(to); err == nil && os.SameFile(a, b) {
			return nil
		}
	}
	if f, err := os.OpenFile(from, os.O_RDWR, 0); err == nil {
		err = errors.Join(f.Sync(), f.Close())
		if err != nil {
			return err
		}
	}
	tmp := to + ".tmp"
	_ = os.Remove(tmp) // of a daemon that was killed here
	if err := os.Link(from, tmp); err != nil {
		return err
	}
	if err := disk.Rename(tmp, to); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Rebuilt says what became of a damaged list of conversations.
type Rebuilt struct {
	At time.Time `json:"at"`
	// Kept is where the damaged file is now.
	Kept string `json:"kept"`
	// Conversations are all in the new list; Folders those of them that only
	// their folder told of, and Nowhere those whose project is not known.
	Conversations int `json:"conversations"`
	Folders       int `json:"folders"`
	Nowhere       int `json:"nowhere"`
	// Schedules came back paused; NoSchedules: those could not be read.
	Schedules   int  `json:"schedules"`
	NoSchedules bool `json:"no_schedules,omitempty"`
	Told        bool `json:"told,omitempty"`
}

// RebuildMemoryFile is OpenMemoryFileWithSessionLogs for a state file that is
// ErrDamaged. Nothing at path has changed when it returns: the first Save, which
// the caller makes once it has added what it knows, replaces the file. Until then
// a kill leaves the damaged file, which another start rebuilds again.
func RebuildMemoryFile(path, sessionsRoot string, deltaBytes int) (*Memory, *Rebuilt, error) {
	data, err := disk.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	journal, err := disk.ReadFile(journalPath(path))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err // not damaged: it cannot be read
	}
	snap, found := salvageState(data)
	_, rootErr := os.Stat(sessionsRoot)
	folder := func(id string) bool { // without any folder at all, as on a disk that is not there, nothing was deleted
		_, err := os.Stat(filepath.Join(sessionsRoot, id))
		return err == nil || rootErr != nil
	}
	left := salvageJournal(snap, data, journal, folder)

	var last memorySnapshot
	good, _ := disk.ReadFile(goodPath(path))
	if json.Unmarshal(good, &last) == nil && (last.Version == snapshotVersion || last.Version == journaledVersion) {
		found = true // the schedules, as they were
		snap.fill(&last, folder)
	}
	out := &Rebuilt{At: core.Now(), NoSchedules: !found && len(snap.Schedules) == 0}
	snap.careful(out)

	if out.Kept, err = keepDamaged(path); err != nil {
		return nil, nil, errs.Errorf("the damaged list of conversations, %s, cannot be kept under another name, so nothing was changed: %w", path, disk.Explain(err))
	}
	m := NewMemory()
	m.path = path
	m.journal.left = left
	m.restore(snap)
	m.saved = "" // to be written
	m.logs = NewSessionLogs(sessionsRoot, deltaBytes)
	if err := m.hydrateSessionLogs(true); err != nil {
		return nil, nil, err
	}
	err = m.openSpending()
	return m, out, err
}

// keepDamaged gives the damaged file and its journal a second name.
func keepDamaged(path string) (string, error) {
	aside := path + ".bad-" + time.Now().UTC().Format("20060102T150405")
	now, err := os.Stat(path)
	for _, p := range KeptDamaged(path) {
		if fi, err2 := os.Stat(p); err == nil && err2 == nil && os.SameFile(now, fi) {
			aside = p // a start before this one was cut short
		}
	}
	for from, to := range map[string]string{path: aside, journalPath(path): journalPath(aside)} {
		if _, err := os.Stat(from); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := linkSynced(from, to); err == nil {
			continue
		}
		b, err := disk.ReadFile(from) // a file system without links
		if err == nil {
			err = disk.Replace(to, b, 0o600)
		}
		if err != nil {
			return "", err
		}
	}
	return aside, nil
}

// salvageState reads the records of a damaged state file that are whole.
// schedules reports that it could be read as far as those.
func salvageState(data []byte) (s *memorySnapshot, schedules bool) {
	s = &memorySnapshot{EventSeq: map[string]int64{}}
	s.Agents = salvageList(data, "agents", `{"id":"`, func(r *core.Agent) bool { return strings.HasPrefix(r.ID, core.PrefixAgent) })
	s.Sessions = salvageList(data, "sessions", `{"session_id":"`, func(r *core.Session) bool { return r.ID != "" })
	s.Tasks = salvageList(data, "tasks", `{"task_id":"`, func(r *core.Task) bool { return r.ID != "" })
	s.Artifacts = salvageList(data, "artifacts", `{`, func(r *core.Artifact) bool { return r.ID != "" })
	s.Checkpoints = salvageList(data, "checkpoints", `{`, func(r *core.Checkpoint) bool { return r.ID != "" })
	s.WorkflowRuns = salvageList(data, "workflow_runs", `{"workflow_run_id":"`, func(r *core.WorkflowRun) bool { return r.ID != "" })
	s.Schedules = salvageList(data, "schedules", `{"id":"`, func(r *core.Schedule) bool { return r.ID != "" })
	if i := bytes.Index(data, []byte(`,"event_seq":{`)); i >= 0 {
		_ = json.NewDecoder(bytes.NewReader(data[i+len(`,"event_seq":`):])).Decode(&s.EventSeq)
	}
	return s, bytes.HasSuffix(bytes.TrimSpace(data), []byte("]}"))
}

// stateLists are the names of the lists in a state file, in their order.
var stateLists = []string{"agents", "sessions", "tasks", "events", "event_seq", "artifacts", "checkpoints", "workflow_runs", "schedules"}

// salvageList reads the elements of one list, each of which begins with open.
// Behind one that is broken it goes on with the next. Inside a text of the file
// every quotation mark has a backslash, so nothing there looks like the name of a
// list.
func salvageList[T any](data []byte, name, open string, ok func(*T) bool) (out []*T) {
	i := bytes.Index(data, []byte(`,"`+name+`":[`))
	if i < 0 {
		return nil
	}
	data = data[i+len(name)+5:]
	for _, next := range stateLists[slices.Index(stateLists, name)+1:] {
		if end := bytes.Index(data, []byte(`],"`+next+`":`)); end >= 0 {
			data = data[:end]
			break
		}
	}
	for len(data) > 0 {
		var r T
		dec := json.NewDecoder(bytes.NewReader(data))
		if data[0] == '{' && dec.Decode(&r) == nil {
			if ok(&r) {
				out = append(out, &r)
			}
			if data = data[dec.InputOffset():]; len(data) > 0 && data[0] == ',' {
				data = data[1:]
				continue
			}
		}
		at := bytes.Index(data, []byte(","+open))
		if at < 0 {
			break
		}
		data = data[at+1:]
	}
	return out
}

// salvageJournal adds what the readable lines of the journal say, and returns the
// base of the journal, as in JSON, "" when it is not known.
func salvageJournal(s *memorySnapshot, state, data []byte, folder func(id string) bool) (base string) {
	head, rest, _ := bytes.Cut(data, []byte{'\n'})
	var h journalHead
	if json.Unmarshal(head, &h) == nil && h.Version == journalFormat && !h.Base.IsZero() {
		b, _ := json.Marshal(h.Base)
		base = string(b)
	}
	var lines []journalLine
	for line := range bytes.SplitSeq(rest, []byte{'\n'}) {
		var l journalLine
		if len(line) > 0 && json.Unmarshal(line, &l) == nil {
			lines = append(lines, l)
		}
	}
	switch {
	case base != "" && base == stamp(state, "saved_at"):
		s.replay(lines)
	case base != "" && base == stamp(state, "folded"): // the file has it all
	default: // of another file, or nobody knows
		old := &memorySnapshot{EventSeq: map[string]int64{}}
		old.replay(lines)
		s.fill(old, folder)
	}
	return base
}

// stamp is a time at the head of a state file, as in JSON, or "".
func stamp(state []byte, name string) string {
	head := state[:min(len(state), 200)]
	_, v, _ := bytes.Cut(head, []byte(`"`+name+`":"`))
	v, _, ok := bytes.Cut(v, []byte{'"'})
	if !ok {
		return ""
	}
	return `"` + string(v) + `"`
}

// fill takes from an older list what s does not have. A conversation without its
// folder was deleted since, unless it is on another host.
func (s *memorySnapshot) fill(old *memorySnapshot, folder func(id string) bool) {
	s.Agents = filled(s.Agents, old.Agents, func(r *core.Agent) string { return r.ID }, nil)
	s.Sessions = filled(s.Sessions, old.Sessions, func(r *core.Session) string { return r.ID }, func(r *core.Session) bool { return r.Remote != nil || folder(r.ID) })
	here := map[string]bool{"": true}
	for _, x := range s.Sessions {
		here[x.ID] = true
	}
	s.Tasks = filled(s.Tasks, old.Tasks, func(r *core.Task) string { return r.ID }, func(r *core.Task) bool { return here[r.SessionID] || folder(r.SessionID) })
	tasks := map[string]bool{"": true}
	for _, t := range s.Tasks {
		tasks[t.ID] = true
	}
	s.Artifacts = filled(s.Artifacts, old.Artifacts, func(r *core.Artifact) string { return r.ID }, func(r *core.Artifact) bool { return tasks[r.TaskID] })
	s.Checkpoints = filled(s.Checkpoints, old.Checkpoints, func(r *core.Checkpoint) string { return r.ID }, func(r *core.Checkpoint) bool { return tasks[r.TaskID] })
	s.WorkflowRuns = filled(s.WorkflowRuns, old.WorkflowRuns, func(r *core.WorkflowRun) string { return r.ID }, func(r *core.WorkflowRun) bool { return here[r.SessionID] })
	s.Schedules = filled(s.Schedules, old.Schedules, func(r *core.Schedule) string { return r.ID }, nil)
	for id, n := range old.EventSeq {
		s.EventSeq[id] = max(n, s.EventSeq[id])
	}
}

func filled[T any](have, old []*T, id func(*T) string, keep func(*T) bool) []*T {
	known := make(map[string]bool, len(have))
	for _, r := range have {
		known[id(r)] = true
	}
	for _, r := range old {
		if !known[id(r)] && (keep == nil || keep(r)) {
			have = append(have, r)
		}
	}
	return have
}

// rebuiltReason is why something waits for the person after a rebuild.
const rebuiltReason = "the list of conversations was damaged and rebuilt: look whether this is right, then resume it"

// careful makes sure that nothing in a list that may not be the newest one does
// more by itself than the person last allowed.
func (s *memorySnapshot) careful(out *Rebuilt) {
	now := core.Now()
	for _, x := range s.Sessions {
		CarefulMode(x)
	}
	for _, r := range s.WorkflowRuns {
		if next, err := r.State.TransitionTo(core.WorkflowPaused); err == nil && !r.State.Terminal() {
			r.State, r.PauseReason = next, "error"
			r.Version++
		} else if r.State == core.WorkflowPaused && r.PauseReason == "daemon_stopped" {
			r.PauseReason = "error"
			r.Version++
		}
	}
	for _, p := range s.Schedules {
		if p.Status != core.ScheduleActive {
			continue
		}
		p.Status, p.StatusReason, p.NextAt, p.UpdatedAt = core.SchedulePaused, rebuiltReason, nil, now
		p.Version++
		out.Schedules++
	}
}

// CarefulMode gives a session whose permission mode may not be the newest one a
// mode that asks.
func CarefulMode(x *core.Session) {
	switch x.PermissionMode {
	case core.PermManual, core.PermPlan, core.PermDontAsk:
		return // no looser than what is set now
	}
	x.PermissionMode, x.PermissionModeAt = core.PermManual, core.Now()
	x.Version++
}

// KeptDamaged are the damaged state files that were at path.
func KeptDamaged(path string) []string {
	all, _ := filepath.Glob(path + ".bad-*")
	return slices.DeleteFunc(all, func(p string) bool { return strings.HasSuffix(p, ".journal") })
}

const rebuiltName = "rebuilt.json"

// Write keeps what happened beside the state file, for who starts next.
func (r *Rebuilt) Write(dir string) {
	if b, err := json.MarshalIndent(r, "", "  "); err == nil {
		_ = disk.Replace(filepath.Join(dir, rebuiltName), append(b, '\n'), 0o600)
	}
}

// ReadRebuilt is the last rebuild of the list in dir, nil without one.
func ReadRebuilt(dir string) *Rebuilt {
	b, err := disk.ReadFile(filepath.Join(dir, rebuiltName))
	var r Rebuilt
	if err != nil || json.Unmarshal(b, &r) != nil {
		return nil
	}
	return &r
}

// String tells the person what came back and what did not.
func (r *Rebuilt) String() string {
	n := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprint(n, " ", many)
	}
	var b strings.Builder
	b.WriteString("The list of conversations was damaged and was rebuilt: " + n(r.Conversations, "conversation is", "conversations are") + " in it.")
	if r.Folders > 0 {
		b.WriteString(" " + n(r.Folders, "of them comes", "of them come") + " from the folders alone, without a name you gave or whether you archived it.")
	}
	if r.Nowhere > 0 {
		b.WriteString(" The project of " + n(r.Nowhere, "is", "are") + " not known: --resume finds them under all folders.")
	}
	b.WriteString(" Each asks before it acts until you choose another permission mode.")
	switch {
	case r.Schedules > 0:
		b.WriteString(" " + n(r.Schedules, "schedule is", "schedules are") + " paused: look at `onlybash schedule list`, then resume.")
	case r.NoSchedules:
		b.WriteString(" Schedules could not be read: if you had some, add them again.")
	}
	b.WriteString(" The damaged file is kept as " + r.Kept + ".")
	return b.String()
}
