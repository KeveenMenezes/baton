.PHONY: build test vet fmt lint check release-check snapshot linux-clean
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

build:
	go build -ldflags "-X github.com/KeveenMenezes/baton/internal/cli.Version=$(VERSION)" -o bin/baton ./cmd/baton

test:
	go test -race ./...

vet:
	go vet ./...

fmt:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

lint:
	@if command -v golangci-lint >/dev/null; then golangci-lint run; else go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest run; fi

check: fmt vet test lint

GORELEASER ?= $(shell command -v goreleaser 2>/dev/null || echo go run github.com/goreleaser/goreleaser/v2@latest)

release-check:
	$(GORELEASER) check

snapshot:
	$(GORELEASER) release --snapshot --clean

# The clean Linux account (docs/linux-clean.md): binaries cross-compiled for the container's architecture, an image
# with only them + tmux + git, the cycle run on tmux and on none.
LINUX_ARCH ?= $(shell docker info --format '{{.Architecture}}' 2>/dev/null | sed -e 's/aarch64/arm64/' -e 's/x86_64/amd64/')

linux-clean:
	CGO_ENABLED=0 GOOS=linux GOARCH=$(LINUX_ARCH) go build -ldflags "-X github.com/KeveenMenezes/baton/internal/cli.Version=$(VERSION)" -o test/linux-clean/bin/baton ./cmd/baton
	CGO_ENABLED=0 GOOS=linux GOARCH=$(LINUX_ARCH) go build -o test/linux-clean/bin/claude ./internal/e2e/testdata/fakeclaude
	docker build -q -f test/linux-clean/Dockerfile -t baton-linux-clean .
	docker run --rm baton-linux-clean
