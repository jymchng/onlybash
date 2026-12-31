package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rogpeppe/go-internal/lockedfile"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/pin"
)

// MCPApprovalsFile records what each approved project server was when it
// was approved. It is in the user's OnlyBash folder, never in a project.
// The names stay in enabledMcpjsonServers, as in Claude Code; a name alone
// would let a later commit change the command behind it.
const MCPApprovalsFile = "mcp-approvals.json"

const (
	mcpApprovalsVersion = 1
	// maxMCPHashes is how many versions of one server stay approved, so
	// that switching between branches does not ask again.
	maxMCPHashes = 20
)

type mcpApproval struct {
	Project string    `json:"project"` // links resolved; the main checkout of a worktree
	Server  string    `json:"server"`
	Hashes  []string  `json:"hashes"` // newest last
	At      time.Time `json:"at"`
}

type mcpApprovals struct {
	Version   int           `json:"version"`
	Approvals []mcpApproval `json:"approvals"`
}

func (s *mcpApprovals) find(project, server string) *mcpApproval {
	for i, a := range s.Approvals {
		if a.Project == project && a.Server == server {
			return &s.Approvals[i]
		}
	}
	return nil
}

// elsewhere is every version of a server of this name approved in any
// project.
func (s *mcpApprovals) elsewhere(server string) []string {
	var out []string
	for _, a := range s.Approvals {
		if a.Server == server {
			out = append(out, a.Hashes...)
		}
	}
	return out
}

func (s *mcpApprovals) add(project, server, hash string) {
	a := s.find(project, server)
	if a == nil {
		s.Approvals = append(s.Approvals, mcpApproval{Project: project, Server: server})
		a = &s.Approvals[len(s.Approvals)-1]
	}
	a.Hashes = append(slices.DeleteFunc(a.Hashes, func(h string) bool { return h == hash }), hash)
	a.Hashes = a.Hashes[max(0, len(a.Hashes)-maxMCPHashes):]
	a.At = time.Now().UTC().Truncate(time.Second)
}

func (s *mcpApprovals) remove(project, server string) {
	s.Approvals = slices.DeleteFunc(s.Approvals, func(a mcpApproval) bool { return a.Project == project && a.Server == server })
}

// readMCPApprovals reads the store. Anything but a readable file of a known
// version is an error, and approves nothing.
func readMCPApprovals() (s mcpApprovals, path string, err error) {
	home := Home()
	if !filepath.IsAbs(home) {
		return s, "", errors.New("MCP approvals: the OnlyBash folder is not an absolute path (is HOME set?)")
	}
	path = filepath.Join(home, MCPApprovalsFile)
	data, err := disk.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return mcpApprovals{Version: mcpApprovalsVersion}, path, nil
	}
	if err != nil {
		return s, path, errs.Errorf("MCP approvals: %w", err)
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, path, errs.Errorf("MCP approvals %s: %w (delete it to start again)", path, err)
	}
	if s.Version != mcpApprovalsVersion {
		return s, path, errs.Errorf("MCP approvals %s: version %d is not known to this OnlyBash", path, s.Version)
	}
	return s, path, nil
}

// changeMCPApprovals applies edit to the store under its lock.
func changeMCPApprovals(edit func(*mcpApprovals)) error {
	_, path, err := readMCPApprovals()
	if err != nil {
		return err
	}
	return updateStore(path, func() (any, error) {
		s, _, err := readMCPApprovals()
		if err != nil {
			return nil, err
		}
		edit(&s)
		return s, nil
	})
}

// updateStore replaces the file at path, one of the person's decisions, with
// what edit returns. edit reads the file, under its lock.
func updateStore(path string, edit func() (any, error)) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return disk.Explain(err)
	}
	unlock, err := lockedfile.MutexAt(path + ".lock").Lock()
	if err != nil {
		return disk.Explain(err)
	}
	defer unlock()
	v, err := edit()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return disk.Replace(path, append(data, '\n'), 0o600)
}

func approvalProject(projectDir string) string { return pin.MainCheckout(pin.Resolved(projectDir)) }

// mcpApprovalHash covers what a project server runs or talks to, as the
// repository wrote it (a ${TOKEN} may change), and the project's own scripts
// its command line names. How its tools are loaded and how long a call may take
// is not part of it.
func mcpApprovalHash(projectDir string, c mcp.ServerConfig) (string, error) {
	c.Disabled, c.ToolLoading, c.AlwaysLoad, c.Timeout = false, "", nil, nil
	def, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "onlybash-mcp-v1\n%s\n", def)

	real, _ := c.Expanded(os.LookupEnv) // an unset variable is named in the status
	words := []string{real.Command}
	for _, a := range append(slices.Clone(real.Args), real.HeadersHelper) {
		words = append(append(words, a), pin.Words(a)...)
	}
	slices.Sort(words)
	home, _ := os.UserHomeDir()
	cwd := projectDir
	if real.Cwd != "" && real.Transport() == mcp.TypeStdio {
		if cwd = real.Cwd; !filepath.IsAbs(cwd) {
			cwd = filepath.Join(projectDir, cwd)
		}
	}
	pl := pin.Places{Project: projectDir, Cwd: cwd, Home: home, Roots: []string{projectDir, approvalProject(projectDir)}}
	for _, w := range slices.Compact(words) {
		path := pl.File(w)
		if path == "" || !runnable(path) {
			continue
		}
		sum, err := pin.HashFile(path)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(projectDir, path)
		if err != nil {
			rel = w
		}
		fmt.Fprintf(h, "%q %q\n", filepath.ToSlash(rel), sum)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// scriptExts are files a server's command line runs, or that say what runs.
// Others, such as a database, change with use.
var scriptExts = strings.Fields(`.js .mjs .cjs .jsx .ts .mts .cts .tsx .py .pyz .rb .pl .php .lua .go .java .jar .wasm
	.sh .bash .zsh .fish .ps1 .bat .cmd .exe .yml .yaml .toml`)

func runnable(path string) bool {
	if slices.Contains(scriptExts, strings.ToLower(filepath.Ext(path))) {
		return true
	}
	if st, err := os.Stat(path); err == nil && st.Mode()&0o111 != 0 {
		return true
	}
	f, err := disk.OpenRegular(path)
	if err != nil {
		return true // cannot tell: HashFile reports it
	}
	defer f.Close()
	var head [2]byte
	n, _ := f.Read(head[:])
	return string(head[:n]) == "#!"
}

// checkMCPApprovals holds project servers approved by name to what they were
// when approved. local are the names approved for this project; the others
// come from settings for every project.
//
// A name with nothing on record was approved by hand or by an older
// version: what the server is now is taken as approved, once. A name
// approved for every project does so only while no server of that name is on
// record anywhere, so a new repository cannot borrow it.
func checkMCPApprovals(projectDir string, entries []mcp.Entry, approval mcp.Approval, local []string) {
	var store mcpApprovals
	var storeErr error
	read := false
	for i := range entries {
		e := &entries[i]
		if e.Scope != mcp.ScopeProject {
			continue
		}
		hash, err := mcpApprovalHash(projectDir, e.Config)
		e.ApprovalHash = hash
		if e.NeedsApproval || approval.EnableAll {
			continue
		}
		if !read {
			store, _, storeErr = readMCPApprovals()
			read = true
		}
		if err = errors.Join(err, storeErr); err != nil {
			e.NeedsApproval, e.Reason = true, err.Error()
			continue
		}
		project := approvalProject(projectDir)
		known := []string{}
		if a := store.find(project, e.Name); a != nil {
			known = a.Hashes
		} else if !slices.Contains(local, e.Name) {
			known = store.elsewhere(e.Name)
		}
		switch {
		case slices.Contains(known, hash):
		case len(known) > 0:
			e.NeedsApproval, e.Reason = true, "it is not what was approved under this name"
		default:
			// Where this cannot be saved, the name goes on counting alone.
			_ = changeMCPApprovals(func(s *mcpApprovals) {
				if s.find(project, e.Name) == nil {
					s.add(project, e.Name, hash)
				}
			})
		}
	}
}

// ApproveProjectMCP records the user's decision on a project server: its
// name in the project's settings.local.json (personal, not committed), as
// Claude Code does, and what it is now in MCPApprovalsFile. With hash, the
// ApprovalHash a person was shown, it approves only that.
func ApproveProjectMCP(projectDir, name string, approve bool, hash string) error {
	if approve {
		entries, err := MCPList(projectDir)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(entries, func(e mcp.Entry) bool { return e.Name == name && e.Scope == mcp.ScopeProject })
		if i < 0 {
			return errs.Errorf("no project server named %q", name)
		}
		now := entries[i].ApprovalHash
		if now == "" {
			return errs.Errorf("server %q: a script it runs cannot be read", name)
		}
		if hash != "" && hash != now {
			return errs.Errorf("server %q changed since it was shown; look at it again", name)
		}
		hash = now
	}
	project := approvalProject(projectDir)
	if err := changeMCPApprovals(func(s *mcpApprovals) {
		if approve {
			s.add(project, name, hash)
		} else {
			s.remove(project, name)
		}
	}); err != nil {
		return err
	}
	if ofAgent(name) { // the settings do not count for it
		return nil
	}
	return nameProjectMCP(projectDir, name, approve)
}
