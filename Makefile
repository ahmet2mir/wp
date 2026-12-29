VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/ahmet2mir/wp/internal/cli.Version=$(VERSION)
PREFIX  ?= $(HOME)/.local

.PHONY: build test lint install completion

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/wp .

test:
	go test -race ./...

lint:
	gofmt -l . | (! grep .) && go vet ./...

install: build
	install -Dm755 bin/wp $(PREFIX)/bin/wp

completion: build
	@echo 'source <(wp completion bash)   # add to ~/.bashrc'

GORELEASER ?= goreleaser

.PHONY: release-check snapshot
release-check:
	$(GORELEASER) check

snapshot:
	$(GORELEASER) release --snapshot --clean
