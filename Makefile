GO      ?= go
BIN     ?= ./bin/onlybash
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)
# One release recipe everywhere (PRD-036): stripped, trimmed and
# deterministic, so the Makefile, goreleaser and CI build the same bytes.
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)
GOFLAGS_BUILD := -trimpath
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
