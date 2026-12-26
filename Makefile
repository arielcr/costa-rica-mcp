.PHONY: build test lint integration data image

build:
	go build -o bin/costa-rica-mcp ./cmd/costa-rica-mcp

test:
	go test -race ./...

# The Docker image of the remote server. scripts/image-check.sh checks it.
image:
	docker build -t costa-rica-mcp:dev .

# Calls the real APIs, with one request per test. -v shows why one was skipped.
integration:
	go test -tags integration -count=1 -v -run Integration ./...

# Checks formatting too: golangci-lint runs gofumpt.
lint:
	golangci-lint run

# Regenerates the territorial division. It needs pdftotext (poppler) and is run
# by hand when a law changes it, not in CI.
data:
	go run ./scripts/territory
