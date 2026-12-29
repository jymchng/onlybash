package store

import (
	"bytes"
	"container/list"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"runtime"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// The prompts and answers of finished tasks were most of what a daemon that runs
// for weeks held (card #530). Once the state file has a journal, such a task stays
// in memory without them: they are in the state file or its journal, where a save
// just wrote the record, and are read there when somebody asks for the task. The
// ones used last are kept as well, up to keptTexts.
//
// The files are as they were: a state file still has all of every record.

// keptTexts is how many bytes of these texts stay in memory.
var keptTexts = 16 << 20

// smallText is what is not worth reading a file for.
const smallText = 256

// recordPlace is where the JSON of a record begins and how long it is.
type recordPlace struct {
	at      int64
	size    int
	journal bool // in the journal, not in the state file
}

// awayTask is a finished task whose texts are not in memory.
type awayTask struct {
	short *core.Task // what Memory.tasks has: all but the texts
	place recordPlace
}

type taskText struct{ input, result, err string }

func textOf(t *core.Task) taskText { return taskText{t.Input, t.Result, t.Error} }

func (x taskText) size() int { return len(x.input) + len(x.result) + len(x.err) }

func (x taskText) into(t *core.Task) *core.Task {
	t.Input, t.Result, t.Error = x.input, x.result, x.err
	return t
}

// taskTexts knows where the texts are.
type taskTexts struct {
	// files is held by a reader from before it looks up a place until it has read
	// there, and by a save while other files take the place of these. It is taken
	// before Memory.mu.
	files sync.RWMutex
	open  [2]*os.File // the state file and its journal; guarded by openMu
	names [2]string

	openMu sync.Mutex
	users  int                 // of the open files; guarded by openMu
	away   map[string]awayTask // by id; guarded by Memory.mu

	keptMu sync.Mutex
	kept   map[string]*list.Element
	order  list.List // of keptText, the last used first
	bytes  int
}

type keptText struct {
	short *core.Task
	text  taskText
}

func which(journal bool) int {
	if journal {
		return 1
	}
	return 0
}

// staysOpen: the files stay open, so that what a person removes can still be read,
// and the next whole save writes it again. On Windows nobody could replace or
// remove a file that is open, so there it is open only while something is read.
var staysOpen = runtime.GOOS != "windows"

// use keeps the files open for several reads, until its result is called.
func (x *taskTexts) use() func() {
	x.openMu.Lock()
	defer x.openMu.Unlock()
	x.users++
	return func() {
		x.openMu.Lock()
		defer x.openMu.Unlock()
		if x.users--; x.users == 0 && !staysOpen {
			x.shutLocked()
		}
	}
}

// file is for between use and the end of it.
func (x *taskTexts) file(journal bool) (*os.File, error) {
	x.openMu.Lock()
	defer x.openMu.Unlock()
	i := which(journal)
	if x.open[i] == nil {
		f, err := os.Open(x.names[i])
		if err != nil {
			return nil, err
		}
		x.open[i] = f
	}
	return x.open[i], nil
}

// shut closes both files, for others to take their names. Hold files.
func (x *taskTexts) shut() {
	x.openMu.Lock()
	defer x.openMu.Unlock()
	x.shutLocked()
}

func (x *taskTexts) shutLocked() {
	for i, f := range x.open {
		if f != nil {
			_ = f.Close()
			x.open[i] = nil
		}
	}
}

var errTextGone = errors.New("the state file does not have it any more")

// raw reads the record of a task that is away. Hold files, or Memory.save.
func (x *taskTexts) raw(a awayTask) (json.RawMessage, taskText, error) {
	defer x.use()()
	f, err := x.file(a.place.journal)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = errTextGone
		}
		return nil, taskText{}, err
	}
	raw := make([]byte, a.place.size)
	if n, err := f.ReadAt(raw, a.place.at); n < len(raw) {
		if fi, serr := f.Stat(); serr == nil && fi.Size() < a.place.at+int64(len(raw)) {
			err = errTextGone // cut off by somebody else
		}
		return nil, taskText{}, err
	}
	var t core.Task
	if json.Unmarshal(raw, &t) != nil || t.ID != a.short.ID || t.Version != a.short.Version {
		return nil, taskText{}, errTextGone
	}
	return raw, textOf(&t), nil
}

// text is what a task that is away says. Hold files.
func (x *taskTexts) text(a awayTask) (taskText, error) {
	x.keptMu.Lock()
	if e := x.kept[a.short.ID]; e != nil && e.Value.(keptText).short == a.short {
		x.order.MoveToFront(e)
		x.keptMu.Unlock()
		return e.Value.(keptText).text, nil
	}
	x.keptMu.Unlock()
	_, text, err := x.raw(a)
	if err != nil {
		return taskText{}, errs.Errorf("the prompt and the answer of task %s: %w", a.short.ID, err)
	}
	x.keep(a.short, text)
	return text, nil
}

// keep has the text in memory until others were used after it.
func (x *taskTexts) keep(short *core.Task, text taskText) {
	x.keptMu.Lock()
	defer x.keptMu.Unlock()
	x.dropKept(short.ID)
	if text.size() > keptTexts/4 {
		return // it would push out many others
	}
	if x.kept == nil {
		x.kept = map[string]*list.Element{}
	}
	x.kept[short.ID] = x.order.PushFront(keptText{short, text})
	x.bytes += text.size()
	for x.bytes > keptTexts {
		x.dropKept(x.order.Back().Value.(keptText).short.ID)
	}
}

// dropKept: hold keptMu.
func (x *taskTexts) dropKept(id string) {
	if e := x.kept[id]; e != nil {
		x.bytes -= e.Value.(keptText).text.size()
		x.order.Remove(e)
		delete(x.kept, id)
	}
}

// forget is for a task that has another record now, or is deleted. Hold Memory.mu.
func (x *taskTexts) forget(id string) {
	if _, ok := x.away[id]; !ok {
		return
	}
	delete(x.away, id)
	x.keptMu.Lock()
	x.dropKept(id)
	x.keptMu.Unlock()
}

// taskWithText is a copy of t, a record of the store, with its texts. a is what
// taskTexts.away had for it when t was read. Hold files.
func (m *Memory) taskWithText(t *core.Task, a awayTask) (*core.Task, error) {
	c := cloneTask(t)
	if a.short != t {
		return c, nil
	}
	text, err := m.texts.text(a)
	if errors.Is(err, errTextGone) {
		// The rest of the task is known; the conversation has its texts too.
		slog.Error("a finished task without its texts", "task_id", t.ID, "err", err)
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	return text.into(c), nil
}

// tasksWithText is taskWithText for a list, whose records it replaces. Hold files.
func (m *Memory) tasksWithText(tasks []*core.Task) ([]*core.Task, error) {
	m.mu.RLock()
	away := make([]awayTask, len(tasks))
	for i, t := range tasks {
		if now := m.tasks[t.ID]; now != nil && now != t && textOf(t).size() == 0 {
			t, tasks[i] = now, now // it got another record since the list was made
		}
		away[i] = m.texts.away[t.ID]
	}
	m.mu.RUnlock()
	defer m.texts.use()()
	for i, t := range tasks {
		c, err := m.taskWithText(t, away[i])
		if err != nil {
			return nil, err
		}
		tasks[i] = c
	}
	return tasks, nil
}

// savedTask is a record that a save wrote, and where.
type savedTask struct {
	task  *core.Task
	place recordPlace
}

// placesAre notes where the new state file has the tasks that are away already.
// Hold files.
func (m *Memory) placesAre(wrote []savedTask) {
	x := &m.texts
	x.names = [2]string{m.path, journalPath(m.path)}
	if staysOpen {
		_, _ = x.file(false) // now, while nobody can have removed it
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range wrote {
		if a := x.away[s.task.ID]; a.short == s.task {
			a.place = s.place
			x.away[s.task.ID] = a
		}
	}
}

// putAway takes the texts of the finished tasks among saved out of memory, now
// that the files have them. Hold save.
func (m *Memory) putAway(saved []savedTask) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x := &m.texts
	if x.away == nil {
		x.away = map[string]awayTask{}
	}
	for _, s := range saved {
		t := s.task
		if m.tasks[t.ID] != t {
			continue // it has changed since: the next save writes it
		}
		if _, ok := x.away[t.ID]; ok {
			continue
		}
		text := textOf(t)
		if !t.State.Terminal() || text.size() < smallText {
			continue
		}
		short := *t // records are replaced, never changed in place
		taskText{}.into(&short)
		m.tasks[t.ID] = &short
		x.away[t.ID] = awayTask{&short, s.place}
		x.keep(&short, text)
		if key := (encKey{'t', t.ID}); m.encodeCache[key].rec == any(t) {
			m.encodeCache[key] = encoded{rec: &short}
		}
	}
}

// placesIn finds the records of tasks, in their order, in a line of the journal
// that begins at at.
func placesIn(line []byte, at int64, tasks []savedTask, raws []json.RawMessage) []savedTask {
	if len(tasks) == 0 || len(tasks) != len(raws) {
		return nil
	}
	name := []byte(`"tasks":[`)
	// A quote inside a text is escaped, so this is the list itself.
	i := bytes.Index(line, append(name, raws[0]...))
	if i < 0 {
		return nil
	}
	i += len(name)
	for n, raw := range raws {
		if !bytes.HasPrefix(line[i:], raw) {
			return tasks[:n]
		}
		tasks[n].place = recordPlace{at: at + int64(i), size: len(raw), journal: true}
		i += len(raw) + 1 // the comma
	}
	return tasks
}
