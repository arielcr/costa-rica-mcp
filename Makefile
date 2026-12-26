.PHONY: build test lint integration data image release-check snapshot

# Keep in step with the version in .github/workflows/. GoReleaser is installed
# into bin/ and run from there, so a snapshot builds the binaries with the Go
# on your PATH, as the release workflow does, and not with the Go that
# GoReleaser itself needs.
GORELEASER_VERSION = v2.20.7
GORELEASER = bin/goreleaser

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

bin/goreleaser: Makefile
	GOBIN=$(CURDIR)/bin go install github.com/goreleaser/goreleaser/v2@$(GORELEASER_VERSION)

# Checks .goreleaser.yaml.
release-check: bin/goreleaser
	$(GORELEASER) check

# Builds a release into dist/ without publishing anything. It needs Docker, for
# the images.
snapshot: bin/goreleaser
	$(GORELEASER) release --snapshot --clean
