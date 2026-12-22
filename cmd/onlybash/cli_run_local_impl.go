package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/server"
)

func init() { runLocal = doRunLocal }

// doRunLocal executes one task with an in-process Freehand runtime, without a
// server. It is the zero-setup path for `onlybash run --local`.
func doRunLocal(ctx context.Context, modelName, input string, stdout, stderr io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(stderr, "onlybash run --local:", err)
		return 1
	}
	if modelName != "" {
		cfg.Model = modelName
	}
	provider, err := model.NewFromConfig(cfg.ProviderConfig())
	if err != nil {
		fmt.Fprintln(stderr, "onlybash run --local:", err)
		return 1
	}

	root, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		fmt.Fprintln(stderr, "onlybash run --local:", err)
		return 1
	}
	ws := filepath.Join(root, "local-run")
	for _, sub := range []string{"workspace", "memory", "artifact"} {
		if err := os.MkdirAll(filepath.Join(ws, sub), 0o755); err != nil {
			fmt.Fprintln(stderr, "onlybash run --local:", err)
			return 1
		}
	}

	exec, err := localExecutor(ctx, sandbox.Policy{
		Workspace:   filepath.Join(ws, "workspace"),
		Network:     cfg.SandboxNet,
		CPULimit:    cfg.SandboxCPUs,
		MemoryLimit: cfg.SandboxMemory,
	}, root)
	if err != nil {
		fmt.Fprintln(stderr, "onlybash run --local:", err)
		return 1
	}
	defer func() { _ = exec.Close() }()

	engine := runtime.NewEngine(runtime.Options{})
	execution := cfg.DefaultExecution

	// Skills and MCP servers of the project in the working directory.
	wd, _ := os.Getwd()
	runSkills, runTools, stopMCP := server.LocalExtensions(ctx, version, wd)
	defer func() { _ = stopMCP() }()
	memoryFiles, autoMemory, err := config.ProjectMemory(wd)
	if err != nil {
		fmt.Fprintln(stderr, "onlybash run --local:", err)
	}

	memoryIndex, err := config.InstructionIndex(ctx, wd, memory.NewIndexer())
	if err != nil {
		fmt.Fprintln(stderr, "onlybash run --local:", err)
	}

	result, err := engine.Run(ctx, runtime.Config{
		Provider:          provider,
		Executor:          exec,
		Sandbox:           server.SandboxInfo(exec),
		PricingFor:        localPricing(ctx, cfg),
		RepeatNotice:      config.RepeatCallNotice(),
		DefaultTimeout:    120 * time.Second,
		Workspace:         ws,
		TranscriptPath:    filepath.Join(ws, "memory", "transcript.json"),
		AutoCompactTokens: config.AutoCompactThreshold(),
		CompactWarm:       config.CompactWarm(),
		CompactKeepTokens: config.CompactKeepTokens(),
		MaxOutputTokens:   config.MaxOutputTokens(),
		Prompt:            input,
		Skills:            runSkills,
		MemoryFiles:       memoryFiles,
		MemoryIndex:       memoryIndex,
		AutoMemory:        autoMemory,
		ExternalTools:     runTools,
		Execution:         execution,
		Clock:             nil,
	})
	if err != nil {
		fmt.Fprintln(stderr, "onlybash run --local:", err)
		return 1
	}
	fmt.Fprintln(stdout, result.Output)
	return 0
}

// localPricing prices the run's models (cfg.Model when a request names none).
func localPricing(ctx context.Context, cfg *config.Config) func(string) model.Pricing {
	return func(modelID string) model.Pricing {
		if modelID == "" {
			modelID = cfg.Model
		}
		return localPrice(ctx, cfg, modelID)
	}
}

// localPrice is a model's price from settings, then from the provider's
// /models list; unknown is zero (spend not counted).
func localPrice(ctx context.Context, cfg *config.Config, modelID string) model.Pricing {
	if pr, ok := cfg.PricingFor(cfg.Provider, modelID); ok {
		return pr
	}
	if _, ps, ok := cfg.LookupProvider(cfg.Provider); !ok || !ps.Discover() {
		return model.Pricing{}
	}
	lctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	infos, err := model.ListModelInfo(lctx, cfg.ProviderConfig())
	if err != nil {
		return model.Pricing{}
	}
	for _, m := range infos {
		if m.ID == modelID && m.Pricing != nil {
			return *m.Pricing
		}
	}
	return model.Pricing{}
}
