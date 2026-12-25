package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// Workspace is the per-session file layout. Everything the model may touch
// lives below it:
//
//	<root>/<sessionID>/workspace   scratch files, code, outputs
//	<root>/<sessionID>/artifact    durable artifacts referenced by URI
//	<root>/<sessionID>/memory      transcript and other working memory
type Workspace struct {
	Root      string
	SessionID string
	// Workspace is the sandboxed scratch directory.
	Workspace string
	// Artifact is the directory for artifact:// references.
	Artifact string
	// Memory is the directory for model-editable working memory.
	Memory string
	// todos caches the checklist the todo_write tool last saved, so the
	// system prompt does not read todo.json from disk on every turn.
	todosMu     sync.Mutex
	todos       []TodoItem
	todosLoaded bool
}

// Todos returns the run's todo list, loaded from memory/todo.json once.
func (w *Workspace) Todos() []TodoItem {
	w.todosMu.Lock()
	defer w.todosMu.Unlock()
	if !w.todosLoaded {
		w.todos = loadTodos(todoPath(w))
		w.todosLoaded = true
	}
	return cloneTodos(w.todos)
}

// SetTodos replaces the cached list after todo_write saved it.
func (w *Workspace) SetTodos(todos []TodoItem) {
	w.todosMu.Lock()
	defer w.todosMu.Unlock()
	w.todos = cloneTodos(todos)
	w.todosLoaded = true
}

func cloneTodos(in []TodoItem) []TodoItem {
	if in == nil {
		return nil
	}
	out := make([]TodoItem, len(in))
	copy(out, in)
	return out
}

// NewWorkspace creates the session directory tree and returns its layout.
func NewWorkspace(root, sessionID string) (*Workspace, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("runtime: workspace root is required")
	}
	if strings.TrimSpace(sessionID) == "" {
		return nil, errors.New("runtime: session id is required")
	}
	if !safeSegment(sessionID) {
		return nil, errs.Errorf("runtime: unsafe session id %q", sessionID)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, errs.Errorf("runtime: resolve workspace root: %w", err)
	}
	base := filepath.Join(absRoot, sessionID)
	w := &Workspace{
		Root:      absRoot,
		SessionID: sessionID,
		Workspace: filepath.Join(base, "workspace"),
		Artifact:  filepath.Join(base, "artifact"),
		Memory:    filepath.Join(base, "memory"),
	}
	for _, dir := range []string{w.Workspace, w.Artifact, w.Memory} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, errs.Errorf("runtime: create %s: %w", dir, err)
		}
	}
	return w, nil
}

// Base returns <root>/<sessionID>.
func (w *Workspace) Base() string { return filepath.Join(w.Root, w.SessionID) }

// TranscriptPath returns the canonical transcript location in memory/.
func (w *Workspace) TranscriptPath() string { return filepath.Join(w.Memory, "transcript.json") }

// Resolve returns the workspace-relative path for rel and rejects escapes
// (absolute paths, "..", symlinked parents). It is the runtime's own guard;
// the executor applies the same rule independently.
func (w *Workspace) Resolve(rel string) (string, error) {
	return resolveInside(w.Workspace, rel)
}

// WriteArtifact writes data to artifact/<name> and returns the artifact://
// reference and the sha256 checksum of the bytes written.
func (w *Workspace) WriteArtifact(name string, data []byte) (ref, checksum string, err error) {
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("artifact-%d", time.Now().UTC().UnixNano())
	}
	clean := filepath.Clean(name)
	if !safeSegment(clean) || clean == "." {
		return "", "", errs.Errorf("runtime: unsafe artifact name %q", name)
	}
	if err := os.MkdirAll(w.Artifact, 0o755); err != nil {
		return "", "", errs.Errorf("runtime: create artifact dir: %w", err)
	}
	target := filepath.Join(w.Artifact, clean)
	tmp, err := os.CreateTemp(w.Artifact, ".artifact-*.tmp")
	if err != nil {
		return "", "", errs.Errorf("runtime: create artifact: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", "", errs.Errorf("runtime: write artifact: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", "", errs.Errorf("runtime: sync artifact: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", "", errs.Errorf("runtime: close artifact: %w", err)
	}
	if err := disk.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return "", "", errs.Errorf("runtime: rename artifact: %w", err)
	}
	sum := sha256.Sum256(data)
	checksum = "sha256:" + hex.EncodeToString(sum[:])
	return "artifact://" + w.SessionID + "/" + clean, checksum, nil
}

// safeSegment reports whether name is a single path segment safe to join.
func safeSegment(name string) bool {
	return name != "" && name != "." && name != ".." &&
		!strings.ContainsAny(name, `/\`) && !strings.ContainsRune(name, 0)
}

// resolveInside joins rel onto root and verifies the result stays inside root,
// following symlinks of the longest existing prefix.
func resolveInside(root, rel string) (string, error) {
	if sandbox.Rooted(rel) {
		return "", errs.Errorf("path %q must be relative to the workspace", rel)
	}
	joined := filepath.Join(root, rel)
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absJoined, err := filepath.Abs(joined)
	if err != nil {
		return "", err
	}
	if !within(absRoot, absJoined) {
		return "", errs.Errorf("path %q escapes the workspace", rel)
	}
	// Walk up to the nearest existing ancestor and confirm its real path is
	// still inside the real root, so symlinks cannot smuggle writes outside.
	existing := absJoined
	for {
		if _, statErr := os.Lstat(existing); statErr == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		realRoot = absRoot
	}
	realExisting, err := filepath.EvalSymlinks(existing)
	if err != nil {
		realExisting = existing
	}
	if !within(realRoot, realExisting) {
		return "", errs.Errorf("path %q escapes the workspace via symlink", rel)
	}
	return absJoined, nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
