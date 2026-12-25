package script

import "encoding/json"

// EngineArg is the first argument that makes a program the engine: it runs one
// script that it reads from its input.
const EngineArg = "__workflow-engine"

// What the engine's process ends with when it gives up by itself.
// Unconfined begins the line on stderr of an engine that could not give up
// its rights.
const Unconfined = "unconfined:"

const (
	ExitMemory = 77
	ExitBroken = 78 // a message it could not read, or a panic
)

// Limits of one run. The engine keeps them, with an error the script can see;
// this side checks them again and ends an engine that did not.
const (
	MaxAgents = 1000    // agent() calls of a run
	MaxItems  = 4096    // items of one parallel() or pipeline()
	MaxNotes  = 1000    // log() and phase() calls each; more are dropped
	MaxNote   = 4 << 10 // bytes of one of them
	MaxPrompt = 1 << 20 // bytes
	MaxOption = 256 << 10
	MaxResult = 8 << 20 // bytes of what a script returns, or an agent
)

// maxLine is longer than any allowed message.
const maxLine = 2 * MaxResult

// Order is a message to the engine: first the script, then for each agent
// what became of it.
type Order struct {
	Script string          `json:"script,omitempty"`
	Args   json.RawMessage `json:"args,omitempty"`
	// Memory is how much the engine may use, in bytes.
	Memory int64 `json:"memory,omitempty"`

	ID    int             `json:"id,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
	Error string          `json:"error,omitempty"`
}

// Kinds of Report.
const (
	KindAgent = "agent" // agent() was called: ID, Prompt, Options, Phase
	KindPhase = "phase" // phase(): Text
	KindLog   = "log"   // log(): Text
	KindIdle  = "idle"  // nothing to compute until a result comes; Seen
	KindDone  = "done"  // the script returned Value
	KindError = "error" // the script failed: Text
)

// Report is a message from the engine.
type Report struct {
	Kind    string          `json:"kind"`
	ID      int             `json:"id,omitempty"`
	Prompt  string          `json:"prompt,omitempty"`
	Options json.RawMessage `json:"options,omitempty"`
	Phase   string          `json:"phase,omitempty"`
	Text    string          `json:"text,omitempty"`
	Value   json.RawMessage `json:"value,omitempty"`
	// Seen is how many results had arrived when the engine became idle: one
	// that is still on its way sets it to work again.
	Seen int `json:"seen,omitempty"`
}
