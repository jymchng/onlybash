package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
)

// mention is one @-addressable target. Agents are the durable identities,
// repositories are the git repositories this session knows, MCP servers are the
// configured servers, and files are resolved against the workspace: a prompt
// can name any of them after a command or in a sentence (e.g. "/goal @main.go").
type mention struct {
	// Token is what gets inserted into the input, e.g. "@agt_123", "@main.go",
	// "@onlybash" or "@github".
	Token       string
	Description string
	// Kind is "agent", "file", "repository", "mcp", "emoji" or "cd".
	Kind string
}

// mentionTargets returns the candidates for a filter. Agents come from the API,
// repositories from the session's workspace and working directories, MCP
// servers from the last GET /v1/mcp, and files are the workspace listing. A
// failure on any side is silent — the menu simply shows what it could resolve.
func (m *model) mentionTargets(filter string) []mention {
	if strings.HasPrefix(filter, ":") {
		return m.emojiTargets(filter)
	}
	if typed, ok := strings.CutPrefix(filter, cdPrefix); ok {
		return m.cdTargets(typed)
	}
	f := strings.ToLower(strings.TrimPrefix(filter, "@"))
	var out []mention

	// Ephemeral CLI agents are noise: every turn that omits --agent creates
	// one, so they would flood the menu with identical rows.
	seenToken := make(map[string]bool, len(m.knownAgents)+len(m.repos)+len(m.mcpStatus)+len(m.files))
	matches := func(name string) bool {
		return f == "" || strings.Contains(strings.ToLower(name), f)
	}
	for _, d := range m.agentDefs {
		if token := "@" + d.Name; !seenToken[token] && matches(token) {
			seenToken[token] = true
			from := string(d.Scope) + " file"
			switch {
			case d.Scope == agentdefs.ScopeFlag:
				from = d.Path
			case d.Scope == agentdefs.ScopeBuiltin:
				from = string(d.Scope)
			case d.Added != "":
				from = fromAdded(d.Added)
			}
			out = append(out, mention{Token: token, Description: ansi.Truncate(d.Description, 70, "…") + " (" + from + ")", Kind: "agent"})
		}
	}
	for _, a := range m.knownAgents {
		if strings.HasPrefix(a.Name, "onlybash-cli") {
			continue
		}
		token := "@" + a.ID
		if a.Name != "" {
			token = "@" + a.Name
		}
		if seenToken[token] {
			continue
		}
		seenToken[token] = true
		if !matches(token) {
			continue
		}
		out = append(out, mention{
			Token:       token,
			Description: a.Model + " · " + a.Mode,
			Kind:        "agent",
		})
	}

	// Repositories: the workspace's repository, nested repositories and the
	// working directories' repositories. The token is the repository name.
	for _, root := range m.repos {
		name := repoMentionName(root, m.repos)
		token := "@" + name
		if seenToken[token] {
			continue
		}
		seenToken[token] = true
		if !matches(token) {
			continue
		}
		out = append(out, mention{Token: token, Description: "repository · " + root, Kind: "repository"})
	}

	// MCP servers: every configured server, with its state (connected,
	// failed, needs approval, disabled) and tool count when known.
	for _, srv := range m.mcpStatus {
		token := "@" + srv.Name
		if seenToken[token] {
			continue
		}
		seenToken[token] = true
		if !matches(token) {
			continue
		}
		desc := i18n.T("MCP server")
		if srv.State != "" {
			desc += " · " + stateWord(srv.State)
		}
		if len(srv.Tools) > 0 {
			desc += " · " + i18n.N(len(srv.Tools), "%d tool", "%d tools")
		}
		out = append(out, mention{Token: token, Description: desc, Kind: "mcp"})
	}

	out = append(out, m.resourceMentions(strings.TrimPrefix(filter, "@"))...)

	// Files and folders, ranked by fuzzy match (PRD-050): at most
	// mentionFileRows of them, best first; with no filter, the listing's
	// order (folders and shallow paths are cheap to reach by typing).
	type scored struct {
		path  string
		score int
	}
	query := strings.TrimPrefix(filter, "@")
	if m.opts.FileSuggestion != "" {
		return append(out, m.suggestedMentions(seenToken)...)
	}
	if c := m.mentionCache; c != nil && c.query == query && c.n == len(m.files) && (len(m.files) == 0 || &m.files[0] == c.first) {
		return append(out, c.rows...)
	}
	fileStart := len(out)
	var hits []scored
	for _, path := range m.files {
		// Session internals are not things an operator mentions.
		if strings.HasPrefix(path, "data/") || strings.HasSuffix(path, ".log") || seenToken["@"+path] {
			continue
		}
		if query == "" {
			if len(hits) < mentionFileRows {
				hits = append(hits, scored{path: path})
			}
			continue
		}
		if sc, ok := fuzzyScore(query, path); ok {
			hits = append(hits, scored{path, sc})
		}
	}
	if query != "" {
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	}
	if len(hits) > mentionFileRows {
		hits = hits[:mentionFileRows]
	}
	for _, h := range hits {
		out = append(out, fileMention(h.path))
	}
	if m.mentionCache != nil {
		c := m.mentionCache
		c.query, c.n, c.rows, c.first = query, len(m.files), append([]mention(nil), out[fileStart:]...), nil
		if len(m.files) > 0 {
			c.first = &m.files[0]
		}
	}
	return out
}

// fileMention is the row of a file, or of a folder with its slash.
func fileMention(path string) mention {
	desc := "file"
	if strings.HasSuffix(path, "/") {
		desc = "folder"
	}
	token := "@" + path
	if strings.ContainsAny(path, " \t") {
		token = `@"` + path + `"` // one word (fileMentions)
	}
	return mention{Token: token, Description: desc, Kind: "file"}
}

// resourceMentions are the resources of MCP servers that fit query, best
// first.
func (m *model) resourceMentions(query string) []mention {
	var out []mention
	var scores []int
	for i := range m.mcpStatus {
		s := &m.mcpStatus[i]
		for _, r := range s.Resources {
			word := s.Name + ":" + r.URI
			score, ok := 0, true
			if query != "" {
				score, ok = fuzzyScore(query, word)
				if n, named := fuzzyScore(query, r.Name); named && (!ok || n > score) {
					score, ok = n, true
				}
			}
			if !ok {
				continue
			}
			about := r.Name
			if r.Description != "" {
				about += " · " + r.Description
			}
			out = append(out, mention{Token: "@" + word, Description: strings.TrimPrefix(about, " · ") + " (MCP)", Kind: "mcp"})
			scores = append(scores, score)
			for at := len(out) - 1; at > 0 && scores[at-1] < score; at-- {
				out[at-1], out[at] = out[at], out[at-1]
				scores[at-1], scores[at] = scores[at], scores[at-1]
			}
			if len(out) > mentionFileRows {
				out, scores = out[:mentionFileRows], scores[:mentionFileRows]
			}
		}
	}
	return out
}

// mentionFileCache remembers the file rows of the last filter: the view
// asks for them on every frame, and ranking a large index is not free.
// Keyed by the filter and the index's identity, so a new listing misses.
type mentionFileCache struct {
	query string
	n     int
	first *string
	rows  []mention
}

// mentionFileRows bounds the file rows a filter offers.
const mentionFileRows = 50

// mentionMenu renders the @-completion list above the input rule, using the same
// two-column shape as the slash menu.
func mentionMenu(matches []mention, selected int, width int, st *styles) string {
	if len(matches) == 0 {
		return ""
	}
	const maxRows = 8
	start := 0
	if selected >= maxRows {
		start = selected - maxRows + 1
	}
	end := start + maxRows
	if end > len(matches) {
		end = len(matches)
	}
	rows := matches[start:end]

	width0 := 0
	for _, mt := range rows {
		if w := ansi.StringWidth(mt.Token); w > width0 {
			width0 = w
		}
	}
	if width0 > 32 {
		width0 = 32
	}

	var b textBuilder
	for i, mt := range rows {
		idx := start + i
		cursor := "  "
		if idx == selected {
			cursor = st.accent.Render("❯ ")
		}
		tok := mt.Token
		if pad := width0 - ansi.StringWidth(tok); pad > 0 {
			tok += strings.Repeat(" ", pad)
		}
		line := fmt.Sprintf("%s%s  %s", cursor, tok, truncate(mt.Description, width-width0-8))
		b.WriteString(st.hit(hitEnter, idx, idx == selected))
		if idx == selected {
			b.WriteString(line)
		} else {
			b.WriteString(st.dim.Render(line))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// agentsLoadedMsg carries the @mention sources: the agent list, and the
// workspace files and repositories, which loadMentionSources scans in its
// command goroutine so Update only assigns them (PRD-006). addDirs is how
// many working directories the repository scan saw.
type agentsLoadedMsg struct {
	agents  []agentSummary
	files   []string
	repos   []string
	addDirs int
}

// agentSummary is the subset of an agent the mention menu needs.
type agentSummary struct {
	_     [0]func()
	ID    string
	Name  string
	Model string
	Mode  string
}

// loadMentionSources fetches agents and scans workspace files and
// repositories for the @ menu. The filesystem walk runs here, off the UI
// goroutine, never in Update.
func (m *model) loadMentionSources() tea.Cmd {
	c := m.opts.Client
	workspace, ignored := m.opts.Workspace, m.opts.MentionIgnored
	addDirs := slices.Clone(m.opts.AddDirs)
	return func() tea.Msg {
		out := agentsLoadedMsg{
			files:   workspaceFiles(workspace, mentionFileLimit(), ignored),
			repos:   workspaceRepos(workspace, addDirs, 20),
			addDirs: len(addDirs),
		}
		if c != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if agents, err := c.ListAgents(ctx, client.AgentListFilter{HideAuto: true}); err == nil {
				for _, a := range agents {
					out.agents = append(out.agents, agentSummary{
						ID:    a.ID,
						Name:  a.Name,
						Model: a.Model,
						Mode:  string(a.Execution.Mode),
					})
				}
			}
		}
		return out
	}
}

// workspaceRepos lists the git repositories relevant to the session, as
// absolute root paths: the workspace's own repository (the nearest ancestor
// holding .git, so a worktree or a subdirectory resolves to its root), every
// direct child directory of the workspace that is a repository (a workspace
// holding several checkouts), and each working directory's repository.
// Duplicates are dropped and the list is bounded.
func workspaceRepos(workspace string, addDirs []string, limit int) []string {
	if limit <= 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(root string) {
		if root == "" || len(out) >= limit {
			return
		}
		root = filepath.Clean(root)
		if seen[root] {
			return
		}
		seen[root] = true
		out = append(out, root)
	}
	if workspace != "" {
		if abs, err := filepath.Abs(workspace); err == nil {
			add(nearestRepoRoot(abs))
			if entries, err := os.ReadDir(abs); err == nil {
				var children []string
				for _, e := range entries {
					if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
						continue
					}
					if isRepoRoot(filepath.Join(abs, e.Name())) {
						children = append(children, filepath.Join(abs, e.Name()))
					}
				}
				sort.Strings(children)
				for _, child := range children {
					add(child)
				}
			}
		}
	}
	var dirs []string
	for _, d := range addDirs {
		if abs, err := filepath.Abs(d); err == nil {
			dirs = append(dirs, abs)
		}
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		add(nearestRepoRoot(d))
	}
	return out
}

// isRepoRoot reports whether dir is a git repository root: a .git directory or
// a .git file (a linked worktree's pointer to its git dir).
func isRepoRoot(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// nearestRepoRoot walks up from dir to the nearest directory holding .git.
func nearestRepoRoot(dir string) string {
	for cur := filepath.Clean(dir); ; {
		if isRepoRoot(cur) {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// repoMentionName is the @token name of a repository root: its base name, or
// enough of its path to tell two repositories with the same base name apart.
func repoMentionName(root string, roots []string) string {
	base := filepath.Base(root)
	unique := true
	for _, other := range roots {
		if other != root && filepath.Base(other) == base {
			unique = false
			break
		}
	}
	if unique {
		return base
	}
	// Disambiguate with the parent directory (and further up when needed).
	parts := strings.Split(filepath.ToSlash(filepath.Clean(root)), "/")
	for n := 2; n <= len(parts); n++ {
		name := strings.Join(parts[len(parts)-n:], "/")
		dup := false
		for _, other := range roots {
			if other == root {
				continue
			}
			op := strings.Split(filepath.ToSlash(filepath.Clean(other)), "/")
			if len(op) >= n && strings.Join(op[len(op)-n:], "/") == name {
				dup = true
				break
			}
		}
		if !dup {
			return name
		}
	}
	return strings.TrimPrefix(filepath.ToSlash(filepath.Clean(root)), "/")
}

// activeMention reports whether the input currently ends in an @token being
// typed, and returns that token.
func activeMention(input string) (string, bool) {
	if strings.HasPrefix(input, cdPrefix) {
		return input, true
	}
	if token, ok := emojiToken(input); ok {
		return token, true
	}
	// The mention must start at the beginning of the input or after a space.
	i := strings.LastIndex(input, "@")
	if i < 0 {
		return "", false
	}
	if i > 0 && input[i-1] != ' ' && input[i-1] != '\n' {
		return "", false
	}
	token := input[i:]
	if strings.ContainsAny(token, " \n") {
		return "", false
	}
	return token, true
}

// applyMention replaces the in-progress @token in the input with the chosen
// token plus a trailing space.
func applyMention(input, chosen string) string {
	if strings.HasPrefix(input, cdPrefix) {
		return cdPrefix + chosen
	}
	if token, ok := emojiToken(input); ok {
		return strings.TrimSuffix(input, token) + chosen
	}
	i := strings.LastIndex(input, "@")
	if i < 0 {
		return input + chosen + " "
	}
	return input[:i] + chosen + " "
}

// activeToken returns the in-progress @token, or "" when none is being typed.
//
//go:noinline
func activeToken(input string) string {
	if tok, ok := activeMention(input); ok {
		return tok
	}
	return ""
}

// selectedMention returns the token under the mention menu cursor.
func (m *model) selectedMention() (string, bool) {
	matches := m.mentionTargets(activeToken(m.input.Value()))
	if m.mentionSel < 0 || m.mentionSel >= len(matches) {
		return "", false
	}
	return matches[m.mentionSel].Token, true
}
