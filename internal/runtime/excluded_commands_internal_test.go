package runtime

import "testing"

func TestExcludedBy(t *testing.T) {
	t.Parallel()
	patterns := []string{"docker *", "make up", "git *", "cd *", "sudo *", "* --outside"}
	for command, want := range map[string]bool{
		"docker":                                  true,
		"docker ps -a":                            true,
		"docker build . 2>&1 | docker load":       true,
		"docker ps && docker images; make up":     true,
		"docker ps\ndocker images":                true,
		"docker run \\\n  -it x":                  true,
		"CI=1 docker ps":                          true,
		`git commit -m "[WIP] # a; b && c | d"`:   true,
		"git commit -m 'one\n# two $(x)'":         true,
		`git log "$REV" --format='%h'`:            true,
		"git clone https://example.com/x vendor/": true,
		"git clone git@example.com:a/b":           true,
		"tool run --outside":                      true,

		"dockerx ps":                           false,
		"make up all":                          false,
		"npm ci && docker build .":             false,
		"/usr/local/bin/docker ps":             false,
		"cd build && docker ps":                false,
		"sudo docker ps":                       false,
		"docker ps > out.log":                  false,
		"docker ps >out.log 2>&1":              false,
		"docker load < x.tar":                  false,
		"docker run x <<EOF\nEOF":              false,
		"docker ps $(id)":                      false,
		"docker ps \"$(id)\"":                  false,
		"docker ps `id`":                       false,
		"docker ps ${x@P}":                     false,
		"(docker ps)":                          false,
		"if docker ps; then docker images; fi": false,
		"docker ps & docker images":            false,
		"docker ps |& docker load":             false,
		"$D ps":                                false,
		"\\docker ps":                          false,
		"PATH=/tmp/x docker ps":                false,
		"docker ps # x":                        false,
		"docker 'ps":                           false,
		"docker ps\r\n":                        false,
		"x=1":                                  false,
		"":                                     false,
		"docker() { id; }; docker":             false,
		"git clone https://example.com/x ~/tools": false,
		"git clone https://example.com/x /opt/x":  false,
		"git clone https://example.com/x a/../..": false,
		"git clone -o/opt x y":                    false,
		"git clone --separate-git-dir=/opt x":     false,
		"git -C /opt init":                        false,
		"git worktree add \"../x\"":               false,
		"git bundle create $OUT main":             false,
	} {
		if got := excludedBy(patterns, command); got != want {
			t.Errorf("%q: %v", command, got)
		}
	}
	if excludedBy([]string{"", " "}, "docker") {
		t.Error("an empty entry covers something")
	}
	if !excludedBy([]string{"*"}, "npm ci && docker ps") || excludedBy([]string{"*"}, "eval x") {
		t.Error("*")
	}
}
