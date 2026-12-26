package runtime

import "testing"

// Card #447: auto mode refused every change with the word Haushalt in it,
// for the "halt" at its end, and the model gave up.
func TestDestructiveWords(t *testing.T) {
	doc := func(to, text string) string { return to + " <<'EOF'\n" + text + "\nEOF" }
	for cmd, want := range map[string]bool{
		"sed -i s/groceries/Haushalt/ README.md":                                                         false,
		"python3 -m ledger add 2026-01-03 Haushalt 12.50 Inhalt":                                         false,
		"echo pseudo > pseudocode.txt":                                                                   false,
		"go test -run TestShutdown ./...":                                                                false,
		"git commit -m 'Rename auto-shutdown'":                                                           false,
		"git commit -m 'Wait for a graceful shutdown, no sudo needed'":                                   false,
		doc("cat > srv.go", "// Stop waits for a graceful shutdown.\nfunc Stop() { srv.Shutdown(ctx) }"): false,
		doc("python3 -", "s = s.replace(' groceries ', ' Haushalt ')"):                                   false,
		doc("cat > a.py", "def halt(self):\n    self.halted = True  # halt here"):                        false,

		"gh pr create --title 'Halt, no sudo' --body 'Say no sudo needed'": false,
		"gh pr create --body 'no sudo needed'":                             false,
		"git commit -am 'no sudo needed'":                                  false,

		// Quoted text of git that runs, and here-documents that do.
		"git rebase -x 'timeout 5 reboot' HEAD~2":            true,
		"git bisect run sh -c 'nice sudo make'":              true,
		"git submodule foreach 'time sudo ls'":               true,
		doc("sh", "timeout 5 reboot"):                        true,
		doc("bash -s", "watch sudo rm x"):                    true,
		"cat <<'EOF' | sh\nwatch reboot\nEOF":                true,
		doc("cat > a.sh", "watch reboot") + "\nsh a.sh":      true,
		doc("cat > a", "watch reboot") + "\nchmod +x a; ./a": true,
		doc("python3 -", "os.system('timeout 5 reboot')"):    true,
		doc("python3 -", "os.system('nice -n 5 sudo rm x')"): true,
		"sudo-rs ls":                    true,
		"gsudo ls":                      true,
		"halt":                          true,
		"sudo ls":                       true,
		"/sbin/shutdown -h now":         true,
		"sleep 5; reboot":               true,
		"timeout 5 reboot":              true,
		"sh -c 'timeout 5 reboot'":      true,
		"$(sudo id)":                    true,
		"SUDO_USER=x visudo":            true,
		"echo x | sudo tee /etc/hosts":  true,
		"git commit -m x && sudo ls":    true,
		"git -c alias.x='!sudo rm x' x": true,
		"git commit -m \"$(sudo cat /etc/shadow | head)\"": true,
		"rm -rf /tmp/x":                                         true,
		doc("sh", "sleep 1 && reboot"):                          true,
		doc("sh", "echo a\n  sudo rm x"):                        true,
		doc("bash", "if true; then /sbin/halt; fi"):             true,
		doc("python3 -", "import os\nos.system('sudo rm x')"):   true,
		doc("python3 -", "subprocess.run(['shutdown', 'now'])"): true,
		"sh <<EOF\ntimeout 5 reboot\nEOF":                       true,
	} {
		if got := commandDangerous(cmd, "/w"); got != want {
			t.Errorf("%q: %v", cmd, got)
		}
	}
}
