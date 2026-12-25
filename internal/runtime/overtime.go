package runtime

// A command that reaches its time limit goes on in the background, as in
// Claude Code, instead of being lost. Where nobody watches, commands in the
// background have a time limit of their own.

import (
	"fmt"
	"time"

	"github.com/jymchng/onlybash/internal/envvar"
)

const (
	autoBackgroundKey = "ONLYBASH_AUTO_BACKGROUND_TIMEOUT_MS"
	autoBackgroundMin = 2 * time.Second

	backgroundDefault   = 30 * time.Minute
	backgroundOnePrompt = 10 * time.Minute // the default with OnePromptKey
	backgroundMost      = 2 * time.Hour
)

// OnePromptKey ("true") marks a task of a run that ends with its answer to one
// prompt, print mode's with the prompt as text.
const OnePromptKey = "one_prompt"

// shellLimits say how long a command may run.
type shellLimits struct {
	foreground time.Duration // while the turn waits for it
	moves      bool          // it then goes on in the background, else it is stopped
	early      time.Duration // it moves after this time already; 0: does not
	moved      time.Duration // how long it may go on there; 0: no limit
	started    time.Duration // the same for one that starts in the background
}

// movesAtLimit reports whether a command goes on in the background when its
// time is up.
func movesAtLimit(cfg *Config) bool {
	return cfg.Shells != nil && cfg.Session != nil && cfg.Task != nil && cfg.Task.Metadata["bare"] != "true" &&
		!envvar.Truthy("ONLYBASH_DISABLE_BACKGROUND_TASKS")
}

// limitsFor are the limits of a command that the model asked for with a
// timeout of asked (0: none given), of which foreground was granted.
func limitsFor(cfg *Config, foreground, asked time.Duration) shellLimits {
	lim := shellLimits{foreground: foreground, moves: movesAtLimit(cfg)}
	if cfg.Task == nil {
		return lim
	}
	child := cfg.Task.ParentTaskID != "" || cfg.Fork != nil
	if d, ok := envvar.Millis(autoBackgroundKey); ok && d > 0 && !child {
		lim.early = max(d, autoBackgroundMin)
	}
	attended := cfg.Task.Metadata["interactive"] == "true" || cfg.Task.Metadata["prompt_user"] == "true"
	def, most := backgroundLimits(cfg)
	if !attended {
		if lim.started = def; asked > 0 {
			lim.started = min(asked, most)
		}
	}
	if !attended || child { // a subagent waits for it, so it must end
		lim.moved = min(max(def, asked-foreground), most)
	}
	return lim
}

// backgroundLimits are the usual and the longest time limit of a background
// command. The variables only raise them.
func backgroundLimits(cfg *Config) (def, most time.Duration) {
	def, most = backgroundDefault, backgroundMost
	if cfg.Task.Metadata[OnePromptKey] == "true" {
		def = backgroundOnePrompt
	}
	if d, ok := envvar.Millis("BASH_DEFAULT_TIMEOUT_MS"); ok {
		def, most = max(def, d), max(most, d)
	}
	if d, ok := envvar.Millis("BASH_MAX_TIMEOUT_MS"); ok {
		most = max(most, d)
	}
	return def, most
}

func timeoutHelp(cfg *Config, def time.Duration) string {
	if !movesAtLimit(cfg) {
		return fmt.Sprintf("Optional limit in seconds; the command is stopped when it passes. Defaults to %s.", formatSeconds(def))
	}
	return fmt.Sprintf("Optional limit in seconds; a command that is still running then goes on in the background, and you are told when it ends. Defaults to %s.", formatSeconds(def))
}

// overtime moves a command that a turn waits on to the background, where it
// may run for limit more (0: no limit). It reports false when there is nothing
// to move.
func (r *Shells) overtime(sh *shell, limit time.Duration) bool {
	r.mu.Lock()
	if sh.info.Background || sh.info.State != ShellRunning {
		r.mu.Unlock()
		return false
	}
	sh.info.Background, sh.awaited = true, true
	close(sh.promoted)
	r.mu.Unlock()
	r.limit(sh, limit)
	return true
}

// limit stops a background command after d; 0 for no limit.
func (r *Shells) limit(sh *shell, d time.Duration) {
	if d <= 0 {
		return
	}
	timer := time.AfterFunc(d, func() {
		r.mu.Lock()
		if sh.info.State == ShellRunning && !sh.stopped {
			sh.overdue = true
		}
		r.mu.Unlock()
		r.Kill(sh.info.ID)
	})
	go func() {
		<-sh.done
		timer.Stop()
	}()
}

// overtimeResult is what the model gets for a command that went to the
// background after d; early is before its own timeout.
func overtimeResult(sh *shell, d time.Duration, early bool, budget int) toolResult {
	how := fmt.Sprintf("Command did not complete within its %s timeout and was moved to the background with ID: %s.", seconds(d), sh.info.ID)
	if early {
		how = fmt.Sprintf("Command was moved to the background (ID: %s) after running for %s.", sh.info.ID, seconds(d))
	}
	out, cut := sh.log.String()
	out, omitted := truncateOutput(tailBytes(out, 64<<10), budget, "output")
	data := map[string]any{
		"shell_id":   sh.info.ID,
		"background": true,
		"message":    how + " It is still running: do not start it again. You will be told when it ends, so do not poll it; carry on, or end your turn. Read its output with shell_output; if it hangs, stop it with kill_shell.",
	}
	if out != "" {
		data["output_so_far"] = out
	}
	if cut || omitted > 0 {
		data["output_truncated"] = true
	}
	return toolResult{Data: data}
}

func seconds(d time.Duration) string { return fmt.Sprintf("%gs", d.Seconds()) }

func overdueNotice(s ShellInfo) string {
	return fmt.Sprintf("Background command %q was stopped after reaching its background time limit (shell %s). Read its output with shell_output. If the work still needs it, start it again with run_in_background and a longer timeout_seconds.", s.Title(), s.ID)
}
