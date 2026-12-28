package runtime

import (
	"testing"

	"github.com/jymchng/onlybash/internal/telemetry"
	"github.com/jymchng/onlybash/internal/telemetry/telemetrytest"
)

func TestCommitsAndPullRequests(t *testing.T) {
	for command, want := range map[string][2]float64{
		"git commit -m x": {1, 0}, "git add . && git commit -qm 'a b'": {1, 0}, "git -C sub -c user.name=me commit --amend": {1, 0},
		"make\ngit commit": {1, 0}, "git commit -m x && gh pr create --fill": {1, 1}, "glab mr create": {0, 1},
		"git commit --dry-run": {}, "git log --grep commit": {}, "git commit-graph write": {}, "echo git commit": {}, "gh pr view 3": {}, "git status": {},
	} {
		c := telemetrytest.New(t)
		vars := map[string]string{"ONLYBASH_ENABLE_TELEMETRY": "1", "OTEL_METRICS_EXPORTER": "otlp", "OTEL_EXPORTER_OTLP_ENDPOINT": c.URL}
		x := telemetry.Start(telemetry.Read(nil, func(name string) string { return vars[name] }), telemetry.Options{})
		cfg := &Config{Telemetry: x.Run(telemetry.About{})}
		countCommand(cfg, command, &toolResult{Data: map[string]any{"exit_code": 0}})
		countCommand(cfg, command, &toolResult{Data: map[string]any{"exit_code": 1}})
		countCommand(cfg, command, &toolResult{Data: map[string]any{"shell_id": "sh_1", "background": true}})
		x.Close()
		if got := [2]float64{c.Sum("claude_code.commit.count"), c.Sum("claude_code.pull_request.count")}; got != want {
			t.Errorf("%q: %v, want %v", command, got, want)
		}
	}
}
