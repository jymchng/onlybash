package main

// Shell completion and suggestions (PRD-053). `onlybash completion SHELL`
// prints a script that asks the hidden `onlybash __complete WORDS…` for
// candidates: one per line, optionally "candidate<TAB>description", then a
// ":<directive>" line (0 default, 4 no file completion). Unknown
// subcommands get a "did you mean" line.

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/daemon"
)

// commandWords are the subcommands of each command that has them, kept in
// step with the dispatchers by TestCommandWordsDispatch.
var commandWords = map[string][]string{
	"agent":     {"create", "list", "get", "delete"},
	"session":   {"create", "list", "get", "close", "transcript"},
	"task":      {"submit", "get", "list", "watch", "cancel", "result"},
	"auth":      {"status", "login", "logout"},
	"config":    {"path", "providers", "init", "env", "set", "unset", "get", "check", "add-provider"},
	"mcp":       {"list", "get", "add", "add-json", "remove", "approve", "deny", "login", "logout"},
	"hooks":     {"list", "approve", "deny", "revoke"},
	"skills":    {"list", "path"},
	"remote":    {"list", "test", "login", "add"},
	"daemon":    {"ensure", "key"},
	"schedule":  {"add", "list", "show", "pause", "resume", "run", "rm"},
	"goal-max":  {"list", "show", "goals", "pause", "resume", "cancel", "add", "skip", "postpone", "delete", "first", "check", "logs"},
	"goal-flow": {"list", "show", "goals", "pause", "resume", "cancel", "add", "skip", "postpone", "delete", "first", "check", "logs"},
}

// sessionArgCommands take a session id or name as their first argument.
var sessionArgCommands = map[string]bool{"attach": true, "stop": true, "kill": true, "rm": true, "logs": true, "msg": true}

// commandFlags are the flags offered after a dash.
var commandFlags = map[string][]string{
	"":      {"--continue", "--resume", "--print", "--bg", "--name", "--model", "--provider", "--permission-mode", "--add-dir", "--server", "--token", "--json", "--help", "--version", "--goal-max", "--goal-max-goals", "--skip-clarify", "--output-format", "--require-hooks"},
	"hooks": {"--json", "--file", "--user", "--hash"},
	"trust": {"--hash", "--revoke"},
	"usage": {"--days", "--json"},
}

const (
	completeDefault = 0
	completeNoFiles = 4
)

func init() {
	subcommands["__complete"] = runComplete
	subcommands["completion"] = runCompletion
}

// topCommands are the visible command names, sorted.
func topCommands() []string {
	var out []string
	for name := range subcommands {
		if !strings.HasPrefix(name, "_") {
			out = append(out, name)
		}
	}
	for _, n := range []string{"help", "version", "server"} {
		if subcommands[n] == nil {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// runComplete prints the candidates for the last word given the ones
// before it. It never starts the daemon.
func runComplete(args []string, stdout, _ io.Writer) int {
	if len(args) == 0 {
		args = []string{""}
	}
	prev, cur := args[:len(args)-1], args[len(args)-1]
	cands, directive := completeWords(prev, cur)
	for _, c := range cands {
		fmt.Fprintln(stdout, c)
	}
	fmt.Fprintf(stdout, ":%d\n", directive)
	return exitOK
}

// completeWords works out the candidates; split out for tests.
func completeWords(prev []string, cur string) ([]string, int) {
	var words []string // positional words before cur
	for _, w := range prev {
		if !strings.HasPrefix(w, "-") {
			words = append(words, w)
		}
	}
	filter := func(list []string) []string {
		var out []string
		for _, c := range list {
			if strings.HasPrefix(c, cur) {
				out = append(out, c)
			}
		}
		return out
	}
	if strings.HasPrefix(cur, "-") {
		cmd := ""
		if len(words) > 0 {
			cmd = words[0]
		}
		return filter(append(commandFlags[cmd], "--help")), completeNoFiles
	}
	if n := len(prev); n > 0 {
		switch prev[n-1] {
		case "--resume", "-r":
			return filter(sessionCandidates()), completeNoFiles
		case "--provider":
			return filter(providerNames()), completeNoFiles
		case "--model", "-m":
			return filter(modelCandidates()), completeNoFiles
		case "--permission-mode":
			return filter([]string{"auto", "manual", "acceptEdits", "plan", "bypass", "dontAsk"}), completeNoFiles
		case "--add-dir":
			return nil, completeDefault
		}
	}
	switch len(words) {
	case 0:
		return filter(topCommands()), completeDefault
	case 1:
		if subs := commandWords[words[0]]; subs != nil {
			return filter(subs), completeNoFiles
		}
		if sessionArgCommands[words[0]] {
			return filter(sessionCandidates()), completeNoFiles
		}
		if words[0] == "completion" {
			return filter([]string{"bash", "zsh", "fish", "powershell"}), completeNoFiles
		}
		if words[0] == "help" {
			return filter(topCommands()), completeNoFiles
		}
	case 2:
		if (words[0] == "session" || words[0] == "task") && words[1] != "list" && words[1] != "create" && words[1] != "submit" {
			return filter(sessionCandidates()), completeNoFiles
		}
		if words[0] == "auth" && (words[1] == "login" || words[1] == "logout") {
			return filter(providerNames()), completeNoFiles
		}
		if words[0] == "mcp" && mcpNameCommands[words[1]] {
			return filter(mcpServerNames()), completeNoFiles
		}
		if words[0] == "goal-max" || words[0] == "goal-flow" {
			if words[1] != "list" && words[1] != "ls" {
				return filter(goalRunCandidates()), completeNoFiles
			}
		}
	}
	return nil, completeDefault
}

// mcpNameCommands take an MCP server name.
var mcpNameCommands = map[string]bool{"get": true, "remove": true, "approve": true, "deny": true, "login": true, "logout": true}

// providerNames are the providers in the settings (the built-in table plus
// the user's own), or the built-in names when settings cannot be read.
func providerNames() []string {
	st, err := config.LoadSettings()
	if err != nil || len(st.Providers) == 0 {
		return []string{"anthropic", "codex", "openai", "openrouter", "ollama"}
	}
	out := make([]string, 0, len(st.Providers))
	for name := range st.Providers {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// modelCandidates are the models the settings name: availableModels, the
// default model, and each provider's model and model list. Discovery over
// the network is not used: completion must answer at once.
func modelCandidates() []string {
	st, err := config.LoadSettings()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(ms ...string) {
		for _, m := range ms {
			if m = strings.TrimSpace(m); m != "" && !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	add(st.AvailableModels...)
	add(st.Model)
	names := make([]string, 0, len(st.Providers))
	for name := range st.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p := st.Providers[name]
		add(p.Model)
		add(p.Models...)
	}
	return out
}

// mcpServerNames are the MCP servers configured for this directory, read
// from the settings files (no server is started).
func mcpServerNames() []string {
	wd, _ := os.Getwd()
	entries, err := config.MCPEntries(wd)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name)
	}
	sort.Strings(out)
	return out
}

// goalRunCandidates lists goal-max runs ("id<TAB>intent") from a daemon
// that is already running, as sessionCandidates does sessions.
func goalRunCandidates() []string {
	c, ctx, cancel := runningDaemon()
	defer cancel()
	if c == nil {
		return nil
	}
	runs, err := c.ListWorkflowRuns(ctx, "", "")
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range runs {
		out = append(out, r.ID+"\t"+clip(r.Intent, 60))
	}
	return out
}

// runningDaemon connects to the per-user daemon only when one runs; it
// never starts one and gives up after 300 ms.
func runningDaemon() (*client.Client, context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	mgr := daemon.Manager{Home: config.Home(), Version: version}
	if st := mgr.Status(ctx); !st.Running {
		return nil, ctx, cancel
	}
	c, _, err := mgr.Connect(ctx, "complete")
	if err != nil {
		return nil, ctx, cancel
	}
	return c, ctx, cancel
}

// sessionCandidates lists sessions ("id<TAB>title") from a daemon that is
// already running; it never starts one and gives up after 300 ms.
func sessionCandidates() []string {
	c, ctx, cancel := runningDaemon()
	defer cancel()
	if c == nil {
		return nil
	}
	sessions, err := c.ListSessions(ctx, nil)
	if err != nil {
		return nil
	}
	var out []string
	for _, s := range sessions {
		line := s.ID
		if s.Title != "" {
			line += "\t" + strings.ReplaceAll(s.Title, "\t", " ")
		}
		out = append(out, line)
	}
	return out
}

// runCompletion prints the script for a shell.
func runCompletion(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		return usageError(stderr, "usage: onlybash completion bash|zsh|fish|powershell")
	}
	script, ok := completionScripts[args[0]]
	if !ok {
		return usageError(stderr, "completion: unknown shell %q (bash, zsh, fish or powershell)", args[0])
	}
	_, _ = io.WriteString(stdout, script)
	return exitOK
}

var completionScripts = map[string]string{
	"bash": `# onlybash completion for bash: add to ~/.bashrc
#   source <(onlybash completion bash)
_onlybash() {
  local cur="${COMP_WORDS[COMP_CWORD]}" out directive
  out=$(onlybash __complete "${COMP_WORDS[@]:1:COMP_CWORD-1}" "$cur" 2>/dev/null) || return
  directive=${out##*:}
  out=$(printf '%s\n' "$out" | sed '$d' | cut -f1)
  COMPREPLY=($(compgen -W "$out" -- "$cur"))
  if [ ${#COMPREPLY[@]} -eq 0 ] && [ "$directive" != 4 ]; then
    COMPREPLY=($(compgen -f -- "$cur"))
  fi
}
complete -o default -F _onlybash onlybash
`,
	"zsh": `#compdef onlybash
# onlybash completion for zsh: add to ~/.zshrc
#   source <(onlybash completion zsh)
_onlybash() {
  local -a lines cands
  lines=("${(@f)$(onlybash __complete "${words[@]:1:CURRENT-2}" "${words[CURRENT]}" 2>/dev/null)}")
  local directive=${lines[-1]#:}
  lines=("${(@)lines[1,-2]}")
  for l in $lines; do cands+=("${l//	/:}"); done
  if (( ${#cands} )); then
    _describe 'onlybash' cands
  elif [[ $directive != 4 ]]; then
    _files
  fi
}
compdef _onlybash onlybash
`,
	"fish": `# onlybash completion for fish: save as ~/.config/fish/completions/onlybash.fish
#   onlybash completion fish > ~/.config/fish/completions/onlybash.fish
function __onlybash_complete
  set -l args (commandline -opc)[2..-1] (commandline -ct)
  onlybash __complete $args 2>/dev/null | string match -v -r '^:'
end
complete -c onlybash -f -a '(__onlybash_complete)'
`,
	"powershell": `# onlybash completion for PowerShell: add to $PROFILE
#   onlybash completion powershell | Out-String | Invoke-Expression
Register-ArgumentCompleter -Native -CommandName onlybash -ScriptBlock {
  param($wordToComplete, $commandAst, $cursorPosition)
  $words = $commandAst.CommandElements | Select-Object -Skip 1 | ForEach-Object { $_.ToString() }
  if ($wordToComplete -eq '') { $words += '' }
  onlybash __complete @words 2>$null | Where-Object { $_ -notmatch '^:' } | ForEach-Object {
    $parts = $_ -split "` + "`t" + `", 2
    $desc = if ($parts.Count -gt 1) { $parts[1] } else { $parts[0] }
    [System.Management.Automation.CompletionResult]::new($parts[0], $parts[0], 'ParameterValue', $desc)
  }
}
`,
}

// editDistance is the optimal-string-alignment (Damerau–Levenshtein)
// distance between a and b.
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	d := make([][]int, len(ra)+1)
	for i := range d {
		d[i] = make([]int, len(rb)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(ra)][len(rb)]
}

// suggest returns the known word closest to word: a unique prefix match,
// else the nearest within distance 2 (ties: none).
func suggest(word string, known []string) string {
	if word == "" {
		return ""
	}
	var prefix []string
	for _, k := range known {
		if strings.HasPrefix(k, word) {
			prefix = append(prefix, k)
		}
	}
	if len(prefix) == 1 {
		return prefix[0]
	}
	best, bestD, tie := "", 3, false
	for _, k := range known {
		switch dist := editDistance(word, k); {
		case dist < bestD:
			best, bestD, tie = k, dist, false
		case dist == bestD:
			tie = true
		}
	}
	if tie || len([]rune(word)) <= bestD {
		return ""
	}
	return best
}

// didYouMean is the "did you mean" sentence for an unknown subcommand of
// cmd ("" when nothing is close).
func didYouMean(cmd, word string) string {
	if s := suggest(word, commandWords[cmd]); s != "" {
		return fmt.Sprintf(" — did you mean %q?", s)
	}
	return ""
}

// typoCommand reports the command a short would-be prompt was probably
// meant to be (PRD-053): the first word is close to a command name and the
// prompt is at most three words. Longer prompts are never questioned.
func typoCommand(args []string) string {
	var words []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return "" // flags: a deliberate invocation
		}
		words = append(words, strings.Fields(a)...)
		if strings.Contains(a, " ") {
			return "" // a quoted sentence is a prompt
		}
	}
	if len(words) == 0 || len(words) > 3 {
		return ""
	}
	first := words[0]
	if subcommands[first] != nil || len([]rune(first)) < 4 {
		return ""
	}
	var known []string
	for _, c := range topCommands() {
		if len(c) >= 4 {
			known = append(known, c)
		}
	}
	best, bestD, tie := "", 3, false
	for _, k := range known {
		switch dist := editDistance(first, k); {
		case dist < bestD:
			best, bestD, tie = k, dist, false
		case dist == bestD:
			tie = true
		}
	}
	// One edit, or two for long words: "hello" is a greeting, not "help".
	if tie || best == "" || (bestD == 2 && len([]rune(first)) < 7) {
		return ""
	}
	return best
}

// confirmTypo handles a would-be prompt that looks like a mistyped command:
// on a terminal it asks whether to run the command, send the prompt, or do
// nothing; elsewhere it exits 2 with the suggestion. run is false when the
// prompt should go ahead as typed.
func confirmTypo(args []string, in io.Reader, interactive bool, stderr io.Writer) (code int, run []string, handled bool) {
	cmd := typoCommand(args)
	if cmd == "" {
		return 0, nil, false
	}
	first := strings.Fields(args[0])[0]
	if !interactive {
		fmt.Fprintf(stderr, "onlybash: %q looks like the command %q; run `onlybash %s`, or quote a prompt: onlybash %q\n", first, cmd, cmd, strings.Join(args, " "))
		return 2, nil, true
	}
	fmt.Fprintf(stderr, "%q looks like the command %q. Run it? [Y/n/p=send as prompt] ", first, cmd)
	var answer string
	_, _ = fmt.Fscanln(in, &answer)
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "", "y", "yes":
		return 0, append([]string{cmd}, args[1:]...), true
	case "p", "prompt":
		return 0, nil, false
	default:
		return 2, nil, true
	}
}
