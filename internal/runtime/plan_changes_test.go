package runtime

import "testing"

// Card #487: which lines count as a change while a plan is made.
func TestChangesInPlan(t *testing.T) {
	cfg := &Config{Workspace: t.TempDir()}
	for _, line := range []string{
		"echo x > a.go", "echo x >> a.go", "cat > a.go <<'E'\nx\nE", "sed -i s/a/b/ a.go", "sed -i '' s/a/b/ $f", "touch a", "mkdir a", "mv a b", "cp a b", "rm a", "rm $f",
		"git commit -m x", `git commit -m "$(cat m)"`, "git add .", "git stash", "git checkout -b x", "git push", "git -C x commit", "go test ./... && git commit -am x", "make; rm a", "(cd a && rm b)",
		"echo $(rm a)", "if go test; then git push; fi", "for f in *; do rm $f; done", "bash -c 'rm a'", `sh -c "echo x > a"`, "eval rm a", "bash <<'E'\nrm a\nE", "ls | xargs rm", "ls | xargs -0 rm -f", "ls | xargs -n1 sed -i s/a/b/",
		"find . -name x -delete", "find . -exec rm {} ;", "find $(pwd) -delete", "tee a", "go fmt ./...", "gofmt -w .", "go mod tidy", "go get x", "go -C x generate", "npm --prefix web install", "npm install", "npm ci", "yarn", "pnpm add x", "pip install x",
		"npx prettier --write .", "npx eslint --fix .", "npm run lint -- --fix", "ruff check --fix .", "perl -pi -e s/a/b/ f", "perl -i.bak -e 1 f", "dd if=a of=b", "patch -p1", "nohup rm a", "env X=1 rm a", "sort -o a b", "go env -w X=1",
	} {
		if !changesInPlan(cfg, line, 0) {
			t.Errorf("%q is let through", line)
		}
	}
	for _, line := range []string{
		"go test ./...", "go test -run X ./... 2>&1 | tail -5", "go build ./...", "npm test", "npm run build", "make -n", "make", "cargo test", "pytest -x", "python x.py", "./print.sh", "cd web && npm test", "go vet ./... > /dev/null", "curl -i https://x", "cat $(git ls-files)", "for i in 1 2; do go test ./$i; done",
	} {
		if changesInPlan(cfg, line, 0) {
			t.Errorf("%q is taken for a change", line)
		}
	}
}
