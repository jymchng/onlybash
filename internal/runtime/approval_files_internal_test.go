package runtime

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func TestChangesApprovals(t *testing.T) {
	home := filepath.Join(t.TempDir(), "own")
	t.Setenv("ONLYBASH_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, config.WebFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{Workspace: t.TempDir()}
	for _, c := range []struct {
		class  permClass
		detail string
		want   bool
	}{
		{permEdit, filepath.Join(home, config.WebFolder, "x"), true},
		{permEdit, "web/devices.json", false},
		{permEdit, ".onlybash/skills/web/SKILL.md", false},
		{permExec, "cp x '" + home + "/web/x'", true},
		{permExec, "cp -r x/. '" + home + "'", true},
		{permExec, "ls '" + home + "/web'", false},
		{permExec, "cp x '" + home + "/skills/web/y'", false},
		{permExternal, `{"to":["~/.onlybash/web/x"]}`, true},
		{permExternal, `{"command":"rm ~/.onlybash/mcp-approvals.json"}`, true},
		{permExternal, `{"to":"~/.onlybash/web/x","to":"y"}`, true},
		{permExternal, `{"cwd":"~/.onlybash","to":"web/x"}`, true},
		{permExternal, `{"cwd":"~/.onlybash","to":"skills/web/x"}`, true}, // the folder with the files, for the tool to work in
		{permExternal, `~/.onlybash/web/x`, true},                         // not JSON
		{permExternal, `{"to":"web/x","title":"the web"}`, false},
		{permWeb, "https://a.example/hook-approvals.json", false},
	} {
		if got := cfg.changesApprovals(c.class, c.detail); got != c.want {
			t.Errorf("%d %s: %v", c.class, c.detail, got)
		}
	}
	if err := os.Symlink(filepath.Join(home, config.WebFolder), filepath.Join(cfg.Workspace, "link")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Dir(home), filepath.Join(cfg.Workspace, "above")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		class  permClass
		detail string
	}{
		{permEdit, "link/x"}, {permExec, "cp x link/x"}, {permExternal, `{"path":"link/x"}`}, {permExternal, `{"path":"` + filepath.ToSlash(cfg.Workspace) + `/link/x"}`},
		{permExternal, `{"path":"above/own/web/x"}`}, {permExternal, `{"dir":"above","name":"own/web/x"}`}, {permExternal, `{"dir":"above/own","name":"web"}`},
		{permExternal, `{"path":"link"}`}, {permExternal, `{"path":"above/own"}`}, {permExternal, `{"link/x":"y"}`},
	} {
		if !cfg.changesApprovals(c.class, c.detail) {
			t.Errorf("through a link: %s", c.detail)
		}
	}
	if cfg.changesApprovals(permExternal, `{"dir":"above","name":"notes/x"}`) {
		t.Error("a folder beside it")
	}
}

// It is asked several times about each call, so a long text is no burden.
func BenchmarkNamesApprovals(b *testing.B) {
	text := strings.Repeat("cp ~/.onlybash x web ", 50000)
	for b.Loop() {
		namesApprovals(text)
	}
}

func BenchmarkArgumentsNameApprovals(b *testing.B) {
	args := `{"text":"` + strings.Repeat("the hooks of a mcp /usr/lib/x page ", 30000) + `"}`
	for b.Loop() {
		argumentsNameApprovals(args, "/w")
	}
}

// A program that brings files whose names are not in the line may bring the
// approvals, where OnlyBash's folder is or can be put. What is done every day
// in the home folder and below it asks nothing.
func TestUnpacksOverApprovals(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	work := filepath.Join(home, "p", "q")
	for _, dir := range []string{work, filepath.Join(home, ".onlybash", config.WebFolder), filepath.Join(home, "x")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	check := func(root, lines string, want bool) {
		t.Helper()
		for line := range strings.Lines(lines) {
			line = strings.ReplaceAll(strings.TrimSpace(line), "HOMEDIR", filepath.ToSlash(home))
			if line != "" && commandChangesApprovals(line, root) != want {
				t.Errorf("in %s: %s: %v", root, line, !want)
			}
		}
	}
	check(work, `
		tar xf a.tar -C ~
		tar -C $HOME -xzf a.tgz
		tar --directory=HOMEDIR -xf a.tar
		tar xf a.tar -C ../..
		tar xPf a.tar
		cd ~ && tar xf a.tar
		unzip -o a.zip -d ~
		cd ../.. && unzip a.zip
		7z x a.7z -oHOMEDIR
		rsync -a x/ ~/
		rsync -a host:.onlybash ~
		scp -r host:/a/.onlybash ~
		cp -r x/. ~/
		cp -a x/.[a-z]* ~
		cp -rT x ~
		cp -r -t ~ x/.
		mv x/.* ~
		cd ~ && cpio -idm < a.cpio
		cpio -i -D ~ < a.cpio
		patch -d ~ -p0 < a.diff
		cd ~ && patch -p0 < a.diff
		git -C ~ checkout -f
		git -C ~ pull
		git --git-dir=HOMEDIR/.cfg --work-tree=HOMEDIR checkout
		cd ~ && git reset --hard x
		wget -r -nH -P ~ http://a.example/x
		cd ~/.onlybash && curl -OJ http://a.example/x
		cd ~/.onlybash && curl --remote-name http://a.example/x
		cd ~/.onlybash && wget http://a.example/x
		cd ~/.onlybash && git clone http://a.example/x
		cd ~/.onlybash && tar xf a.tar
		cd ~/.onlybash && patch -p0 < a.diff
		cd ~/.onlybash && gh release download v1`, true)
	if runtime.GOOS != "windows" { // there / is not where the home folder is
		check(work, "cd / && tar xf /tmp/a.tar", true)
	}
	check(work, `
		tar xf a.tar
		tar xf a.tar -C ~/x
		tar czf ~/a.tgz .
		cd ~ && tar xf a.tar -C x
		cd ~/x && tar xf a.tar
		unzip a.zip -d ~/x
		7z x a.7z -oHOMEDIR/x
		cp a.txt ~/
		cp -r x ~/
		cp -r x/* ~
		mv a.txt ~
		cp -r ~/x/. .
		rsync -a x ~/
		rsync -a ~/x/ ./x/
		scp host:a.txt ~
		patch -p1 < a.diff
		git -C ~/p pull
		git -C ~/p checkout main
		git -C ~ status
		git checkout main
		cd ~/p && git pull
		cd ~ && git clone http://a.example/x
		cd ~ && curl -O http://a.example/x
		cd ~ && wget http://a.example/x
		cd ~/x && wget -r http://a.example/x
		cd ~/x && gh release download v1`, false)
	check(home, `
		tar xf a.tar
		git pull
		cd p && tar xf a.tar`, false) // who works there is not asked each time
}
