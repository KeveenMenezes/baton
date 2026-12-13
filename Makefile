.PHONY: build test vet fmt lint check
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
