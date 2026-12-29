package plugins

// MCP bundles: a plugin's mcpServers may name a .mcpb file (or .dxt, the older
// name), a zip of one server with a manifest.json that says how it is started.
//
// A bundle is unpacked beside itself when the plugin is fetched, before anybody
// is asked. So its files are files of the plugin: shown in the review, part of
// the approved hash, checked before each use and gone with the plugin.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
)

// unpackedEnding makes the folder's name from the bundle's.
const unpackedEnding = ".unpacked"

const bundleManifest = "manifest.json"

// bundle is what OnlyBash reads of a bundle's manifest.json.
type bundle struct {
	Name   string `json:"name"`
	Server struct {
		Type       string       `json:"type"`
		EntryPoint string       `json:"entry_point"`
		Config     bundleConfig `json:"mcp_config"`
	} `json:"server"`
	Compatibility struct {
		Platforms []string `json:"platforms"`
	} `json:"compatibility"`
	UserConfig json.RawMessage `json:"user_config"`

	ref    string // the file in the plugin
	server string // its name in OnlyBash
}

type bundleConfig struct {
	Command   string                  `json:"command"`
	Args      []string                `json:"args"`
	Env       map[string]string       `json:"env"`
	Platforms map[string]bundleConfig `json:"platform_overrides"`
}

func isBundle(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".mcpb", ".dxt":
		return true
	}
	return false
}

// bundleRefs are the bundles a manifest's mcpServers names, as written.
func bundleRefs(raw json.RawMessage) (out []string) {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		list = []json.RawMessage{raw}
	}
	for _, x := range list {
		var s string
		if json.Unmarshal(x, &s) == nil && isBundle(s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// unpackBundles unpacks the bundles of a fetched plugin. What is wrong with
// one is told by its name; again says that there are new files.
func unpackBundles(ctx context.Context, t *Tree, entry json.RawMessage) (bad map[string]error, again bool) {
	m, _, _, err := readManifest(t, entry)
	if err != nil {
		return nil, false // load says so
	}
	bad = map[string]error{}
	left := room{files: MaxFiles - len(t.Files), bytes: MaxBytes}
	for _, f := range t.Files {
		left.bytes -= f.Size
	}
	for _, ref := range bundleRefs(m.MCPServers) {
		p := path.Clean(ref)
		if !safePath(p) || !t.has(p) || bad[ref] != nil {
			continue
		}
		if t.hasDir(p + unpackedEnding) {
			bad[ref] = errs.Errorf("the plugin has a folder %s of its own, where OnlyBash would unpack the bundle", Clean(p+unpackedEnding))
			continue
		}
		dir := filepath.Join(t.Root, filepath.FromSlash(p+unpackedEnding))
		if err := unpackBundle(ctx, t, p, dir, &left); err != nil {
			_ = os.RemoveAll(dir)
			bad[ref] = err
			continue
		}
		again = true
	}
	return bad, again
}

func unpackBundle(ctx context.Context, t *Tree, p, dir string, left *room) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, zr, err := openBundle(t, p)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	b, err := readBundle(zr)
	if err != nil {
		return err
	}
	if err := unpackInto(zr, dir, left); err != nil {
		return err
	}
	if b.Server.Type != "binary" {
		return nil
	}
	// Bundles packed on Windows do not say that their program is one.
	if name := path.Clean(b.Server.EntryPoint); safePath(name) {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer func() { _ = root.Close() }()
		if info, err := root.Lstat(filepath.FromSlash(name)); err == nil && info.Mode().IsRegular() {
			return root.Chmod(filepath.FromSlash(name), 0o700)
		}
	}
	return nil
}

func openBundle(t *Tree, p string) (*os.File, *zip.Reader, error) {
	f, err := os.Open(filepath.Join(t.Root, filepath.FromSlash(p)))
	if err != nil {
		return nil, nil, err
	}
	zr, err := zip.NewReader(f, t.Files[p].Size)
	if err != nil {
		_ = f.Close()
		return nil, nil, errs.Errorf("this is no bundle: %w", err)
	}
	return f, zr, nil
}

// readBundle reads the manifest inside the archive.
func readBundle(zr *zip.Reader) (*bundle, error) {
	for _, f := range zr.File {
		if f.Name != bundleManifest {
			continue
		}
		in, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer func() { _ = in.Close() }()
		data, err := io.ReadAll(io.LimitReader(in, maxText+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxText {
			return nil, errs.Errorf("its %s is larger than %d KiB", bundleManifest, maxText>>10)
		}
		return parseBundle(data)
	}
	return nil, errs.Errorf("it has no %s", bundleManifest)
}

// parseBundle refuses what OnlyBash cannot start.
func parseBundle(data []byte) (*bundle, error) {
	b := &bundle{}
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\ufeff")), b); err != nil {
		return nil, errs.Errorf("its %s: %w", bundleManifest, err)
	}
	b.server = strings.Trim(regexp.MustCompile(`[^A-Za-z0-9-]+`).ReplaceAllString(b.Name, "-"), "-")
	if !mcp.ValidName(b.server) {
		return nil, errs.Errorf("its name %q cannot be the name of a server", Clean(b.Name))
	}
	here := bundleSystem(runtime.GOOS)
	switch {
	case b.Server.Type == "uv":
		return nil, errs.Errorf("it is of the type uv, whose packages are fetched when it starts; OnlyBash runs only what is in the bundle")
	case !slices.Contains([]string{"node", "python", "binary"}, b.Server.Type):
		return nil, errs.Errorf("its type %q is not node, python or binary", Clean(b.Server.Type))
	case len(b.Compatibility.Platforms) > 0 && !slices.Contains(b.Compatibility.Platforms, here):
		return nil, errs.Errorf("it is for %s and not for this system (%s)", Clean(strings.Join(b.Compatibility.Platforms, ", ")), here)
	}
	c := &b.Server.Config
	if o, ok := c.Platforms[here]; ok {
		if o.Command != "" {
			c.Command = o.Command
		}
		if o.Args != nil {
			c.Args = o.Args
		}
		if c.Env == nil {
			c.Env = map[string]string{}
		}
		for k, v := range o.Env {
			c.Env[k] = v
		}
	}
	if c.Command == "" {
		return nil, errs.Errorf("its %s names no command", bundleManifest)
	}
	return b, nil
}

// bundleSystem is the name a bundle uses for an operating system.
func bundleSystem(goos string) string {
	if goos == "windows" {
		return "win32"
	}
	return goos
}

// bundles reads the manifests of the bundles, whose options are asked for with
// those of the plugin. bad: see unpackBundles.
func (l *loader) bundles(raw json.RawMessage, bad map[string]error) {
	for _, ref := range bundleRefs(raw) {
		b, err := l.readBundle(ref, bad[ref])
		if err != nil {
			l.problem("the MCP bundle %q is not started: %v", ref, err)
			continue
		}
		if slices.ContainsFunc(l.bundled, func(x *bundle) bool { return x.server == b.server }) {
			l.problem("the MCP bundle %q is not started: another one has the name %s", ref, b.server)
			continue
		}
		b.ref = ref
		l.bundled = append(l.bundled, b)
		for _, o := range readOptions(bundleFolders(b.UserConfig), l.problem) {
			o.Key = b.server + "." + o.Key
			l.p.Options = append(l.p.Options, o)
		}
	}
}

func (l *loader) readBundle(ref string, bad error) (*bundle, error) {
	if strings.Contains(ref, "://") {
		return nil, errs.Errorf("OnlyBash fetches no bundle from an address; it has to be in the plugin")
	}
	p := path.Clean(ref)
	switch {
	case !strings.HasPrefix(ref, "./") || strings.Contains(ref, "..") || !safePath(p):
		return nil, errs.Errorf("it must start with ./ and stay inside the plugin")
	case !l.t.has(p):
		return nil, errs.Errorf("%s not found", p)
	case bad != nil:
		return nil, bad
	case l.t.has(p + unpackedEnding + "/" + bundleManifest):
		data, err := l.t.read(p + unpackedEnding + "/" + bundleManifest)
		if err != nil {
			return nil, err
		}
		return parseBundle(data)
	case l.review: // plugin validate
		f, zr, err := openBundle(l.t, p)
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		return readBundle(zr)
	case l.p.ID == "":
		return nil, errs.Errorf("a bundle is unpacked when its plugin is installed; this one is not")
	}
	return nil, errs.Errorf("it is not unpacked; look at the plugin with: onlybash plugin update %s", l.p.ID)
}

// bundleFolders puts the person's folders in the defaults of options.
func bundleFolders(raw json.RawMessage) json.RawMessage {
	pairs := folderPairs()
	for i := 1; i < len(pairs); i += 2 {
		s, _ := json.Marshal(pairs[i])
		pairs[i] = string(s[1 : len(s)-1])
	}
	return json.RawMessage(strings.NewReplacer(pairs...).Replace(string(raw)))
}

// folderPairs are the variables of a bundle that do not depend on it.
func folderPairs() []string {
	home, _ := os.UserHomeDir()
	sep := string(filepath.Separator)
	return []string{"${HOME}", home, "${DESKTOP}", filepath.Join(home, "Desktop"), "${DOCUMENTS}", filepath.Join(home, "Documents"),
		"${DOWNLOADS}", filepath.Join(home, "Downloads"), "${pathSeparator}", sep, "${/}", sep}
}

// startBundle is the server of the bundle that mcpServers names as ref.
func (l *loader) startBundle(out map[string]Server, ref string) {
	i := slices.IndexFunc(l.bundled, func(b *bundle) bool { return b.ref == ref })
	if i < 0 {
		return // bundles said why
	}
	b := l.bundled[i]
	delete(out, b.server)
	s, err := l.fromBundle(b)
	if err != nil {
		l.problem("MCP server %q is not started: %v", b.server, err)
		return
	}
	out[b.server] = s
}

func (l *loader) fromBundle(b *bundle) (Server, error) {
	// Written as a plugin would write it, for the review.
	rel := path.Clean(b.ref) + unpackedEnding
	own := "${CLAUDE_PLUGIN_ROOT}/" + rel
	dirname := func(s string) string { return strings.ReplaceAll(s, "${__dirname}", own) }
	c := mcp.ServerConfig{Command: dirname(b.Server.Config.Command), Cwd: own}
	if name := path.Clean(c.Command); strings.Contains(c.Command, "/") && !strings.HasPrefix(c.Command, "${") && safePath(name) {
		c.Command = own + "/" + name // a program of the bundle
	}
	if prog, ok := strings.CutPrefix(c.Command, own+"/"); ok && runtime.GOOS == "windows" && !l.t.has(rel+"/"+prog) && l.t.has(rel+"/"+prog+".exe") {
		c.Command += ".exe"
	}
	for _, a := range b.Server.Config.Args {
		c.Args = append(c.Args, dirname(a))
	}
	if len(b.Server.Config.Env) > 0 {
		c.Env = map[string]string{}
		for k, v := range b.Server.Config.Env {
			c.Env[k] = dirname(v)
		}
	}
	if err := c.Validate(); err != nil {
		return Server{}, err
	}
	s := Server{Name: b.server, Declared: c, note: "from the bundle " + b.ref}

	pairs := folderPairs()
	for _, k := range sortedKeys(l.vars) {
		pairs = append(pairs, "${"+k+"}", l.vars[k])
	}
	lists := map[string][]string{}
	for i := range l.p.Options {
		o := &l.p.Options[i]
		key, ok := strings.CutPrefix(o.Key, b.server+".")
		if !ok {
			continue
		}
		name := "${user_config." + key + "}"
		if o.Value != nil || !o.Required {
			pairs = append(pairs, name, o.Text())
		}
		if v, ok := o.Value.([]string); ok || o.Multiple && !o.Required {
			lists[name] = v
		}
		if o.Sensitive && slices.ContainsFunc(append([]string{c.Command}, c.Args...), func(a string) bool { return strings.Contains(a, name) }) {
			s.note += "; the secret " + key + " stands in its command line, where other programs on this computer can read it"
		}
	}
	missing := ""
	exp := l.expand(pairs, &missing)
	run := c
	run.Command, run.Cwd, run.Args = exp(c.Command), filepath.FromSlash(exp(c.Cwd)), nil
	for _, a := range c.Args {
		if v, ok := lists[a]; ok { // each value is an argument
			run.Args = append(run.Args, v...)
			continue
		}
		run.Args = append(run.Args, exp(a))
	}
	run.Env = map[string]string{}
	for k, v := range l.vars {
		run.Env[k] = v
	}
	for k, v := range c.Env {
		run.Env[k] = exp(v)
	}
	if missing != "" {
		if err := l.unmet(b.server + "." + missing); err != nil {
			return Server{}, err
		}
		return s, nil
	}
	s.Config = run
	return s, nil
}
