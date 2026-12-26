.PHONY: build test lint

build:
	go build -o bin/costa-rica-mcp ./cmd/costa-rica-mcp

test:
	go test -race ./...

# Checks formatting too: golangci-lint runs gofumpt.
lint:
	golangci-lint run
