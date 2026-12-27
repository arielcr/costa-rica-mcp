# The image of the remote server: the binary and the CA certificates, nothing else.

# It runs on the machine that builds and Go compiles for the target, so no
# platform is emulated.
FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
WORKDIR /src

# In a layer of its own, so that a change of code doesn't download it all again.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd cmd
COPY internal internal
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
	-ldflags "-X github.com/arielcr/costa-rica-mcp/internal/cli.buildVersion=$VERSION" \
	-o /out/costa-rica-mcp ./cmd/costa-rica-mcp

# No HEALTHCHECK: there is nothing here to run one with. A platform asks
# GET /healthz itself.
FROM scratch
LABEL org.opencontainers.image.title="costa-rica-mcp" \
	org.opencontainers.image.description="Unofficial MCP server for Costa Rican public data" \
	org.opencontainers.image.source="https://github.com/arielcr/costa-rica-mcp" \
	org.opencontainers.image.licenses="MIT"
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/costa-rica-mcp /costa-rica-mcp
# By number: scratch has no user names, and a platform can see that it isn't root.
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/costa-rica-mcp"]
CMD ["serve", "--addr", ":8080"]
