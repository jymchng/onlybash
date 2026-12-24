// Package teamtask is the task list a lead session and its agents share
// (agent teams, card #416). The daemon holds a list in memory and writes it to
// one file before a change is answered. Each list has a lock of its own, so
// two agents that claim a task meet there and teams do not wait for each other.
package teamtask

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// The states of a task.
const (
	Pending    = "pending"
	InProgress = "in_progress"
	Completed  = "completed"
	Deleted    = "deleted" // only in a Change
)

// Task is one item of a list.
type Task struct {
	ID          string   `json:"id"`
	Subject     string   `json:"subject"`
	Description string   `json:"description,omitempty"`
	Status      string   `json:"status"`
	Owner       string   `json:"owner,omitempty"`
	BlockedBy   []string `json:"blocked_by,omitempty"`
}

// Change is what an agent wants to change of a task; empty fields stay.
type Change struct {
	Subject, Description, Status string
	Owner                        *string // "" takes the owner away
	Block, Unblock               []string
}

// Lead is the name of the session that has the team.
const Lead = "lead"

// Lists are the lists of this daemon, by the lead's session.
type Lists struct {
	dir   string
	mu    sync.Mutex
	lists map[string]*List
}

// New returns the lists kept under dir.
func New(dir string) *Lists { return &Lists{dir: dir, lists: map[string]*List{}} }

// Of returns the list of a lead's session. It is read from disk when it is
// first used.
func (l *Lists) Of(session string) *List {
	l.mu.Lock()
	defer l.mu.Unlock()
	list := l.lists[session]
	if list == nil {
		list = &List{path: filepath.Join(l.dir, filepath.Base(session), "tasks.json")}
		l.lists[session] = list
	}
	return list
}

// Drop forgets a list that nobody uses; its file stays.
func (l *Lists) Drop(session string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.lists, session)
}

// List is one team's tasks.
type List struct {
	path string
	mu   sync.Mutex
	read bool
	kept
}

// kept is a list's file.
type kept struct {
	Last  int    `json:"last"` // the newest number given; none is used twice
	Tasks []Task `json:"tasks"`
}

// load reads the file once. One that cannot be read is an error each time, so
// that a new list never takes its place.
func (l *List) load() error {
	if l.read {
		return nil
	}
	data, err := os.ReadFile(l.path)
	if err == nil {
		err = json.Unmarshal(data, &l.kept)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		l.kept = kept{}
		return errs.Errorf("read the task list: %w", err)
	}
	l.read = true
	return nil
}

// All returns the tasks in the order they were made.
func (l *List) All() ([]Task, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.load(); err != nil {
		return nil, err
	}
	return l.copy(), nil
}

func (l *List) copy() []Task {
	out := slices.Clone(l.Tasks)
	for i := range out {
		out[i].BlockedBy = slices.Clone(out[i].BlockedBy)
	}
	return out
}

// Create adds a pending task.
func (l *List) Create(subject, description string, blockedBy []string) (Task, error) {
	var made Task
	err := l.edit(func(k *kept) error {
		if strings.TrimSpace(subject) == "" {
			return errors.New("subject is required")
		}
		k.Last++
		made = Task{ID: strconv.Itoa(k.Last), Subject: subject, Description: description, Status: Pending}
		k.Tasks = append(k.Tasks, made)
		t := &k.Tasks[len(k.Tasks)-1]
		err := k.block(t, blockedBy)
		made = *t
		return err
	})
	return made, err
}

// Update changes a task for the agent called by. Setting a task in progress
// claims it: without an owner it becomes by's, and one that another agent
// has, or that waits for an open task, is refused. The lead may do both.
func (l *List) Update(id, by string, c Change) (Task, error) {
	var now Task
	err := l.edit(func(k *kept) error {
		t := k.find(id)
		if t == nil {
			return errs.Errorf("there is no task %q", id)
		}
		if t.Owner != "" && t.Owner != by && by != Lead {
			return errs.Errorf("task %s belongs to %s (%s); take another one or write to %s", id, t.Owner, t.Status, t.Owner)
		}
		if c.Subject != "" {
			t.Subject = c.Subject
		}
		if c.Description != "" {
			t.Description = c.Description
		}
		if c.Owner != nil {
			t.Owner = *c.Owner
		}
		for _, b := range c.Unblock {
			t.unblock(b)
		}
		if err := k.block(t, c.Block); err != nil {
			return err
		}
		switch c.Status {
		case "":
		case InProgress:
			if open := k.open(*t); len(open) != 0 && by != Lead {
				return errs.Errorf("task %s waits for %s", id, strings.Join(open, ", "))
			}
			if t.Status == InProgress && t.Owner != by && by == Lead && c.Owner == nil {
				return errs.Errorf("task %s is in progress with %s; name another owner to move it", id, t.Owner)
			}
			if t.Owner == "" {
				t.Owner = by
			}
			t.Status = InProgress
		case Pending, Completed:
			t.Status = c.Status
		case Deleted:
			now = *t
			now.Status = Deleted
			left := k.Tasks[:0]
			for i := range k.Tasks {
				if k.Tasks[i].ID != id {
					k.Tasks[i].unblock(id)
					left = append(left, k.Tasks[i])
				}
			}
			k.Tasks = left
			return nil
		default:
			return errors.New("status must be pending, in_progress, completed or deleted")
		}
		now = *t
		return nil
	})
	return now, err
}

// Release gives back what an agent that is gone had not finished, and reports
// whether there was any.
func (l *List) Release(owner string) (bool, error) {
	nothing := errors.New("nothing to give back")
	err := l.edit(func(k *kept) error {
		none := nothing
		for i := range k.Tasks {
			if t := &k.Tasks[i]; t.Owner == owner && t.Status != Completed {
				t.Owner, t.Status, none = "", Pending, nil
			}
		}
		return none
	})
	if err == nothing {
		return false, nil
	}
	return err == nil, err
}

// edit runs do on a copy, which takes the list's place once it is on disk: a
// change that is refused or cannot be written changes nothing.
func (l *List) edit(do func(*kept) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.load(); err != nil {
		return err
	}
	next := kept{Last: l.Last, Tasks: l.copy()}
	if err := do(&next); err != nil {
		return err
	}
	if err := next.write(l.path); err != nil {
		return errs.Errorf("save the task list: %w", err)
	}
	l.kept = next
	return nil
}

func (k *kept) write(path string) error {
	data, err := json.Marshal(k)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return disk.Replace(path, data, 0o600)
}

func (k *kept) find(id string) *Task {
	for i := range k.Tasks {
		if k.Tasks[i].ID == id {
			return &k.Tasks[i]
		}
	}
	return nil
}

// Get returns one task.
func (l *List) Get(id string) (Task, error) {
	tasks, err := l.All()
	k := kept{Tasks: tasks}
	if t := k.find(id); t != nil {
		return *t, nil
	}
	if err == nil {
		err = errs.Errorf("there is no task %q", id)
	}
	return Task{}, err
}

// Waiting leaves in each BlockedBy only what is not finished.
func Waiting(tasks []Task) []Task {
	k := kept{Tasks: slices.Clone(tasks)}
	for i := range tasks {
		tasks[i].BlockedBy = k.open(tasks[i])
	}
	return tasks
}

func (k *kept) open(t Task) []string {
	var out []string
	for _, id := range t.BlockedBy {
		if b := k.find(id); b != nil && b.Status != Completed {
			out = append(out, id)
		}
	}
	return out
}

func (t *Task) unblock(id string) {
	if i := slices.Index(t.BlockedBy, id); i >= 0 {
		t.BlockedBy = append(t.BlockedBy[:i], t.BlockedBy[i+1:]...)
	}
}

// block makes t wait for the tasks ids. A circle would never end.
func (k *kept) block(t *Task, ids []string) error {
	for _, id := range ids {
		b := k.find(id)
		if b == nil {
			return errs.Errorf("there is no task %q to wait for", id)
		}
		if k.waits(b, t.ID, map[string]bool{}) {
			return errs.Errorf("task %s cannot wait for %s, which waits for it", t.ID, id)
		}
		if !slices.Contains(t.BlockedBy, id) {
			t.BlockedBy = append(t.BlockedBy, id)
		}
	}
	return nil
}

// waits reports whether t is, or waits for, the task id.
func (k *kept) waits(t *Task, id string, seen map[string]bool) bool {
	if t.ID == id {
		return true
	}
	if seen[t.ID] {
		return false
	}
	seen[t.ID] = true
	for _, b := range t.BlockedBy {
		if x := k.find(b); x != nil && k.waits(x, id, seen) {
			return true
		}
	}
	return false
}
