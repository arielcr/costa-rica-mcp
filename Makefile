.PHONY: build test lint data

build:
	go build -o bin/costa-rica-mcp ./cmd/costa-rica-mcp

test:
	go test -race ./...

# Checks formatting too: golangci-lint runs gofumpt.
lint:
	golangci-lint run

# Regenerates the territorial division. It needs pdftotext (poppler) and is run
# by hand when a law changes it, not in CI.
data:
	go run ./scripts/territory
