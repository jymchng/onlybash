GO      ?= go
BIN     ?= ./bin/onlybash
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: all build test lint vet fmt e2e gate run tidy clean install

all: lint test build

build:
	@mkdir -p ./bin
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/onlybash

install:
	$(GO) install -trimpath -ldflags '$(LDFLAGS)' ./cmd/onlybash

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
