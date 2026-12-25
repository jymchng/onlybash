package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// notLinked are packages that were taken out of the binary because it needs
// nothing of them, with what to use instead (PRD-036, "What takes the room").
var notLinked = map[string]string{
	"net/http/pprof":                       "chi's middleware package links it: write the few lines you need",
	"expvar":                               "chi's middleware package links it: write the few lines you need",
	"archive/zip":                          "it links compress/flate's writer; only internal/update on Windows reads zip",
	"github.com/nats-io/nats.go/jetstream": "nats.go has its own JetStream calls, which are linked anyway",
	"html/template":                        "build the text with fmt or strings",
}

func TestNotLinkedAgain(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", ".")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64")
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("go list: %v", err)
	}
	for _, p := range strings.Fields(string(out)) {
		if why, ok := notLinked[p]; ok {
			t.Errorf("%s is in the binary again: %s; see who with: go mod why %s", p, why, p)
		}
	}
}
