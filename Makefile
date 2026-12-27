.PHONY: build test lint integration data image deploy-check cloud-init-check release-check snapshot banner demo-gif

# The version that the workflows name too: change them together. `go install`
# puts it in bin/, and it then builds with whatever Go is on your PATH, even
# though GoReleaser itself may need a newer one to be compiled.
GORELEASER_VERSION = v2.20.7
GORELEASER = bin/goreleaser

build:
	go build -o bin/costa-rica-mcp ./cmd/costa-rica-mcp

test:
	go test -race ./...

# The Docker image of the remote server. scripts/image-check.sh checks it.
image:
	docker build -t costa-rica-mcp:dev .

# Tries the files of deploy/ here, in containers: the server behind Caddy and
# the update command, and then a first start of a new server.
deploy-check: image
	scripts/deploy-check.sh

cloud-init-check:
	scripts/cloud-init-check.sh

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

# Reads .goreleaser.yaml and builds nothing.
release-check: bin/goreleaser
	$(GORELEASER) check

# Everything a release builds, into dist/ and into Docker, and nothing is
# published.
snapshot: bin/goreleaser
	$(GORELEASER) release --snapshot --clean

# Renders banner.png and banner.es.png from docs/assets/banner.html. It needs
# Chrome.
banner:
	scripts/banner.sh

# Records docs/demo.gif from docs/demo.tape. It needs vhs, and claude signed in.
# Each run asks the model once and Hacienda two or three times.
demo-gif:
	vhs docs/demo.tape
