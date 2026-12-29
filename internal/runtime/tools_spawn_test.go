package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type stubSpawner struct {
	got     SpawnRequest
	stopped string
}

func (s *stubSpawner) Spawn(_ context.Context, req SpawnRequest) (*SpawnResult, error) {
	s.got = req
	return &SpawnResult{SessionID: "ses_new", TaskID: "tsk_new", Name: req.Name, Host: "local", ProjectDir: "/p", Status: "started"}, nil
}

func (s *stubSpawner) Settle(_ context.Context, req *SpawnRequest) error {
	return nil
}

func (s *stubSpawner) Status(_ context.Context, ref string) (*SpawnedSession, error) {
	return &SpawnedSession{SessionID: "ses_new", Name: ref, Status: "running", Turns: 3, CostUSD: 0.12}, nil
}

func (s *stubSpawner) Output(_ context.Context, _ string, limit int) (map[string]any, error) {
	return map[string]any{"limit": limit}, nil
}

func (s *stubSpawner) Stop(_ context.Context, ref string) (*SpawnedSession, error) {
	s.stopped = ref
	return &SpawnedSession{SessionID: "ses_new", Name: ref, Status: "stopped"}, nil
}

func (s *stubSpawner) List(context.Context) ([]SpawnedSession, error) { return nil, nil }

func (s *stubSpawner) Hosts(context.Context, bool) []HostInfo {
	return []HostInfo{{Name: "box", Description: "builder", Status: "ready", AllowSpawn: true}}
}

func TestSpawnToolsRegisteredOnlyWithSpawner(t *testing.T) {
	e := NewEngine(Options{})
	ws, tr := &Workspace{Memory: t.TempDir()}, NewTranscript("")
	if r := e.buildTools(&Config{}, ws, tr); r.has("spawn_session") || r.has("session_status") {
		t.Fatal("spawn tools offered without a spawner")
	}
	if r := e.buildTools(&Config{Spawner: &stubSpawner{}}, ws, tr); !r.has("spawn_session") || !r.has("session_status") {
		t.Fatal("spawn tools missing with a spawner")
	}
	t.Setenv("ONLYBASH_DISABLE_SPAWN_SESSIONS", "1")
	if r := e.buildTools(&Config{Spawner: &stubSpawner{}}, ws, tr); r.has("spawn_session") {
		t.Fatal("ONLYBASH_DISABLE_SPAWN_SESSIONS did not remove spawn_session")
	}
}

func TestSpawnSessionToolArguments(t *testing.T) {
	sp := &stubSpawner{}
	cfg := &Config{Spawner: sp}
	tool := NewEngine(Options{}).spawnSessionTool(cfg)
	ctx := context.WithValue(context.Background(), toolCallIDKey{}, "call_9")

	res := tool.exec(ctx, json.RawMessage(`{"prompt":"  write hello  ","name":"demo"}`))
	if res.IsError || res.Data["session_id"] != "ses_new" || res.Data["attach"] != "onlybash attach demo" || res.Data["host"] != "local" {
		t.Fatalf("result: %+v", res)
	}
	if sp.got.Prompt != "write hello" || !sp.got.Notify || sp.got.ToolCallID != "call_9" {
		t.Fatalf("request: %+v", sp.got)
	}
	if res := tool.exec(ctx, json.RawMessage(`{"prompt":"x","notify":false}`)); res.IsError || sp.got.Notify {
		t.Fatalf("notify false: %+v %+v", res, sp.got)
	}
	if res := tool.exec(ctx, json.RawMessage(`{"prompt":" "}`)); !res.IsError {
		t.Fatal("empty prompt accepted")
	}
	if res := tool.exec(ctx, json.RawMessage(`{"prompt":"x","host":"box","workspace":{"git":{"from_local":true,"bundle_id":"forged"}}}`)); res.IsError || sp.got.Host != "box" || sp.got.Workspace.Git.BundleID != "" || !sp.got.Workspace.Git.FromLocal {
		t.Fatalf("remote host: %+v %+v", res, sp.got)
	}
	if res := tool.exec(ctx, json.RawMessage(`{"prompt":"x","workspace":{"dir":"/srv"}}`)); !res.IsError {
		t.Fatal("workspace without host accepted")
	}
	if !strings.Contains(tool.schema.Description, "box (builder)") {
		t.Fatal("hosts missing from the description")
	}
	if got := spawnSummary(res.Data); got != `Started "demo" (ses_new) · onlybash attach demo` {
		t.Fatalf("summary: %q", got)
	}
}

func TestSessionStatusToolActions(t *testing.T) {
	sp := &stubSpawner{}
	tool := sessionStatusTool(&Config{Spawner: sp})
	ctx := context.Background()

	res := tool.exec(ctx, json.RawMessage(`{"session_id":"demo"}`))
	if res.IsError || res.Data["action"] != "status" {
		t.Fatalf("status: %+v", res)
	}
	if got := sessionStatusSummary(res.Data); got != "demo · running · 3 turns · $0.12" {
		t.Fatalf("status summary: %q", got)
	}
	if res := tool.exec(ctx, json.RawMessage(`{"session_id":"demo","action":"stop"}`)); res.IsError || sp.stopped != "demo" || sessionStatusSummary(res.Data) != "demo stopped" {
		t.Fatalf("stop: %+v", res)
	}
	if res := tool.exec(ctx, json.RawMessage(`{"session_id":"demo","action":"output","limit":999}`)); res.IsError || res.Data["limit"] != maxOutputEntries {
		t.Fatalf("output limit: %+v", res)
	}
	res = tool.exec(ctx, json.RawMessage(`{"action":"list"}`))
	if res.IsError || res.Data["count"] != 0 || sessionStatusSummary(res.Data) != "0 sessions" {
		t.Fatalf("list: %+v", res)
	}
	if res := tool.exec(ctx, json.RawMessage(`{"action":"status"}`)); !res.IsError {
		t.Fatal("status without session accepted")
	}
	if res := tool.exec(ctx, json.RawMessage(`{"session_id":"x","action":"explode"}`)); !res.IsError {
		t.Fatal("unknown action accepted")
	}
}

func TestSpawnPreview(t *testing.T) {
	cases := []struct{ tool, args, want string }{
		{"spawn_session", `{"prompt":"p","name":"demo","project_dir":"/tmp/demo"}`, "demo · /tmp/demo"},
		{"spawn_session", `{"prompt":"upgrade the toolchain"}`, "upgrade the toolchain"},
		{"session_status", `{"session_id":"demo","action":"output"}`, "output demo"},
		{"session_status", `{"action":"list"}`, "list"},
	}
	for _, c := range cases {
		if got := commandPreview(c.tool, c.args); got != c.want {
			t.Errorf("%s %s: %q want %q", c.tool, c.args, got, c.want)
		}
	}
}
