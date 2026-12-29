package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewProgram(t *testing.T) {
	path := filepath.Join(t.TempDir(), "onlybash")
	put := func(text string) os.FileInfo {
		t.Helper()
		if err := os.WriteFile(path+".new", []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".new", path); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	p := programFile{path: path, info: put("one")}
	if p.changed() {
		t.Error("the same file is no update")
	}
	put("two")
	if later := time.Now().Add(time.Second); os.Chtimes(path, later, later) != nil || !p.changed() {
		t.Error("an update is not seen")
	}
	if os.Remove(path); p.changed() {
		t.Error("no file is no update")
	}
	if newProgram() {
		t.Error("nobody updated this test")
	}
}

// An installer that keeps each version in a folder of its own moves the link.
func TestNewProgramBehindALink(t *testing.T) {
	dir := t.TempDir()
	for _, v := range []string{"1", "2"} {
		if err := os.MkdirAll(filepath.Join(dir, v), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, v, "onlybash.exe"), []byte("version "+v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	first, link := filepath.Join(dir, "1", "onlybash.exe"), filepath.Join(dir, "link.exe")
	if err := os.Symlink(first, link); err != nil {
		t.Skip("no links here: ", err)
	}
	info, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	if got := linkTo(first, info); got != "" && got != first {
		t.Errorf("no link: %q", got)
	}
	p := programFile{path: first, link: linkTo(link, info), info: info}
	if p.link != link || p.changed() {
		t.Fatalf("%+v", p)
	}
	if err := os.Remove(link); err != nil || p.changed() {
		t.Error("a link that is gone is no update", err)
	}
	second := filepath.Join(dir, "2", "onlybash.exe")
	if err := os.Symlink(second, link); err != nil {
		t.Fatal(err)
	}
	if !p.changed() || p.now() != link {
		t.Error("the new version is not seen")
	}
	if other := linkTo(link, info); other != "" {
		t.Errorf("a link to another program counts: %q", other)
	}
}

// becomeProgram ends the program that calls it, so another one does.
func TestBecomeProgram(t *testing.T) {
	if to := os.Getenv("TEST_BECOME"); to != "" {
		code, err := becomeProgram(to, []string{"-test.run=TestBecomeProgram", "-test.v"})
		if err != nil {
			t.Fatal(err)
		}
		os.Exit(code)
	}
	if os.Getenv("TEST_BECOME_SECOND") == "1" {
		t.Log("the second program")
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	again := filepath.Join(t.TempDir(), "again.sh")
	if err := os.WriteFile(again, []byte("#!/bin/sh\nTEST_BECOME= TEST_BECOME_SECOND=1 exec '"+self+"' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("sh"); err != nil || os.PathSeparator != '/' {
		t.Skip("needs a shell script")
	}
	cmd := exec.Command(self, "-test.run=TestBecomeProgram", "-test.v")
	cmd.Env = append(os.Environ(), "TEST_BECOME="+again)
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "the second program") {
		t.Errorf("%v\n%s", err, out)
	}
	if _, err := becomeProgram(filepath.Join(t.TempDir(), "none"), nil); err == nil {
		t.Error("a program that is not there is no error")
	}
}
