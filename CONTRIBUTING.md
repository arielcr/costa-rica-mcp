# Contributing

Issues and pull requests are welcome. The [design](docs/specs/2026-12-25-costa-rica-mcp-design.md) is the source of truth: if the code and the design disagree, say so in the issue instead of picking one. [How it works](docs/how-it-works.md) is the short tour, and [Adding a tool](docs/adding-a-tool.md) walks through a change.

## What you need

- [Go](https://go.dev/dl/) 1.26 or later.
- [golangci-lint](https://golangci-lint.run) 2.x, for `make lint`. CI uses 2.14.0.
- Docker, `curl` and `jq`, only to build and check the image.
- `pdftotext`, from poppler, only to regenerate the territorial data.

No token or account is needed to build or test.

## Make targets

| Command | What it does |
|---|---|
| `make build` | Builds `bin/costa-rica-mcp` |
| `make test` | Runs the tests with the race detector |
| `make lint` | Runs golangci-lint, which also checks the formatting and which package imports which |
| `make integration` | Runs the tests that call the real APIs |
| `make image` | Builds the Docker image of the remote server. Then `scripts/image-check.sh` checks it |
| `make data` | Regenerates the territorial division |

Run `make lint test` before every commit.

## Tests

Write the failing test first. Tests are table-driven, with testify, and fakes sit at the interfaces. There are two kinds.

**The ordinary ones** need no network. Adapters are tested against recorded answers. Time comes from `testing/synctest` or from an injected `now`, never from a real sleep. A golden file holds the tools' names, descriptions and schemas: after a change to them, run `go test ./internal/cli -update` and read the diff. It doesn't hold the server's instructions, errors, hints or notes.

**The integration ones** have the `integration` build tag and call the real Hacienda and BCCR, with one request each. The BCCR ones are skipped without `BCCR_TOKEN`. Don't run them in a loop: Hacienda blocks an IP that asks too much.

A [workflow](.github/workflows/integration.yml) runs them every Monday, never on a push. It has no BCCR token, so only Hacienda is asked. The test of Hacienda's rate history is skipped while the endpoint gives no rates, and fails on purpose when it first answers, so that someone records the answer.

## Conventions

[CLAUDE.md](CLAUDE.md) has the rules in full. In short:

- A clear error always beats a plausible wrong number.
- No `float32` or `float64` holds an amount or a rate, tests included.
- Idiomatic Go. An interface is declared by its consumer, and only when a test or a second implementation needs it. No speculative options or helpers.
- Comments explain why, not what.
- Logs never hold parameters, results, IDs, names, clients' IP addresses or tokens. In stdio mode, only the protocol writes to stdout.
- English everywhere, except official names and the README's "En español" section.
- [Conventional commits](https://www.conventionalcommits.org), one logical step each.

## Data rules

- **No real person's ID or name** in code, fixtures or docs. Public institutions only, such as the BCCR (4-000-004017).
- A made-up cédula with a valid format could be someone's. Use the volume 9876, such as `1-9876-0543`, which the Registro Civil is centuries from reaching, or the entry 0000. A made-up DIMEX is a 1 and zeros.
- Never commit a credential or a local path.

## Fixtures

The recorded answers are in the `testdata` folder of each adapter, and its `README.md` says where each one comes from and when: [Hacienda](internal/adapter/hacienda/testdata/README.md), [BCCR](internal/adapter/bccr/testdata/README.md). One that is written by hand is labeled as synthetic.

[`scripts/capture-fixtures.sh`](scripts/capture-fixtures.sh) records Hacienda's again. It makes seven requests to the real API and stops at the first unexpected status.

## The territorial data

[`internal/territory/data/territory.json`](internal/territory/data/territory.json) is built into the binary. `make data` regenerates it, by hand, when a law changes a province, canton or district. It isn't run in CI.

The program in [`scripts/territory`](scripts/territory) downloads the official publications, checks their SHA-256, reads the decree with `pdftotext` and applies [`amendments.json`](scripts/territory/amendments.json), which is written by hand with one entry per law.

To add a law that creates a district or renames a place:

1. If its gazette is new, add it to `documents` in [`scripts/territory/main.go`](scripts/territory/main.go): title, publication date, URL and the SHA-256 of the PDF (`shasum -a 256 file.pdf`). The decree stays first.
2. Add the law to `amendments.json`: its name, publication date, the URL of that document, and `add` or `rename` by code. Update `checked` too, with the day and what you compared the result with.
3. Run `make data`.
4. Run `go test ./...` and update what the law changes: the counts, the laws, the documents, their dates and the day checked, in [`territory_test.go`](internal/territory/territory_test.go), [`find_territory_test.go`](internal/tools/find_territory_test.go) and [`parse_test.go`](scripts/territory/parse_test.go).
5. Update the row of the territorial division in the README's "Sources and dates", and the changelog.

The program adds districts, and renames any place, a canton or a province too. Adding a canton or a province, or removing a place, needs code.
