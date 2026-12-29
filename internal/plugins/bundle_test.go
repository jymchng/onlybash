package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// packed is a bundle with these files; the ones in bin/ are programs.
func packed(t *testing.T, files map[string]string) string {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, name := range sortedKeys(files) {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(0o644)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(files[name])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

const dbBundle = `{"manifest_version":"0.3","name":"My DB","version":"1.0.0","description":"d","author":{"name":"a"},
	"server":{"type":"node","entry_point":"server/index.js","mcp_config":{"command":"node","args":["${__dirname}/server/index.js","${user_config.folders}","--key","${user_config.key}"],
		"env":{"TOKEN":"${user_config.key}","AT":"${HOME}"}}},
	"user_config":{
		"folders":{"type":"directory","title":"Folders","description":"d","multiple":true,"required":true},
		"key":{"type":"string","title":"Key","description":"d","sensitive":true,"required":true}}}`

func bundlePlugin(t *testing.T, manifest string) string {
	return write(t, t.TempDir(), map[string]string{
		".claude-plugin/plugin.json": `{"name":"data","mcpServers":"./servers/db.mcpb"}`,
		"servers/db.mcpb":            packed(t, map[string]string{"manifest.json": manifest, "server/index.js": "// x", "bin/tool": "x", "bin/win.exe": "x"}),
	})
}

func TestBundledServer(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	g := install(t, s, bundlePlugin(t, dbBundle))
	text := strings.Join(g.Text(), "\n")
	for _, want := range []string{
		"MCP server My-DB: runs node ${CLAUDE_PLUGIN_ROOT}/servers/db.mcpb.unpacked/server/index.js ${user_config.folders} --key ${user_config.key}",
		"from the bundle ./servers/db.mcpb; the secret key stands in its command line",
		"Asks you for: Folders, Key (kept secret)",
		"servers/db.mcpb.unpacked/server/index.js",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in:\n%s", want, text)
		}
	}
	load := func(values map[string]any) *Plugin {
		t.Helper()
		st, err := s.State()
		if err != nil {
			t.Fatal(err)
		}
		p, err := s.Load(g.ID, st.Plugins[g.ID], "", func(string) (map[string]any, error) { return values, nil })
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := load(nil); len(p.Servers) != 0 || !strings.Contains(strings.Join(p.Problems, " "), "plugin configure data@") {
		t.Errorf("started without its options: %+v %v", p.Servers, p.Problems)
	}
	p := load(map[string]any{"My-DB.folders": []any{"/a", "/b c"}, "My-DB.key": "s3cret"})
	if len(p.Servers) != 1 {
		t.Fatalf("%v", p.Problems)
	}
	c, root := p.Servers[0].Config, p.Root+"/servers/db.mcpb.unpacked"
	if !slices.Equal(c.Args, []string{root + "/server/index.js", "/a", "/b c", "--key", "s3cret"}) || c.Env["TOKEN"] != "s3cret" || strings.Contains(c.Env["AT"], "$") || c.Cwd != filepath.FromSlash(root) {
		t.Errorf("%+v", c)
	}
	if !slices.Contains(p.Secrets(), "s3cret") {
		t.Error("the secret is not known as one")
	}

	// The same plugin again is the same; a file changed in the unpacked bundle withholds it.
	again, err := s.PrepareUpdate(context.Background(), g.ID)
	if err != nil || !again.Unchanged {
		t.Fatalf("%v %+v", err, again)
	}
	again.Discard()
	if err := os.WriteFile(filepath.Join(p.Root, "servers", "db.mcpb.unpacked", "server", "index.js"), []byte("// y"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loaded(t, s, g.ID); err == nil || !strings.Contains(err.Error(), "since you approved it") {
		t.Errorf("a changed bundle: %v", err)
	}
}

func TestBundleOfAProgram(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	here := bundleSystem(runtime.GOOS)
	g := install(t, s, bundlePlugin(t, `{"name":"tool","server":{"type":"binary","entry_point":"bin/tool","mcp_config":{"command":"bin/other",
		"platform_overrides":{"`+here+`":{"command":"bin/tool","args":["--here"]},"plan9":{"args":["--there"]}}}}}`))
	p, err := loaded(t, s, g.ID)
	if err != nil || len(p.Servers) != 1 {
		t.Fatalf("%v %+v", err, p)
	}
	c := p.Servers[0].Declared
	if c.Command != "${CLAUDE_PLUGIN_ROOT}/servers/db.mcpb.unpacked/bin/tool" || !slices.Equal(c.Args, []string{"--here"}) {
		t.Errorf("%+v", c)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(p.Root, "servers", "db.mcpb.unpacked", "bin", "tool")); err != nil || info.Mode()&0o100 == 0 {
			t.Errorf("the program cannot be run: %v %v", info, err)
		}
	}
}

func TestBundleCommands(t *testing.T) {
	t.Parallel()
	const own = "${CLAUDE_PLUGIN_ROOT}/servers/db.mcpb.unpacked/"
	win := "bin/win" // finds its .exe on Windows
	if runtime.GOOS == "windows" {
		win += ".exe"
	}
	for command, want := range map[string]string{
		"./bin/tool":              own + "bin/tool",
		"${__dirname}/bin/tool":   own + "bin/tool",
		"bin/win":                 own + win,
		"${__dirname}/bin/win":    own + win,
		"node":                    "node",
		"/usr/bin/env":            "/usr/bin/env",
		"${user_config.dir}/tool": "${user_config.dir}/tool",
	} {
		s := newStore(t)
		g := install(t, s, bundlePlugin(t, `{"name":"tool","server":{"type":"binary","entry_point":"bin/tool","mcp_config":{"command":"`+command+`"}},
			"user_config":{"dir":{"type":"directory","title":"Folder","description":"d"}}}`))
		p, err := loaded(t, s, g.ID)
		if err != nil || len(p.Servers) != 1 {
			t.Fatalf("%s: %v %+v", command, err, p)
		}
		if got := p.Servers[0].Declared.Command; got != want {
			t.Errorf("%s became %s", command, got)
		}
	}
}

func TestBundleRefused(t *testing.T) {
	t.Parallel()
	node := func(more string) string {
		return `{"name":"x","server":{"type":"node","mcp_config":{"command":"node"}}` + more + `}`
	}
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"uv":           {map[string]string{"a.mcpb": packed(t, map[string]string{"manifest.json": `{"name":"x","server":{"type":"uv"}}`})}, "type uv"},
		"system":       {map[string]string{"a.mcpb": packed(t, map[string]string{"manifest.json": node(`,"compatibility":{"platforms":["plan9"]}`)})}, "it is for plan9"},
		"no manifest":  {map[string]string{"a.mcpb": packed(t, map[string]string{"x": ""})}, "it has no manifest.json"},
		"no zip":       {map[string]string{"a.mcpb": "x"}, "this is no bundle"},
		"leads out":    {map[string]string{"a.mcpb": packed(t, map[string]string{"manifest.json": node(""), "../../../out": "x"})}, "leads out of the archive"},
		"own folder":   {map[string]string{"a.mcpb": packed(t, map[string]string{"manifest.json": node("")}), "a.mcpb.unpacked/manifest.json": node("")}, "a folder a.mcpb.unpacked of its own"},
		"from address": {map[string]string{".claude-plugin/plugin.json": `{"name":"data","mcpServers":["https://plugins.example/a.mcpb"]}`}, "fetches no bundle from an address"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := with(map[string]string{".claude-plugin/plugin.json": `{"name":"data","mcpServers":["./a.mcpb"]}`, "skills/s/SKILL.md": "---\ndescription: d\n---\nx"}, c.files)
			g, err := newStore(t).Prepare(context.Background(), write(t, t.TempDir(), files), "")
			if err != nil {
				t.Fatal(err)
			}
			defer g.Discard()
			if text := strings.Join(g.Text(), "\n"); len(g.Plugin.Servers) != 0 || !strings.Contains(text, c.want) {
				t.Errorf("%q is missing in:\n%s", c.want, text)
			}
		})
	}
}

// A folder of --plugin-dir is the person's: nothing is written into it. A
// check of the plugin reads the bundle where it is.
func TestBundleInAFolder(t *testing.T) {
	t.Parallel()
	dir := bundlePlugin(t, dbBundle)
	tree, err := ScanDir(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := LoadDir(tree, "", "", func(string) (map[string]any, error) { return nil, nil })
	if err != nil || len(p.Servers) != 0 || !strings.Contains(strings.Join(p.Problems, " "), "unpacked when its plugin is installed") {
		t.Errorf("%v %+v", err, p)
	}
	if _, problems, err := Validate(context.Background(), dir); err != nil || len(problems) > 0 {
		t.Errorf("validate: %v %v", problems, err)
	}
}

// All bundles of a plugin share the room that one plugin has.
func TestBundlesShareTheRoom(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("x", MaxBytes/3)
	files := map[string]string{}
	refs := make([]string, 5)
	for i := range refs {
		refs[i] = `"./` + string(rune('a'+i)) + `.mcpb"`
		files[string(rune('a'+i))+".mcpb"] = packed(t, map[string]string{"manifest.json": `{"name":"` + string(rune('a'+i)) + `","server":{"type":"node","mcp_config":{"command":"node"}}}`, "big": big})
	}
	files[".claude-plugin/plugin.json"] = `{"name":"data","mcpServers":[` + strings.Join(refs, ",") + `]}`
	g, err := newStore(t).Prepare(context.Background(), write(t, t.TempDir(), files), "")
	if err != nil {
		t.Fatal(err)
	}
	defer g.Discard()
	if n := len(g.Plugin.Servers); n != 2 || !strings.Contains(strings.Join(g.Plugin.Problems, " "), "MiB unpacked") {
		t.Errorf("%d servers, %v", n, g.Plugin.Problems)
	}
}
