package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/workflow/script"
)

// keptAnswers are the answers that a workflow's script got, in their order, for
// a run that goes on from this one: in memory for the person's p, and in a
// file for a call of the tool, also after a restart of the daemon.
type keptAnswers struct {
	mu   sync.Mutex
	list []script.Answer
	file *os.File
	size int
}

// maxKept bounds what a run keeps, in bytes; agents whose answers are beyond
// it work again.
const maxKept = 64 << 20

const (
	runPrefix   = "wf_"
	scriptFile  = "script.js"
	answersFile = "answers.jsonl"
)

// keepIn writes the script and the answers to a folder of the run. Without
// one they are kept in memory only.
func (k *keptAnswers) keepIn(dir, source string) (scriptPath string) {
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, scriptFile)
	err := os.MkdirAll(dir, 0o700)
	if err == nil {
		err = os.WriteFile(path, []byte(source), 0o600)
	}
	if err == nil {
		k.file, err = os.OpenFile(filepath.Join(dir, answersFile), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	}
	if err != nil {
		slog.Warn("keep the answers of a workflow", "err", err)
		return ""
	}
	return path
}

func (k *keptAnswers) add(a script.Answer) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.size += len(a.Value); k.size > maxKept {
		return
	}
	k.list = append(k.list, a)
	if k.file == nil {
		return
	}
	line, err := json.Marshal(a)
	if err == nil {
		_, err = k.file.Write(append(line, '\n'))
	}
	if err != nil {
		slog.Warn("keep an answer of a workflow", "err", err)
		k.closeLocked()
	}
}

func (k *keptAnswers) closeLocked() {
	if k.file != nil {
		_ = k.file.Close()
		k.file = nil
	}
}

func (k *keptAnswers) close() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.closeLocked()
}

func (k *keptAnswers) all() []script.Answer {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.list[:len(k.list):len(k.list)]
}

var errNothingToResume = errors.New("nothing to resume: this conversation has no saved results of that run; start the workflow over as a new run")

// answersOf reads what the run id of a conversation kept.
func answersOf(outputs, id string) ([]script.Answer, error) {
	if outputs == "" || !strings.HasPrefix(id, runPrefix) || strings.ContainsAny(id, `/\.:`) {
		return nil, errNothingToResume
	}
	f, err := os.Open(filepath.Join(outputs, id, answersFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errNothingToResume
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 2*maxKept))
	if err != nil {
		return nil, err
	}
	var out []script.Answer
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		var a script.Answer
		if json.Unmarshal(line, &a) != nil || a.ID <= 0 || len(a.Value) == 0 {
			break // the last line of a daemon that was killed
		}
		out = append(out, a)
	}
	return out, nil
}

// maxTries is how often an agent works on the same prompt when the person
// starts it again. An agent whose model falls silent needs none: the provider's
// watchdog repeats the request.
const maxTries = 6

// errAgain ends an attempt of an agent that is to begin again.
var errAgain = errors.New("the user started it again")

// PausedError ends a run that is to go on later.
type PausedError struct{}

func (PausedError) Error() string { return "it was paused; p in /workflows resumes it" }
