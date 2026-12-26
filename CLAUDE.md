# costa-rica-mcp

Open-source MCP server in Go that gives AI agents official Costa Rican public data: exchange rates, taxpayers, the CABYS catalog, the territorial division and ID formats.

- Design: `docs/specs/2026-12-25-costa-rica-mcp-design.md`. It is the source of truth. If code and design disagree, raise it instead of picking one.
- Plan: `docs/plans/2026-12-25-costa-rica-mcp-plan.md`

## Rules that must never break

- A clear error always beats a plausible wrong number.
- No `float32` or `float64` holds an amount or a rate, tests included.
- "Today" is the date in `America/Costa_Rica`. Input dates are `YYYY-MM-DD` only.
- Every successful result names its source. Every failure is a typed domain error.
- In stdio mode only the protocol writes to stdout.
- Logs never hold parameters, results, IDs, names, IPs or tokens.
- No real person's ID or name in code, fixtures or docs. Public institutions only.
- Hacienda gets at most 2 requests per second with a burst of 4. No configuration raises it.
- The remote server serves no BCCR data unless `--bccr` is set, and that needs the BCCR's authorization.

## Architecture

- Packages live under `internal/`. `.golangci.yml` says which may import which, and `make lint` checks it.
- The domain imports nothing from the project, and adapters are imported only by `internal/cli`.
- An interface is declared by its consumer, and only when a test or a second implementation needs it. There is no `ports` package.
- Adding a tool never touches the server beyond one registration line.

## Go style

- Idiomatic Go, not Java-style. Accept interfaces, return structs.
- No speculative options, helpers or abstractions.
- Comments explain why, not what.
- Wrap errors with context. Pass `context.Context` first, and give every external call a timeout.
- Log with `log/slog` to stderr.

## Testing

- Write the failing test first. Table-driven tests with testify.
- `go test ./...` needs no network. Tests that call real APIs use the `integration` build tag.
- Time comes from `testing/synctest` or an injected `now`, never from real sleeps.
- Run `make lint test` before every commit.

## Repository

- English everywhere, except official names and `README.es.md`. A change to one README goes to the other in the same commit.
- Conventional commits, one logical step each.
- Never commit credentials or local paths.
