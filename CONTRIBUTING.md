# Contributing

Issues and pull requests are welcome. The [design](docs/specs/2026-12-25-costa-rica-mcp-design.md) is the source of truth: if the code and the design disagree, say so in the issue instead of picking one. [How it works](docs/how-it-works.md) is the short tour, and [Adding a tool](docs/adding-a-tool.md) walks through a change.

## What you need

- [Go](https://go.dev/dl/) 1.26 or later.
- [golangci-lint](https://golangci-lint.run) 2.x, for `make lint`. CI uses 2.14.0.
- Docker, to build the image and for `make snapshot`. `scripts/image-check.sh` also needs `curl` and `jq`.
- `pdftotext`, from poppler, only to regenerate the territorial data.
- Chrome, and VHS, only for [the README's pictures](#the-readmes-pictures).

No token or account is needed to build or test.

## Make targets

| Command | What it does |
|---|---|
| `make build` | Builds `bin/costa-rica-mcp` |
| `make test` | Runs the tests with the race detector |
| `make lint` | Runs golangci-lint, which also checks the formatting and which package imports which |
| `make integration` | Runs the tests that call the real APIs |
| `make image` | Builds the Docker image of the remote server. Then `scripts/image-check.sh` checks it |
| `make release-check` | Checks `.goreleaser.yaml`. It installs GoReleaser into `bin/` first |
| `make snapshot` | Builds everything a release does, into `dist/` and Docker, and publishes nothing. It needs Docker |
| `make data` | Regenerates the territorial division |
| `make banner` | Renders the banner of each README |
| `make demo-gif` | Records the README's GIF |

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
- English everywhere, except official names and `README.es.md`.
- [README.md](README.md) and [README.es.md](README.es.md) say the same in two languages. A change to one goes to the other in the same commit. The Spanish one says "usted", and it is written, not translated word for word.
- [Conventional commits](https://www.conventionalcommits.org), one logical step each.

## Data rules

- **No real person's ID or name** in code, fixtures or docs. The only real IDs are cédulas jurídicas of public institutions, such as the BCCR (4-000-004017) and the Universidad de Costa Rica (4-000-042149): they are public by law and aren't personal data. Never use the ID of a person or of a private company.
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
5. Update the row of the territorial division in both READMEs, in "Sources and dates" and in "Fuentes y fechas", and the changelog.

The program adds districts, and renames any place, a canton or a province too. Adding a canton or a province, or removing a place, needs code.

## The README's pictures

`make banner` renders [`docs/assets/banner.html`](docs/assets/banner.html) with Chrome, once in each language: `banner.png` for README.md and `banner.es.png` for README.es.md. It downloads the fonts. `banner.png` is also the repository's social preview, which is uploaded by hand in its settings.

`make demo-gif` records [`docs/demo.tape`](docs/demo.tape) with [VHS](https://github.com/charmbracelet/vhs). It types into a real session of Claude Code, so it needs `claude`, signed in, and it sends two or three requests to Hacienda. The tape hides your email, organization, plan and path. Before you commit the GIF, look at every frame for anything else about you, and check the answer: the model's words change each time.

The banner quotes that session. If the GIF changes, change `banner.html` too, the alt texts of both READMEs, and the answer that README.es.md quotes.

## Releasing

A release is the owner's call. Pushing a `v*.*.*` tag starts [the release workflow](.github/workflows/release.yml), which publishes the images, then the GitHub release with its archives, then the Homebrew cask.

v0.1.0 is older than this workflow, so it has no archives, cask or image.

Once pushed, a version tag stays where it is. The Go module proxy keeps the code that it first saw under a version, and sum.golang.org keeps its checksum, so a tag that moves gives `go install` the old code or a checksum error. A mistake is fixed by the next patch version.

### Before the first release

- `arielcr/homebrew-tap`, the repository of the tap, is there.
- The repository secret `HOMEBREW_TAP_GITHUB_TOKEN` is what lets the workflow write the cask to the tap, which the workflow's own token can't do. Make it a fine-grained token that sees `arielcr/homebrew-tap` and nothing else, with read and write access to Contents, and write down the day it expires. Before publishing, the workflow only finds a token that is missing, expired or revoked: the tap is public, so any valid one passes. That it can write is for you to check.

`ghcr.io` needs no secret: the workflow uses its own `GITHUB_TOKEN`.

Try the first release as a candidate, such as `v0.2.0-rc1`, with its own section in the changelog. It runs the whole workflow and creates the package on ghcr.io, so you can make the package public before the README announces `docker run`, and it leaves `latest` and the cask alone.

### Steps

The commands below release 0.2.0: change the number to yours.

1. Give the changelog its section for the release. Turn `## [Unreleased]` into `## [0.2.0] - ` followed by today's date, as `YYYY-MM-DD`, and start a new, empty `## [Unreleased]` over it. GitHub shows that section as the release notes, and a tag without one publishes nothing, a candidate's tag included.
2. For the first final release with binaries only, and not for its candidate, make the documents say that it exists. When all of it is done, the grep below comes back empty:

   - `README.md`, Installation: take "(next release)" off the headings, and the sentence that says the other ways come with the next release.
   - `README.md`, "Run the server yourself": remove what says that `serve` is not in v0.1.0 or has to be built from `main`.
   - `README.md`, Roadmap: remove the bullet about Homebrew, binaries to download and the Docker image.
   - `README.es.md`: the same three places, "Instalación", "Correr el servidor por su cuenta" and "Próximos pasos".
   - `docs/deployment.md`: remove the sentence about v0.1.0, and use the published image, `ghcr.io/arielcr/costa-rica-mcp`, where the guide builds one and names its own.

   ```sh
   grep -rn -e 'next release' -e 'not in v0.1.0' -e "isn't in the v0.1.0" -e '@main' -e 'binaries to download' -e 'docker build' -e 'próxima versión' -e 'no está en v0.1.0' -e 'binarios para descargar' README.md README.es.md docs/*.md
   ```

3. Try it on your computer with `make lint test release-check snapshot`. Docker has to be running, and nothing is published.
4. Run `scripts/release-notes.sh v0.2.0` and read what it prints: that is what the release page will say.
5. Merge, wait for CI on `main`, then tag that commit and push the tag.
6. Check the release page, the cask in the tap and `docker buildx imagetools inspect ghcr.io/arielcr/costa-rica-mcp:v0.2.0`.

A tag with a suffix, such as `v0.2.0-rc1`, makes a prerelease: it moves neither the image's `latest` nor the cask.

### After the first release

The candidate counts as the first release here. Open the package `costa-rica-mcp` in your GitHub packages. Check that it is linked to this repository and set its visibility to public. Then `docker pull` it while logged out of ghcr.io.

### When a release fails

If the fix needs a change in the repository, release the next patch version: never move the tag.

| What failed | What is public | What to do |
|---|---|---|
| The tests, the image check, the token check or the registry login | Nothing | Fix the secret or wait out the outage, then "Re-run failed jobs" |
| The release notes | Nothing | A re-run reads the same changelog, the tag's. Fix it and release the next patch version |
| The images | No release and no cask. `v0.2.0` and `latest` are pushed one by one, so one can be there without the other | Re-run |
| The GitHub release | The images, `latest` included | Re-run. It pushes the images again, continues the draft release and replaces the files that got there. If you give up on the version, delete the draft by hand |
| The push of the cask | The images and the release | Do not re-run: it would start a second release for the same tag. Download the artifact `costa-rica-mcp-cask` from the run and commit it to `arielcr/homebrew-tap` as `Casks/costa-rica-mcp.rb` |
