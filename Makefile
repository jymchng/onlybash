GO      ?= go
BIN     ?= ./bin/onlybash
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)
# One release recipe everywhere (PRD-036): stripped, trimmed and
# deterministic, so the Makefile, goreleaser and CI build the same bytes.
#
# This is the one place for the flags. scripts/binary-size.sh and CI build with
# `make build`; .goreleaser.yml, which cannot read them, repeats them, and
# TestReleaseFlags (cmd/onlybash) compares the two.
STRIP ?= -s -w
# Go starts each function at a multiple of 32 bytes on amd64; 16 leaves less
# empty space between them.
LDFLAGS := $(STRIP) -funcalign=16 -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)
# Packages that work when the program starts, on settings and files, or around
# another process: nothing is inlined in them, which makes the file smaller.
# None that a request, a streamed answer or a redraw goes through often belongs
# here: measure first (PRD-036, "Build flags that make it smaller").
NOT_INLINED := cmd/onlybash internal/account internal/agentdefs \
	internal/auth internal/changelog \
	internal/config internal/crash internal/ctlsock internal/daemon internal/disk \
	internal/envvar internal/export internal/fabric internal/frontmatter internal/hooks internal/importing \
	internal/lsp internal/netenv internal/pin internal/plugins internal/pullrequest internal/sandbox internal/rmcheck internal/rulecheck internal/memory \
	internal/remote internal/schedule internal/skills internal/teamtask internal/update \
	internal/workflow internal/workflow/goalflow internal/workflow/saved \
	internal/workflow/script internal/workflow/script/engine internal/worktree
# The JavaScript of workflow scripts, which runs in a process of its own
# (PRD-081), and what waits for a server on the network: NATS and Postgres.
# Then packages of the standard library that read settings, certificates and
# files, or prepare a pattern before its first use, and the keys and signatures
# of a new connection: the arithmetic below them (crypto/internal/...) and what
# runs for each request (crypto/tls) stay as the compiler wants them.
NOT_INLINED_MODULES := github.com/dop251/goja/... github.com/dlclark/regexp2/v2/... \
	golang.org/x/text/... github.com/nats-io/... github.com/klauspost/... \
	github.com/lib/pq/... archive/tar crypto/ecdh crypto/ecdsa crypto/ed25519 \
	crypto/elliptic crypto/hpke crypto/rsa crypto/x509/... database/sql encoding/asn1 \
	encoding/gob encoding/pem flag html image/... log/... math/big mime/... \
	net/http/httputil os/exec os/signal os/user regexp/syntax text/tabwriter \
	text/template/... vendor/golang.org/x/crypto/cryptobyte/...
GOFLAGS_BUILD := -trimpath $(foreach p,$(NOT_INLINED),-gcflags=github.com/jymchng/onlybash/$(p)=-l) $(foreach p,$(NOT_INLINED_MODULES),-gcflags=$(p)=-l)
CGO_ENABLED ?= 0

.PHONY: all build test lint vet fmt e2e gate run tidy clean install

all: lint test build

build:
	@mkdir -p ./bin
	CGO_ENABLED=$(CGO_ENABLED) $(GO) build $(GOFLAGS_BUILD) -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/onlybash

install:
	CGO_ENABLED=$(CGO_ENABLED) $(GO) install $(GOFLAGS_BUILD) -ldflags '$(LDFLAGS)' ./cmd/onlybash

test:
	$(GO) test -race -count=1 ./...

e2e:
	$(GO) test -race -count=1 -tags e2e ./test/e2e/...

gate:
	./scripts/model-gate.sh

lint: vet
	@out=$$(gofmt -l . 2>/dev/null | grep -v '^vendor/' || true); \
	if [ -n "$$out" ]; then echo "gofmt needed on:"; echo "$$out"; exit 1; fi
	$(GO) build ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w .

run:
	$(GO) run ./cmd/onlybash server

tidy:
	$(GO) mod tidy

clean:
	rm -rf ./bin ./dist
