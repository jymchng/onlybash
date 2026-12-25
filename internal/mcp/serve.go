package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"sync"
)

// Served is an MCP server on standard input and output, for other clients.
type Served struct {
	Name, Version string
	Tools         []Tool
	// Call runs a tool. Its ctx ends when the client cancels the call or is gone.
	Call func(ctx context.Context, tool string, args json.RawMessage) (text string, isError bool)
}

// served are the revisions a client may ask for; what is used of them here is
// the same in all.
var served = []string{"2024-11-05", "2025-03-26", "2025-06-18", ProtocolVersion}

const (
	noMethod  = -32601
	badParams = -32602
)

// Run answers until in ends or ctx does, and then stops the calls that run.
func (s *Served) Run(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	var calls sync.WaitGroup
	defer calls.Wait()
	defer cancel()
	var mu sync.Mutex
	running := map[string]context.CancelFunc{}
	reply := func(m message) {
		b, err := json.Marshal(m)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		_, _ = out.Write(append(b, '\n'))
	}
	lines, ended := make(chan []byte), make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 64<<10), maxMessage)
		for sc.Scan() {
			select {
			case lines <- bytes.Clone(sc.Bytes()):
			case <-ctx.Done():
				return
			}
		}
		ended <- sc.Err()
	}()
	for {
		var line []byte
		select {
		case <-ctx.Done():
			return nil
		case err := <-ended:
			return err
		case line = <-lines:
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		if m.Method == "notifications/cancelled" {
			var p struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			_ = json.Unmarshal(m.Params, &p)
			mu.Lock()
			if stop := running[string(p.RequestID)]; stop != nil {
				stop()
			}
			mu.Unlock()
			continue
		}
		if len(m.ID) == 0 || m.Method == "" {
			continue
		}
		if m.Method != "tools/call" {
			result, problem := s.answer(m.Method, m.Params)
			reply(message{JSONRPC: "2.0", ID: m.ID, Result: result, Error: problem})
			continue
		}
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(m.Params, &p) != nil || !slices.ContainsFunc(s.Tools, func(t Tool) bool { return t.Name == p.Name }) {
			reply(message{JSONRPC: "2.0", ID: m.ID, Error: &rpcError{Code: badParams, Message: "no such tool"}})
			continue
		}
		one, stop := context.WithCancel(ctx)
		id := string(m.ID)
		mu.Lock()
		running[id] = stop
		mu.Unlock()
		calls.Add(1)
		go func() {
			defer calls.Done()
			text, isError := s.Call(one, p.Name, p.Arguments)
			cancelled := one.Err() != nil
			stop()
			mu.Lock()
			delete(running, id)
			mu.Unlock()
			if !cancelled {
				b, _ := json.Marshal(CallResult{Content: []Content{{Type: "text", Text: text}}, IsError: isError})
				reply(message{JSONRPC: "2.0", ID: json.RawMessage(id), Result: b})
			}
		}()
	}
}

func (s *Served) answer(method string, params json.RawMessage) (json.RawMessage, *rpcError) {
	var result any
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(params, &p)
		if !slices.Contains(served, p.ProtocolVersion) {
			p.ProtocolVersion = ProtocolVersion
		}
		result = map[string]any{"protocolVersion": p.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": s.Name, "version": s.Version}}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		result = map[string]any{"tools": s.Tools}
	default:
		return nil, &rpcError{Code: noMethod, Message: "no method " + method}
	}
	b, err := json.Marshal(result)
	if err != nil {
		return nil, &rpcError{Code: -32603, Message: err.Error()}
	}
	return b, nil
}
