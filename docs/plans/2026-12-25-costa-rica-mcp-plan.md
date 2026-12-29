# costa-rica-mcp Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. **Stop after each milestone** and wait for the author's review.

**Goal:** Build an MCP server in Go that gives AI agents official Costa Rican public data (exchange rates, taxpayers, CABYS, territorial division, ID formats), over stdio and as a remote connector.

**Architecture:** Typed tools depend on small interfaces declared where they are used. Adapters for Hacienda and the BCCR sit behind one HTTP client that owns the rate limit, retries and pauses. Caching wraps each source. A rates service owns the source chain, the date rule and the conversion. One binary serves stdio and stateless Streamable HTTP.

**Tech Stack:** Go 1.26, `modelcontextprotocol/go-sdk` v1.9.1, `shopspring/decimal` v1.6.0, cobra v1.10.2, `golang.org/x/time`, `x/sync`, `x/text`, testify v1.12.1, Docker, GoReleaser v2.20.7.

**Spec:** `docs/specs/2026-12-25-costa-rica-mcp-design.md`. Section numbers below refer to it.

## Global Constraints

- Module path `github.com/arielcr/costa-rica-mcp`. `go.mod` says `go 1.26.0`, and CI uses the latest 1.26.x.
- `domain` imports nothing from the project. `rates` and `territory` import only `domain`. `tools` never imports an adapter. Adapters are imported only by `cli`. `depguard` checks it.
- An interface is declared by its consumer, and only when a test or a second implementation needs it. No `ports` package.
- No `float32` or `float64` holds an amount or a rate, tests included.
- "Today" is the date in `America/Costa_Rica`. Input dates are `YYYY-MM-DD` only.
- Fixed lists of the whole call are enums in the schema. Everything inside `items`, and every other limit, is checked by the tool.
- Every successful result has a `source`. Every failure is a `domain.Error` with one of the kinds in 4.2.
- 2 requests per second to Hacienda with a burst of 4, never raised by configuration. BCCR: 1 per second.
- Only a 429 pauses a host (10 minutes). Everything else pauses one endpoint (60 seconds).
- In stdio mode only the protocol writes to stdout. Logs use `log/slog` on stderr and never hold parameters, results, IDs, names, IPs or tokens.
- No real person's ID or name in code, fixtures or docs. Public institutions only, such as `4-000-004017` (BCCR).
- `go test ./...` needs no network. Tests that call real APIs use the `integration` build tag.
- Time in tests comes from `testing/synctest` or an injected `now`, never from real sleeps.
- Everything in the repository is in English, except official names and `README.es.md`.
- Conventional commits, one per task unless a step says otherwise. Run `make lint test` before each.
- Creating the GitHub repository, pushing, tagging, deploying, creating tokens and publishing to the MCP registry need the author's approval first.

## Closing a milestone

The controller does this after the last task and before stopping, not a subagent.

1. Review the whole branch of the milestone, and fix what it finds.
2. **If the milestone added tools, try them in a real Claude Code session.** Build the binary, register it with `claude mcp add` (local scope) in a temporary project, and ask two or three questions as a person would, in Spanish too. The session has this server and nothing else: no web search, web fetch, shell or other MCP server (`--tools "" --strict-mcp-config`). Keep which tools the model called, with which input, and its answers. A question that no tool answers must end in "I can't look that up", not in an answer from memory. If it picks the wrong tool or misreads a result, fix the description, update the golden file and ask again. Remove the registration at the end.
3. Report to the author: what was built, the decisions, the files to read, the deviations, and the questions with their tool calls and answers.
4. Merge the branch into `main` only after the author's review.

## Review Focus

Inputs the spec implies but doesn't spell out, most likely first. Each has a test in the task named.

1. **One source is down and the other has no rate for the date.** The answer is `source_unavailable`, not `not_found`, because the source that is down might have it (Task 12).
2. **Text pasted from a document or a Mac:** `4‑000‑004017` with non-breaking hyphens or spaces, and `San José` with decomposed accents. Both work as if typed (Tasks 3 and 4).
3. **A batch that repeats dates or `ref`s.** Results keep the order of the request, and a repeated date makes one request (Task 13).
4. **A range that ends today while history is down.** The call fails, instead of returning today alone as if it were the whole range (Task 12).
5. **The client closes stdin or is killed.** The process exits with code 0 and leaves nothing running (Task 5).

## File Structure

```
cmd/costa-rica-mcp/main.go            calls cli.Execute
internal/domain/                      date.go money.go rate.go source.go errors.go nationalid.go
                                      taxpayer.go cabys.go indicator.go
internal/territory/                   territory.go search.go data/territory.json
internal/rates/                       source.go service.go window.go convert.go
internal/tools/                       tool.go schema.go, then one file per tool
internal/cache/                       store.go rates.go lookups.go
internal/upstream/                    client.go pause.go errors.go
internal/adapter/hacienda/            hacienda.go rates.go taxpayer.go cabys.go testdata/
internal/adapter/bccr/                bccr.go rates.go indicators.go testdata/
internal/server/                      server.go middleware.go http.go inbound.go
internal/config/config.go
internal/cli/                         root.go stdio.go serve.go wire.go testdata/tools.golden.json
scripts/territory/                    main.go parse.go amendments.json testdata/
scripts/capture-fixtures.sh
```

---

# Milestone 1: skeleton and offline tools

### Task 1: Project skeleton

**Files:** Create `go.mod`, `cmd/costa-rica-mcp/main.go`, `internal/cli/root.go`, `internal/cli/root_test.go`, `Makefile`, `.golangci.yml`, `.github/workflows/ci.yml`, `.github/dependabot.yml`, `.gitignore`, `LICENSE`, `CLAUDE.md`, `README.md`.

**Interfaces:** Produces `cli.Execute() int`, `cli.run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int` and the package variable `cli.buildVersion`, set by the linker.

- [ ] **Step 1: Failing test**

```go
func TestVersionCommand(t *testing.T) {
	var out bytes.Buffer
	code := run(t.Context(), []string{"version"}, strings.NewReader(""), &out, io.Discard)
	assert.Equal(t, 0, code)
	assert.Regexp(t, `^costa-rica-mcp \S+\n$`, out.String())
}
```

- [ ] **Step 2: Run it.** `go test ./internal/cli` fails to build: `run` is undefined.
- [ ] **Step 3: Implement** with cobra. The version falls back to the module version, then `dev`. Usage errors exit with 2. `main.go` imports `time/tzdata`.
- [ ] **Step 4: Tooling.** `Makefile` has `build`, `test` (`go test -race ./...`) and `lint`. Later tasks add `data`, `capture-fixtures` and `integration` with the scripts they run. `.golangci.yml` starts from wp-agent's linters (errcheck, errorlint, gosec, govet, misspell, revive, staticcheck, unparam, gofumpt) and adds `depguard` with the import rules in Global Constraints. CI has `lint` and `test` jobs with the same pinned SHAs as [wp-agent](https://github.com/arielcr/wp-agent)'s. `.gitignore` covers `bin/`, `dist/`, `.DS_Store`, `.superpowers/`, `.claude/settings.local.json` and `.claude/*.lock`.
- [ ] **Step 5: `CLAUDE.md`**, in the shape of wp-agent's: pointers to the spec and this plan, "Rules that must never break" (a clear error over a plausible wrong number, no floats for money, Costa Rica dates, stdout is the protocol's, no personal data in logs or fixtures, the Hacienda limit, BCCR off on the remote), architecture, Go style, testing, repository. Under 60 lines. The README says what the project is, that it is unofficial, and that it is under construction.
- [ ] **Step 6: Verify.** `make lint test build` passes and `bin/costa-rica-mcp version` prints a version.
- [ ] **Step 7: Commit** `chore: set up the project`.

### Task 2: Dates, sources and errors

**Files:** Create `internal/domain/date.go`, `source.go`, `errors.go` and their tests.

**Interfaces:** Produces

```go
type Date struct{ Year int; Month time.Month; Day int }
func ParseDate(s string) (Date, error)         // *Error, invalid_input
func DateOf(t time.Time) Date                  // the date in America/Costa_Rica
func (d Date) String() string                  // 2026-03-16; also MarshalText
func (d Date) AddDays(n int) Date
func (d Date) Compare(o Date) int
func (d Date) DaysUntil(o Date) int
func Location() *time.Location

type Source struct {                           // JSON names as in 4.1
	Name, Reference, URL string
	AsOf        *Date
	AsOfNote    string
	RetrievedAt time.Time                      // marshaled in Costa Rica time. For embedded data, when it was last checked
}

type ErrorKind string                          // the six kinds of 4.2, as Kind* constants
type Error struct{ Kind ErrorKind; Message, Source string; RetryAfter time.Duration }
func (e *Error) Error() string
func KindOf(err error) ErrorKind               // KindInternal when err isn't an *Error
```

- [ ] **Step 1: Failing tests**, table-driven:
  - `TestParseDate`: `2026-03-16` works. `16/03/2026`, `2026-3-16`, `2026-02-30`, `hoy`, an empty string and `2026-03-16T00:00:00Z` give `invalid_input`, with a message that contains `YYYY-MM-DD`.
  - `TestDateOf`: `2026-12-26T00:59:00Z` is `2026-12-25`. `2026-12-26T06:00:00Z` is `2026-12-26`. The same with `time.Local` set to `Asia/Tokyo`.
  - `TestDateArithmetic`: 2026-12-31 plus 1 day, 2028-02-28 plus 1 day, `DaysUntil` across a year.
  - `TestKindOf`: a wrapped `*Error` keeps its kind, and `errors.New("x")` is `internal`.
- [ ] **Step 2: Run them.** They fail to build.
- [ ] **Step 3: Implement.** `Error()` returns the message only.
- [ ] **Step 4: Verify.** `go test ./internal/domain` passes.
- [ ] **Step 5: Commit** `feat(domain): add Costa Rica dates, sources and typed errors`.

### Task 3: National IDs

**Files:** Create `internal/domain/nationalid.go`, `nationalid_test.go`.

**Interfaces:** Produces

```go
type IDType string // "fisica" (01), "juridica" (02), "dimex" (03), "nite" (04)
func (t IDType) Code() string
type IDCheck struct {
	Normalized string   // empty if it fits no type
	Written    string   // the ID as written without separators, only when it differs from Normalized
	Types      []IDType // every type the format fits, física first
	Notes      []string
	Reason     string   // why it fits none
}
func CheckID(raw string) IDCheck
func LookupNumber(raw string) (string, error) // digits for a lookup, or invalid_input or not_supported
```

- [ ] **Step 1: Failing test `TestCheckID`:**

| Input | Normalized | Types |
|---|---|---|
| `1-9876-0543` | `198760543` | fisica |
| `01-9876-0543` | `198760543`, with `0198760543` in `Written` | fisica, and a note about the leading zero |
| `0198760543` | the same | fisica, juridica, nite, with the same note and one that says why the other two are listed |
| `4-000-004017`, and the same with U+2011 or U+2013 dashes, or with non-breaking spaces | `4000004017` | juridica, nite, and a note that the format can't tell them apart |
| `3-101-a00001` | `3101A00001` | juridica |
| `100000000000` | same | dimex |
| `012345678901` | empty | none |
| `1-234-0` | empty | none. The reason shows `1-0234-0000` |
| `3-101-0000` | empty | none. The reason says first that a cédula jurídica has 10 characters, then shows `3-0101-0000` |
| `3-101-90000`, `3-10-120000`, `1-12345-0567`, `100-040000`, `100 040000`, `3101-90000`, `3-101-90-000`, `2-100-042-005` | empty | none, because of where the separators are |
| `2-100-0042005`, `2-0100-042005`, `1-9876-054321`, `2-1000042005` | empty | none, for the same reason. They aren't a DIMEX |
| `1 9876 0543`, `19876-0543`, `1-98760543`, `4 - 000 - 004017`, `4000-004017`, `4-000004017`, `1000 0000 0000` | the digits | as without separators |
| `198760543; DROP`, `١٢٣٤٥٦٧٨٩`, empty, `---`, 41 characters, 200 digits | empty | none |

- [ ] **Step 2: Failing test `TestLookupNumber`:** `4-000-004017` gives `4000004017`. `01-9876-0543` gives `198760543`. `3-101-A00001` gives `not_supported` with "Not supported by Hacienda's lookup yet". `3-101-0000` and `abc` give `invalid_input`.
- [ ] **Step 3: Implement.** Only ASCII digits and letters count. Input over 40 bytes is rejected before anything else.
- [ ] **Step 4: Verify** with `go test ./internal/domain`.
- [ ] **Step 5: Commit** `feat(domain): validate national IDs by format`.

### Task 4: Territorial division

**Files:** Create `scripts/territory/main.go`, `parse.go`, `parse_test.go`, `amendments.json`, `testdata/decree-excerpt.txt`; `internal/territory/territory.go`, `search.go`, `data/territory.json` and tests.

**Interfaces:** Produces

```go
type Level string // "province", "canton", "district"
type Place struct {
	Level   Level
	Code    string   // 1, 3 or 5 digits
	Name    string
	Aliases []string
	Path    []string // province, canton, district names down to this one
	Children []Ref   // Ref{Code, Name}
	Law     *Law // the law that created or renamed it, if any
}
type Law struct{ Name string; Published domain.Date; URL string }
type Document struct{ Title string; Published domain.Date; URL, SHA256 string }
type Query struct{ Text string; Level Level; Within string }
type Result struct{ Places []Place; Total int; Truncated bool; Notes []string }
func Load() (*Dataset, error)
func (d *Dataset) Find(q Query) (Result, error)
func (d *Dataset) Source() domain.Source
```

- [ ] **Step 1: Failing parser test** on an excerpt of the decree's text with the canton of Barva, `205 06: SAN JOSÉ:` (the source has a stray colon) and a vacant code (`desierto`). Expected: 7 districts in Barva, `San José` for 205 06, no entry for the vacant one. The method is in `bin/extract-dta-2025.py` of the author's Checkout plugin: port the idea and its proper-case exceptions, not the code.
- [ ] **Step 2: Implement the generator.** `make data` downloads both PDFs into a temporary directory and stops if a SHA-256 differs:
  - decree: `99242d20b0b66282b3e097008464a86c6c3838304fefad166ca558759965aff6`
  - Alcance 69: `d986c5b6b61246a89bb9a32be2053ac66e134ccce10d59d65bbdf81221b8bd5c`

  It runs `pdftotext -layout`, parses, applies `amendments.json` (add 50405 Pijije, Ley 10688; add 60310 Cabagra, Ley 10709; rename 30403 to Pejivalle, Ley 10694), adds the aliases of section 6 and writes `territory.json` with the documents and the `checked` date. That date is typed in `amendments.json` by whoever looks for later laws, so running the script twice changes nothing. Alcance 69 is only checked, since its laws are typed by hand.
- [ ] **Step 3: Failing dataset test:** 7 provinces, 84 cantons and 494 districts; codes are unique and match their level's length; each amendment is present with its law; `30403` is `Pejivalle` with alias `Pejibaye`; there are two documents, each with URL, SHA-256 and publication date.
- [ ] **Step 4: Failing search test `TestFind`:**

| Query | Expected |
|---|---|
| `Barva`, level canton | 1 place, code `402`, 7 children from `Barva` to `Puente Salas` |
| `Barva` | canton 402 and district 40201 |
| `san jose`, `SAN JOSÉ`, and `San José` with a decomposed accent | same result, province 1 first |
| `Pejibaye` | district of Pérez Zeledón and Pejivalle |
| `Guadalupe` | 3 places, with 30106 `Guadalupe o Arenilla` |
| `San Francisco` | includes 30105 `Aguacaliente o San Francisco` |
| `Carmen` within `San José` | works, uses the province, and a note says so |
| within `San José`, no text | the province's cantons |
| `50405` | Pijije, with Ley 10688 |
| empty query | 7 provinces |
| level canton, no text | the first 25 of 84, `Total: 84`, truncated |
| level district within `San José`, no text | the first 25 of the province's 123, truncated |
| `Barv` | partial match |
| `...` or `   ` with a level | `invalid_input` |
| `Xyz` | `not_found` |
| within `San Rafael` | the canton 405, because a parent is a province or a canton |
| within `San R` | `invalid_input` that lists San Ramón and San Rafael |

- [ ] **Step 5: Implement the search.** Normalize with NFD, drop combining marks, fold case and collapse spaces. Results are ordered by level, then code, with at most 25.
- [ ] **Step 6: Verify.** `make data` twice leaves `git diff` empty. `go test ./internal/territory ./scripts/...` passes.
- [ ] **Step 7: Commit twice:** `build: generate the territorial division from the official decree` and `feat(territory): add the 2025 division and its search`.

### Task 5: MCP server over stdio

**Files:** Create `internal/tools/tool.go`, `schema.go`, `validate_id.go`, `find_territory.go`; `internal/server/server.go`, `middleware.go`; `internal/cli/stdio.go`, `wire.go`, `testdata/tools.golden.json`; tests.

**Interfaces:**
- Consumes `domain.CheckID`, `territory.Dataset`.
- Produces

```go
// package tools
type Tool func(s *mcp.Server, log *slog.Logger) // registers itself
func define[In, Out any](def *mcp.Tool, h func(context.Context, In) (Out, error)) Tool
func ValidateID() Tool
func FindTerritory(d *territory.Dataset) Tool

// package server
func New(version string, log *slog.Logger, tools ...tools.Tool) *mcp.Server
```

- [ ] **Step 1: Failing tests** through `mcp.NewInMemoryTransports`:
  - `TestValidateID`: `1-9876-0543` returns `valid: true`, type `fisica` and the note that a valid format doesn't prove that the ID exists. `123` returns `valid: false` with a reason and `isError` false. `4000004017` with `type: "juridica"` is valid, and with `type: "fisica"` isn't, with the reason. `0198760543` with `type: "nite"` is valid and shows `0198760543`, not the nine digits. The source is Anexos y Estructuras v4.4, `as_of` `2026-04-22`.
  - `TestFindTerritory`: Barva as a canton returns 7 districts, a source with the decree's URL and `as_of` `2025-05-30`.
  - `TestErrorsAreJSON`: a handler that returns a `domain.Error` gives `isError`, one text content that decodes to `kind`, `message`, `source` and `retry_after_seconds`, and no structured content. A plain `error` gives `internal` with a generic message, and its text goes to the log only.
  - `TestPanicIsContained`: a tool that panics gives `internal`, and the next call works. The log has the stack and not the panic's value.
  - `TestLogsHaveNoParameters`: after calling `validate_id` with `1-9876-0543`, the log has the tool's name, duration and outcome, and neither form of the ID.
  - `TestToolDefinitions`: `tools/list` of the server that `cli` really wires matches the golden file. `-update` rewrites it.
- [ ] **Step 2: Run them.** They fail to build.
- [ ] **Step 3: Implement.** `define` infers the schemas with `jsonschema.For` and one shared `TypeSchemas` map (dates and decimals are strings), sets `ReadOnlyHint`, the title and `OpenWorldHint`, and turns errors into results. One receiving middleware recovers panics, applies the 20 second limit and logs. The server's instructions say what the server covers, that it is unofficial, and to quote the source and date.
- [ ] **Step 4: Failing process test** `TestStdioProcess`: build the binary, send `initialize`, `tools/list` and one call, then close stdin. Every line on stdout is valid JSON-RPC, the exit code is 0, and it exits within 5 seconds. Run it also with a tool error. With invalid JSON, only the rule about stdout applies.
- [ ] **Step 5: Implement the root command** without arguments as stdio. If stdin is a terminal, one line on stderr says how to add the server to a client.
- [ ] **Step 6: Verify.** `make lint test build` passes.
- [ ] **Step 7: Commit** `feat: serve ID validation and territorial lookups over stdio`.

**Close the milestone and stop for review.** After the author's review and the merge:

1. Scan the whole history of `main` for private data: every commit's author, message and content. Look for emails other than the noreply ones, local paths, tokens and keys, phone numbers, ID numbers other than the public institutions' and the made-up test ones, and client names. Show the author what was found.
2. **Ask the author** to create the public repository `arielcr/costa-rica-mcp` and push `main`, so CI runs on Linux from the start. Wait for a green run before Milestone 2.

---

# Milestone 2: Hacienda

### Task 6: HTTP client with limits and pauses

**Files:** Create `internal/upstream/client.go`, `pause.go`, `errors.go` and tests.

**Interfaces:** Produces

```go
type Config struct {
	Source    string // the name in errors and logs
	BaseURL   string // constant, https
	PerSecond int
	Burst     int
	UserAgent string
	Header    http.Header       // Authorization for the BCCR
	Transport http.RoundTripper // when nil, one that sends each request only once
	Log       *slog.Logger
}
func New(c Config) *Client
// GetJSON decodes a 200 into out. op names the endpoint for pauses and logs.
func (c *Client) GetJSON(ctx context.Context, op, path string, q url.Values, out any) error
// StatusError is any other unexpected status, such as 400, 401, 404 or 500. The adapter gives it a meaning.
type StatusError struct{ Code int; Body []byte }
```

403, 429, 502, 503, 504, network errors, timeouts and unusable bodies are a `*domain.Error` of kind `source_unavailable`. No turn within 5 seconds is `busy`. A `StatusError` of 500 or more also counts as a failure for the pause. An adapter never lets a `StatusError` out.

- [ ] **Step 1: Failing tests**, in `synctest` bubbles with a fake `RoundTripper`:
  - `TestLimit`: 10 calls at once start at 0, 0, 0, 0, 0.5, 1, 1.5, 2, 2.5 and 3 seconds.
  - `TestBusy`: a call that would wait more than 5 seconds returns `busy` with a retry time, and makes no request.
  - `TestRetry`: 503 then 200 succeeds with 2 requests, both through the limiter. A timeout, a 400 and a 404 make 1 request.
  - `TestPauseAfterThreeFailures`: after three failed calls in a row the fourth returns at once, with `RetryAfter` up to 60 seconds and no request. Another `op` still works. After 60 seconds it tries again. A success between failures resets the count. A canceled context doesn't count.
  - `TestTooManyRequestsPausesTheHost`: after one 429 every `op` is paused for 10 minutes, or for `Retry-After: 1200` when it is longer. A 429 isn't retried.
  - `TestAttackerCannotSwitchTheServerOff`: five 403s in a row on `cabys-search` pause only that `op`, for 60 seconds, with one warning in the log. `taxpayer`, `rate-today` and `cabys-code` keep answering during the pause, and the host is never paused. Repeating the attack after the pause has the same effect. Four 403s, a success and four more don't pause anything.
  - `TestUnusableAnswers`: HTML with a 200, JSON cut short, an empty body and a body over 2 MB give `source_unavailable`, and count as failures.
  - `TestRedirectIsNotFollowed`: a 302 to another host makes one request, and the `Authorization` header never leaves.
  - `TestErrorsLeakNothing`: no error or log line contains the token, the query or the response body.
- [ ] **Step 2: Run them.** They fail to build.
- [ ] **Step 3: Implement.** `rate.Limiter` with `Reserve` to know the wait before accepting it. Attempts take up to 8 seconds, with a 200 to 500 ms random wait before the only retry. A 404 or a decoded 200 resets both counters. The User-Agent is `costa-rica-mcp/<version> (+https://github.com/arielcr/costa-rica-mcp)`.
- [ ] **Step 4: Verify** with `go test -race ./internal/upstream`.
- [ ] **Step 5: Commit** `feat(upstream): add an HTTP client that respects public services`.

### Task 7: Cache

**Files:** Create `internal/domain/taxpayer.go`, `cabys.go`; `internal/cache/store.go`, `lookups.go` and tests.

**Interfaces:** Produces

```go
// package domain
type Taxpayer struct {
	ID, Name string; IDType IDType
	Regime, Status, TaxOffice string
	Delinquent, NonFiler *bool // moroso, omiso; nil when the source says neither SI nor NO
	Activities []Activity      // Activity{Code, Description string; Active, Primary *bool}
	Source Source
}
type CabysItem struct { Code, Description string; VATPercent decimal.Decimal; Categories []string }
type CabysPage struct { Total int; Items []CabysItem; Source Source }

// package cache
type Store[V any] struct{ /* LRU with expiry */ }
const Forever = time.Duration(math.MaxInt64)
func NewStore[V any](max int) *Store[V]
func (s *Store[V]) Get(key string) (V, bool)
func (s *Store[V]) Put(key string, v V, ttl time.Duration)
// Do returns the cached value or loads it once for all concurrent callers.
// load's ttl of 0 means don't keep it. Errors are never kept.
func (s *Store[V]) Do(ctx context.Context, key string, load func(context.Context) (V, time.Duration, error)) (V, error)

// Taxpayers and Cabys have the same methods as the Hacienda adapter (Task 8).
func NewTaxpayers(find func(context.Context, string) (domain.Taxpayer, error), log *slog.Logger) *Taxpayers
func NewCabys(search func(context.Context, string) (domain.CabysPage, error),
	item func(context.Context, string) (domain.CabysItem, domain.Source, error), log *slog.Logger) *Cabys
```

- [ ] **Step 1: Failing tests** with `synctest`: a load that panics gives an `internal` error to every caller, and the next call works; an entry expires exactly at its TTL; the least recently used one leaves first; 50 concurrent `Do` calls load once; when the first caller cancels, the other 49 still get the value; the load has its own 14 second limit. With the real client and a full queue, a source that hangs is paused and one that answers in 7 seconds isn't; an error isn't kept; `Get` never returns an expired value, and an expired one leaves memory without being read; two keys asked for at the same time each get their own value.
- [ ] **Step 2: Implement** with `container/list` and `singleflight.DoChan`, loading on `context.WithoutCancel`. The load recovers its own panics: `singleflight` raises them again in a new goroutine, where the server's middleware can't reach them and the process would end.
- [ ] **Step 3: Failing tests for the wrappers:** a taxpayer is kept for 12 hours, and a `not_found` of a taxpayer or a CABYS code for 1 hour; `source_unavailable` isn't kept; CABYS results are kept for 24 hours; two searches that differ only in case, accents or spaces share an entry; a cached result keeps its first `RetrievedAt`; each call logs the source, the operation and `hit` or `miss`, and never the key.
- [ ] **Step 4: Implement the wrappers.** They take functions, so the package declares no interface. A `not_found` is stored as a value, because `Do` never keeps errors. Territory's `normalize` moves to `domain.Fold`, and both packages use it. Up to 5,000 taxpayers, 2,000 searches and 2,000 codes.
- [ ] **Step 5: Verify and commit** `feat(cache): add an expiring store that merges identical requests`.

### Task 8: Hacienda adapter: taxpayers and CABYS

**Files:** Create `internal/adapter/hacienda/hacienda.go`, `taxpayer.go`, `cabys.go`, `testdata/`, `testdata/README.md`; `scripts/capture-fixtures.sh`; tests.

**Interfaces:**
- Consumes `upstream.Client` and the domain types of Task 7.
- Produces

```go
func New(c *upstream.Client) *Client
func (c *Client) Taxpayer(ctx context.Context, number string) (domain.Taxpayer, error)
func (c *Client) SearchCabys(ctx context.Context, query string) (domain.CabysPage, error)
func (c *Client) CabysItem(ctx context.Context, code string) (domain.CabysItem, domain.Source, error)
```

- [ ] **Step 1: Capture fixtures.** The script makes one request a second, at most eight in total: `ae?identificacion=4000004017`, `ae?identificacion=3101999999` (404), `cabys?q=desarrollo web&top=25`, `cabys?q=zzzqqq&top=25`, `cabys?codigo=8314100000200`, `cabys?codigo=9999999999999` and `indicadores/tc/dolar`. `testdata/README.md` has the URL and date of each. The 403 page and a gateway 404 are synthetic and labeled.
- [ ] **Step 2: Failing tests** with an `httptest` server that replays them:
  - the BCCR's taxpayer: name `BANCO CENTRAL DE COSTA RICA`, type juridica, registered, not delinquent, activity `6411.0` active and primary, `AsOf` nil with its note;
  - Hacienda's JSON 404 is `not_found`, and an HTML 404 is `source_unavailable`;
  - `8314100000200`: 13 percent, and the category path without consecutive repeats;
  - an unknown code (`[]`) is `not_found`, and an empty search is `Total: 0` without an error;
  - a network error whose text has the URL, and so the ID, never reaches a log or a message;
  - a 200 with `{"code":503,"status":"Service unavailable"}` is `source_unavailable`, and three in a row pause the endpoint, because the wire types reject it while they decode;
  - a taxpayer without a name and a CABYS item without `impuesto` are `source_unavailable`;
  - the query `a&b=c/%` reaches the server as one encoded value.
- [ ] **Step 3: Implement.** Operations are `taxpayer`, `cabys-search` and `cabys-code`. Search always asks for `top=25`.
- [ ] **Step 4: Measure** the memory of 2,000 cached searches built from the real fixture. If it passes 30 MB, lower the limit in `internal/cache`.
- [ ] **Step 5: Verify and commit** `feat(hacienda): look up taxpayers and CABYS codes`.

### Task 9: Taxpayer and CABYS tools

**Files:** Create `internal/tools/lookup_taxpayer.go`, `search_cabys.go`, `get_cabys.go`; `internal/adapter/hacienda/integration_test.go`; tests. Modify `internal/cli/wire.go`, the golden file.

**Interfaces:** Produces the interfaces the tools consume, and their constructors:

```go
type TaxpayerFinder interface { Taxpayer(ctx context.Context, number string) (domain.Taxpayer, error) }
type CabysCatalog interface {
	SearchCabys(ctx context.Context, query string) (domain.CabysPage, error)
	CabysItem(ctx context.Context, code string) (domain.CabysItem, domain.Source, error)
}
func LookupTaxpayer(f TaxpayerFinder) Tool
func SearchCabys(c CabysCatalog) Tool
func GetCabys(c CabysCatalog) Tool
```

- [ ] **Step 1: Failing tests** with fakes that record their calls:
  - `4-000-004017` calls the fake with `4000004017`, and the result shows the ID looked up;
  - `3-101-A00001` is `not_supported`, `3-101-0000` is `invalid_input`, and neither reaches the fake;
  - each search result has the code, description, IVA percent and top category, and `get_cabys` has the whole path;
  - `limit` defaults to 10, `0` and `26` are `invalid_input`, and `total` stays 36 when 10 are shown;
  - queries of 2 and 101 characters, counted after `domain.Fold` (`"  a"` has one), and `' OR 1=1; <script>`, are `invalid_input` without a call; `diseño (web), 50%` is accepted;
  - `83141 0000 0200` is accepted as a code, and 12 digits aren't.
- [ ] **Step 2: Implement.** The search description says to use specific words, to compare several results and that the order is Hacienda's.
- [ ] **Step 3: Failing test of the whole server** `TestAttackThroughTheTools`: the real server, adapter, cache and client over a fake transport that answers 403 to every search. Six different searches fail, and then `lookup_taxpayer` and `get_cabys` still work.
- [ ] **Step 4: Wire it.** Hacienda's client gets 2 requests per second and a burst of 4. `newServer` also takes an `http.RoundTripper`, so the tests that call every wired tool answer from fixtures and never reach the network.
- [ ] **Step 5: Integration tests** (`integration` tag): one taxpayer, one search and one code against the real API. Add a CI workflow that runs them weekly and by hand, never on a push.
- [ ] **Step 6: Verify.** `make lint test` passes, and `make integration` passes once.
- [ ] **Step 7: Commit** `feat(tools): add taxpayer and CABYS lookups`.

**Close the milestone and stop for review.**

---

# Milestone 3: exchange rates

Before Task 11, read the results of the checks in 5.7. If they change section 5, update the spec first and tell the author.

### Task 10: Money

**Files:** Create `internal/domain/money.go`, `rate.go`, `internal/tools/amount.go` and tests.

**Interfaces:** Produces

```go
type Currency string // USD, CRC
type RateType string // sell, buy
type Rate struct{ Value decimal.Decimal; Date Date }
type Quote struct{ Buy, Sell Rate; Source Source }
func (q Quote) Rate(t RateType) Rate
func ParseAmount(s string) (decimal.Decimal, error) // ^\d{1,13}(\.\d{1,5})?$
func ToCRC(usd, rate decimal.Decimal) decimal.Decimal
func ToUSD(crc, rate decimal.Decimal) decimal.Decimal
func FormatMoney(d decimal.Decimal) string // always 2 decimals

// package tools
type Amount struct{ raw string } // a JSON string or number, kept as written
```

- [ ] **Step 1: Failing tests:**

| Test | Cases |
|---|---|
| `TestParseAmount` accepts | `0`, `100`, `100.10`, `9999999999999.99999` |
| `TestParseAmount` rejects | `1,000.50`, `1.000,50`, `-5`, `+5`, `1e3`, `.5`, `5.`, `₡100`, `100 `, 14 integer digits, 6 decimals, empty |
| `TestToCRC` | 100 at 451.81 is `45181.00`; 100.10 at 462.29 is `46275.23`; 1.005 at 1 is `1.01`; 1.00499 at 1 is `1.00`; 2.675 at 1 is `2.68` |
| `TestToUSD` | 1000 at 451.81 is `2.21`; **1000.75 at 451.81 is `2.21`** (2.21498, which rounding twice would turn into 2.22) |
| `TestAmountJSON` | `100.10` and `"100.10"` both keep `100.10`; `true` and `null` fail |

- [ ] **Step 2: Implement** with `Mul(...).Round(2)` and `DivRound(rate, 2)`.
- [ ] **Step 3: Test `TestNoFloats`:** parses the Go files of `domain`, `rates`, `tools`, `cache` and both adapters, tests included, and fails on the identifiers `float32` and `float64`, on `NewFromFloat` and on `InexactFloat64`.
- [ ] **Step 4: Verify and commit** `feat(domain): add exact money and half-up rounding`.

### Task 11: Rate sources

**Files:** Create `internal/adapter/hacienda/rates.go`, `internal/adapter/bccr/bccr.go`, `rates.go`, `testdata/`, and tests. Modify `scripts/capture-fixtures.sh`.

**Interfaces:** Produces, on both `hacienda.Client` and `bccr.Client`:

```go
func (c *Client) Name() string
func (c *Client) Today(ctx context.Context) (domain.Quote, error)
func (c *Client) History(ctx context.Context, from, to domain.Date) ([]domain.Quote, error) // sorted, only days with both rates
func bccr.New(c *upstream.Client) *Client
```

- [ ] **Step 1: Fixtures.** Copy the four files of `tests/fixtures/bccr/` in the author's Checkout plugin, with their origins. For Hacienda's history, capture March 14 to 18, 2026 if the endpoint answers. If it still returns 503, use a synthetic one, labeled, and make the integration test fail loudly the first time it gets a 200, asking to replace it.
- [ ] **Step 2: Failing tests:**
  - Hacienda today: buy 444.60 and sell 451.81, both dated 2026-12-25. Different dates for buy and sell are kept.
  - BCCR, 30 September to 7 October 2026: 8 days, with sell 462.29 on the 2nd and 462.08 on the 3rd, 4th and 5th.
  - BCCR days with a `null` are left out, without an error. `estado: false` is `source_unavailable`.
  - BCCR 500: the message names an invalid token and a service failure. BCCR 401: the token is missing, invalid or expired.
  - The BCCR request is `/cuadro/1/series` with `fechaInicio=2026%2F03%2F16`, `idioma=ES` and a Bearer token.
  - A rate of zero, a negative one and a missing field are `source_unavailable`.
  - Hacienda's reference text is "BCCR reference exchange rate, as published by Hacienda".
- [ ] **Step 3: Implement.** Operations are `rate-today` and `rate-history`. The BCCR's `Today` asks for the last 7 days and returns the newest one that isn't in the future.
- [ ] **Step 4: Verify and commit** `feat: read exchange rates from Hacienda and the BCCR`.

### Task 12: The chain and the date rule

**Files:** Create `internal/rates/source.go`, `service.go`, `window.go`, `internal/cache/rates.go` and tests.

**Interfaces:**
- Consumes `domain.Quote` and the method sets of Task 11.
- Produces

```go
// package rates
type Source interface {
	Name() string
	Today(ctx context.Context) (domain.Quote, error)
	History(ctx context.Context, from, to domain.Date) ([]domain.Quote, error)
}
type Applied struct {
	Requested domain.Date
	Quote     domain.Quote
	Note      string // set when the rate's date isn't the requested one
}
func NewService(now func() time.Time, sources ...Source) *Service
func (s *Service) On(ctx context.Context, d domain.Date) (Applied, error)
func (s *Service) Range(ctx context.Context, from, to domain.Date) ([]domain.Quote, error)
func (s *Service) lookup(ctx context.Context, dates []domain.Date) map[domain.Date]result // result{Applied, error}
func windows(dates []domain.Date, yesterday domain.Date) []window // window{From, To}

// package cache
func NewRates(src rates.Source, now func() time.Time, log *slog.Logger) *Rates // a rates.Source
```

- [ ] **Step 1: Failing test `TestOn`**, with `now` at 2026-10-06 19:00 in Costa Rica (already the 7th in UTC):

| Case | Expected |
|---|---|
| the 6th, source has it | its rate, no note |
| the 7th | `invalid_input`, and no source is called |
| 1899-12-31 | `invalid_input`, and no source is called |
| today, Hacienda still dated the 5th | the 5th's rate, with a note that names both dates |
| today, Hacienda dated 8 days ago | `source_unavailable` |
| today, Hacienda dated the 7th | today's from history; if history fails, from the next source |
| Saturday the 3rd, Hacienda has it | 462.08 |
| Saturday the 3rd, missing in Hacienda, BCCR has it | 462.08 from the BCCR |
| Saturday the 3rd, missing everywhere | `not_found`, with the 2nd and the 5th, their rates and dates in the message. **Never 462.29 as the answer** |
| Hacienda down, BCCR has it | the BCCR's, and the source says so |
| **Hacienda down, BCCR answers without that date** | `source_unavailable` |
| Hacienda busy, BCCR has it | the BCCR's, and the source says so |
| Hacienda busy, no other source | `busy`, with its retry time |
| both down | `source_unavailable` that names both |
| Hacienda down, no other source | `source_unavailable`, with the hint about a free BCCR token |

- [ ] **Step 2: Failing test `TestRange`:** 93 days, `from` after `to` and a future `to` are `invalid_input`. A range that ends today joins history and today's rate. **With history down it fails, and today's rate alone isn't returned.** Days missing in Hacienda are filled from the BCCR, each with its own source. If the BCCR is down, a range with a gap fails, because the BCCR might have the day. Days that every source answered without are left out of the result.
- [ ] **Step 3: Failing test `TestWindows`:** one date gives one window from 7 days before to 7 after, cut at yesterday. Dates share one while it has at most 366 days, the 7 on each side included. The order and repetition of the input don't matter.
- [ ] **Step 4: Implement.** Every request to a source goes through `Store.Do`, which gives each source its own 14 seconds. With the context of the call instead, the second source would get only what is left of the 20, and its timeout would count as a failure. Windows run at the same time. Their goroutines recover a panic as an `internal` error, with a test. `not_found` needs every source to have answered. Each load makes one request: a second one could start after the 14 seconds, and its bare `DeadlineExceeded` would read as a bug. If the call's own 20 seconds end first, the error names the sources that were tried. The cache's log line takes the source as a parameter, because there are two now.
- [ ] **Step 5: Failing test `TestCachedRates`:**
  - a published past rate is never requested again, and one missing between two others is requested again after 1 hour. One missing at the end of an answer isn't kept;
  - a window with some cached days requests only the span that isn't, and one day on each side of it;
  - today's rate dated today isn't requested again until midnight in Costa Rica, when it is; dated earlier, it is requested again after 10 minutes;
  - after midnight, with the source down, the old rate isn't returned as today's.
- [ ] **Step 6: Implement** `cache.Rates` with one entry per source and date, up to 20,000.
- [ ] **Step 7: Verify** with `go test -race ./internal/rates ./internal/cache`, then commit `feat(rates): add the source chain and the date rule`.

### Task 13: Exchange rate tools

**Files:** Create `internal/rates/convert.go`, `internal/tools/get_exchange_rate.go`, `convert_currency.go` and tests. Modify `internal/cli/wire.go`, `stdio.go`, the golden file.

**Interfaces:** Produces

```go
// package rates
type Item struct{ Amount decimal.Decimal; Currency domain.Currency; Date domain.Date }
type Converted struct {
	Amount  decimal.Decimal
	Applied *Applied // nil when the item was already in the target currency
	Err     error
}
func (s *Service) Convert(ctx context.Context, items []Item, to domain.Currency, t domain.RateType) ([]Converted, error)

// package tools
type RateService interface { /* On, Range and Convert, as above */ }
func GetExchangeRate(s RateService, now func() time.Time) Tool
func ConvertCurrency(s RateService, now func() time.Time) Tool
```

- [ ] **Step 1: Failing tests of `Convert`:** results keep the order; three items with the same date request it once; CRC to CRC passes through without a rate; a failed date fails only its items; dates that need 5 windows are `invalid_input`.
- [ ] **Step 2: Failing tests of the tools:**
  - without a date, today; `date` together with `from`, or `from` without `to`, is `invalid_input`;
  - a range lists in `missing_dates` the days that no source has;
  - `get_exchange_rate` returns buy and sell, labeled, each with its date, as strings;
  - 100 USD on 2026-12-25 gives `"45181.00"`, rate `"451.81"`, `sell`, both dates and the source;
  - `rate_type: "buy"` uses 444.60;
  - a batch of three with `date: "03/04/2026"` in the second returns two results and one error with `kind: invalid_input`, `isError` false, and a total over 2 items that says 1 failed;
  - the same for `currency: "EUR"` and for `amount: "1,000"`;
  - every item fails: the result has the same shape, with the error of each item, and `isError` is true. The log's outcome is the kind they share, or `invalid_input`;
  - two USD items and one in CRC, to CRC: the total has all three;
  - 0 and 101 items are `invalid_input`; `ref` is returned as is, repeated ones included, and one over 64 characters fails its item.
- [ ] **Step 3: Implement.** Limits inside `items` are in the descriptions, not in the schema. Dates are strings in the inputs, because a bad `domain.Date` fails in the SDK with plain text. `define` needs a way to return a result and mark it as an error. The description of `date` says that Article 15 asks for the date of the taxable event.
- [ ] **Step 4: Failing test of the wiring:** stdio without a token uses Hacienda only; with `BCCR_TOKEN`, Hacienda then BCCR. The token isn't in any log.
- [ ] **Step 5: Verify.** `make lint test` passes. Commit `feat(tools): add exchange rates and batch conversion`.

### Task 14: Indicators

Needs a BCCR token from the author. The author gave one on 2026-12-26, for up to 10 requests, after Milestone 3 was merged. Steps 1 and 2 are done: the codes are in section 5.6 of the design, which also says what a date means and when a value is too old. No `metadata` was needed for the interest rates, because the catalog says that they are percentages.

**Files:** Create `internal/domain/indicator.go`, `internal/adapter/bccr/indicators.go`, `internal/tools/get_indicator.go`, fixtures and tests. Modify `internal/cache/lookups.go`, `internal/cli/wire.go`, the golden file.

**Interfaces:** Produces

```go
type Indicator string // tasa_basica_pasiva, tasa_politica_monetaria, tasa_efectiva_dolares, inflacion_interanual
type Observation struct{ Date Date; Value decimal.Decimal }
type Series struct{ Indicator Indicator; Name, Unit, Frequency string; Observations []Observation; Source Source }
func (c *Client) Indicator(ctx context.Context, i domain.Indicator, from, to domain.Date) (domain.Series, error)
type IndicatorSource interface { /* Indicator, as above */ }
func GetIndicator(s IndicatorSource, now func() time.Time) Tool
```

- [ ] **Step 1: Verify the codes.** Download `indicadoresEconomicos/descargar`, find the four indicators and read `/{codigo}/metadata` for each. Record code, official name, unit, frequency and date in `testdata/README.md`. Leave out any that isn't clear, and tell the author.
- [ ] **Step 2: Capture fixtures** for each, and the rates of December 24 to 27, 2026, to see how the BCCR publishes a holiday. Update table 5.2 with the result.
- [ ] **Step 3: Failing tests:** for a monthly series, `2026-03-16` returns the latest value on or before it, with its period; without a date, the latest; 367 days is `invalid_input`; an unknown indicator fails with the list of valid ones; `null` values are skipped; results are kept for 6 hours. The tool exists with a token and doesn't without one. The golden file comes from a server with a token, so this definition is reviewed too.
- [ ] **Step 4: Implement, verify and commit** `feat(tools): add key BCCR indicators`.

### Task 15: Quick start for v0.1.0

The stdio server is complete here, so it gets a first public version. The remote server and Homebrew come in later releases.

**Files:** Modify `README.md`. Create `CHANGELOG.md`.

- [ ] **Step 1: README** for what exists: what it is and why, that it is unofficial, `go install github.com/arielcr/costa-rica-mcp/cmd/costa-rica-mcp@latest`, setup for Claude Code and Claude Desktop, the tools table, the optional `BCCR_TOKEN`, sources and dates, limitations and license. It says that the remote connector is planned, and gives no steps for it.
- [ ] **Step 2: Changelog** in the Keep a Changelog format, with `[Unreleased]` and what v0.1.0 has.
- [ ] **Step 3: Follow the quick start** from a clean clone, exactly as written, with `GOBIN` in a temporary directory. Fix what doesn't work.
- [ ] **Step 4: Commit** `docs: add the quick start and the changelog`.

**Close the milestone and stop for review.** Report the results of 5.7 and whether they change 5.2. After the author's review and the merge:

1. Scan the history again, and **ask the author** before pushing `main` and before tagging.
2. Once CI is green, tag `v0.1.0`. Check that `go install …@v0.1.0` works in a clean module cache and that `costa-rica-mcp version` prints `v0.1.0`.

---

# Milestone 4: remote server

### Task 16: Streamable HTTP

**Files:** Create `internal/config/config.go`, `internal/server/http.go`, `inbound.go`, `internal/cli/serve.go` and tests. Modify `internal/cli/wire.go`, `stdio.go`. Until here the only setting is `BCCR_TOKEN`, which the stdio command reads by itself.

**Interfaces:** Produces

```go
// package config
type Config struct { BCCRToken string; Remote bool; BCCROnRemote bool; Addr, PublicHost string; HaciendaPerSecond, TrustedProxies int }

// package server
type HTTPConfig struct{ PublicHost string; TrustedProxies int; Log *slog.Logger }
func NewHTTPHandler(s *mcp.Server, c HTTPConfig) http.Handler // POST /mcp, GET /healthz
```

- [ ] **Step 1: Failing tests:**
  - `tools/list` and a call work over `POST /mcp`, without a session header. `GET /mcp` is 405 and an unknown path is 404.
  - `/healthz` is 200 with every source down, and makes no request.
  - A 65 KB body is 413. A batch of 100 items with long `ref`s fits in 64 KB.
  - Inbound limits, in `synctest`: 40 requests at once from one IP pass and the 41st is 429 with `Retry-After`; another IP still passes; above 50 per second in total, any IP gets 429.
  - With `TrustedProxies: 0`, a forged `X-Forwarded-For` doesn't change the client. With 1, the last address counts, not the first.
  - The table of IPs stays under 10,000 entries after 50,000 different ones.
  - With `Host: mcp.example.com` through loopback: 403 without `PublicHost`, 200 with it, and 403 for any other host.
- [ ] **Step 2: Implement.** `Stateless` and `JSONResponse` are on. With `PublicHost` set, the SDK's localhost check is off and the handler does its own. Timeouts: read 5 s, headers included, write 30 s, idle 120 s.
- [ ] **Step 3: Failing tests of `serve`:**
  - Without flags it listens on `127.0.0.1:8080`.
  - `BCCR_TOKEN` without `--bccr`: no BCCR source, no `get_indicator`, and one warning in the log. `--bccr` without a token exits with 2.
  - `--hacienda-rps 3` and `0` exit with 2. `1` works.
  - Each flag reads its `COSTA_RICA_MCP_` variable, and the flag wins.
  - The startup log says that only one instance may run.
  - SIGTERM during a call: the call finishes and the process exits with 0.
- [ ] **Step 4: Implement, verify and commit** `feat: serve the tools over Streamable HTTP`.

### Task 17: Docker image and deployment guide

**Files:** Create `Dockerfile`, `.dockerignore`, `docs/deployment.md`. Modify `.github/workflows/ci.yml`, `Makefile`.

- [ ] **Step 1: Image.** Multi-stage, base images pinned by digest, final stage with only the binary and CA certificates, a non-root user, and `serve --addr :8080`.
- [ ] **Step 2: CI job** that builds it, runs it, calls `tools/list` and one offline tool, and checks that the user isn't root.
- [ ] **Step 3: `docs/deployment.md`:** maximum instances = 1 and what happens otherwise (8.3), the outbound IP, the number of proxies, `--public-host`, the settings, and that BCCR data stays off unless the BCCR authorizes it. No platform is recommended before the author chooses one.
- [ ] **Step 4: Verify.** `docker build` and the CI job's commands pass locally. Nothing is pushed or deployed.
- [ ] **Step 5: Commit** `build: add the Docker image and the deployment guide`.

**Close the milestone and stop for review.** No tools were added, so there are no questions to try.

---

# Milestone 5: release

### Task 18: README and docs

**Files:** Modify `README.md`, `CHANGELOG.md`. Create `CONTRIBUTING.md`, `docs/adding-a-tool.md`, `docs/how-it-works.md`, `docs/assets/`.

- [ ] **Step 1: Run the three questions** of the "Why" section through the built server, and keep the raw answers: the rate of March 16, 2026, the CABYS code for web development and the taxpayer of a public institution. If Hacienda's history is still down, the first one runs locally with the author's token, **after asking**, and the README says so.
- [ ] **Step 2: Write the README** with every item of section 10. What the remote connector lacks comes before the steps to add it. The remote URL stays as a marked placeholder until there is a deployment.
- [ ] **Step 3: Check every command and example** by running it. Compare the related projects table with their current READMEs.
- [ ] **Step 4: Commit** `docs: write the README and guides`.

### Task 19: Release tooling

**Files:** Create `.goreleaser.yaml`, `.github/workflows/release.yml`, `scripts/release-notes.sh`. Modify `Makefile`, `.github/workflows/ci.yml`, `CONTRIBUTING.md`.

- [ ] **Step 1: Configure GoReleaser** as in wp-agent: the same systems, reproducible archives, checksums, cask in `arielcr/homebrew-tap`, and release notes from the changelog. Add the image on `ghcr.io/arielcr/costa-rica-mcp` for amd64 and arm64. Read GoReleaser's current docs for the Docker section before writing it.
- [ ] **Step 2: Release workflow** as in wp-agent: tests without secrets, a check of the tap's token, then the release.
- [ ] **Step 3: Verify.** `make release-check` passes, and `make snapshot` builds every archive and both images without publishing.
- [ ] **Step 4: Commit** `build: release binaries, a Homebrew cask and a Docker image`.

**Close the milestone and stop for review.** Then ask, one at a time, about pushing, merging and tagging. Deploying and the MCP registry are Milestone 6.

---

# Milestone 6: deployment

**Goal:** a public server at `https://costa-rica.mcp.arielorozco.com/mcp` that anyone can add to Claude, and a guide to run another one.

**It starts after all of this, in order,** because v0.1.0 has no `serve` and the server runs the published image:

1. v0.1.0 is tagged.
2. Milestones 4 and 5 are merged into `main`.
3. The author creates the Homebrew token. `v0.2.0-rc1` is released, and its image is checked.
4. v0.2.0 is released.

The work goes in a branch from `main`, `milestone-6-deployment`.

## Decisions

The author's:

- **Host:** a DigitalOcean Basic Droplet, 1 GB and 1 vCPU, Ubuntu 24.04 LTS, in Atlanta if it offers that size, otherwise in New York. Its IPv4 is its own, as 8.3 asks. No backups: the server keeps nothing, and it deploys again from the image.
- **Name:** `costa-rica.mcp.arielorozco.com`, on Cloudflare as DNS only. `mcp.arielorozco.com` stays free, for other MCP servers or a page that lists them.
- **MCP registry:** only the remote server is listed, as `io.github.arielcr/costa-rica-mcp`. The Docker image isn't, so it needs no label.
- **Setup:** a cloud-init file from this repository, which the author pastes as user data. Nobody needs SSH for it.
- **Access:** Claude connects only through the author's SSH alias `costa-rica-mcp`, as the user `deploy`, and never opens `~/.ssh`. The droplet is disposable, keeps nothing and has nothing else of the author's, so Claude runs commands there without asking for each one. It asks before anything that changes the firewall, the SSH settings or the users, and before any request to Hacienda other than the one in Task 21. Each task ends with the list of every command that ran on the server.

**DNS only is right, and the plan keeps it.** Proxied, Cloudflare would decrypt every request, IDs included, on a server that promises not to log them. Its bot protection could also answer Claude with a challenge page, which an MCP client can't solve. And it adds a second proxy: `--trusted-proxies 2`, Cloudflare's ranges in Caddy, and a firewall that lets in only those ranges. What it would give is protection from a flood, and a hidden IP. If a flood ever happens, turning it on is a change of those three settings, and the guide says so. With this name it also needs a paid certificate: Cloudflare's free one covers one level under the domain, and this name has two.

The builder's, open to change:

- **Only Caddy publishes ports (call).** Docker's published ports go around `ufw`, so the firewall wouldn't protect the server's. The server has none: Caddy reaches it inside Docker's network.
- **TCP only, and IPv4 only (call).** The firewall opens 443 for TCP, so Caddy has HTTP/3 off. There is no AAAA record: Docker can hide the address of an IPv6 client, and then all of them would share one limit.
- **`deploy` has `sudo` without a password, and isn't in the `docker` group (call).** Whoever is in that group is root anyway. This way each use of root shows in the list of commands. If the author's key is lost, nobody can get in, and the way back is a new droplet.
- **Security updates restart the machine when they need to, at 3:00 in Costa Rica (call).** That is about a minute down. Without it, a fixed kernel waits for someone to remember.
- **Caddy logs no request (call).** Its access log is off by default, but its errors carry the client's IP, so a filter removes the request from them.
- **Images are pinned by digest,** Caddy's too. Dependabot proposes Caddy's updates. Each new version of the server is deployed by hand, with one command.

## External actions

Each one waits for its own approval, when its turn comes. Approving this plan approves none.

| Action | Who does it |
|---|---|
| Create the droplet, with the cloud-init file | The author |
| Create the DNS record | The author |
| Commands on the server, copies included | Claude, who lists them at the end of each task |
| Change the server's firewall, SSH settings or users | Claude, after the author approves it |
| Ask Hacienda anything from the server, other than once in Task 21 | Claude, after the author approves it |
| Set up the uptime check | The author, after choosing the option |
| Add the connector in claude.ai, and use it there | The author, or Claude in the author's browser if they prefer |
| Push, open the pull request, merge | Claude, after the author approves each one |
| Sign in to the MCP registry | The author |
| Publish to the MCP registry | Claude, after the author approves it |

Nothing here needs a secret on the server. The BCCR's token never goes there.

### Task 20: The files, tried on this computer

**Files:** Create `deploy/cloud-init.yaml`, `deploy/compose.yaml`, `deploy/Caddyfile`, `deploy/update`, `scripts/deploy-check.sh`. Modify `.github/workflows/ci.yml`, `.github/dependabot.yml`, `Makefile`, `docs/deployment.md`, `CONTRIBUTING.md`, the design (8.3 and 12).

**Interfaces:** On the server, `/opt/costa-rica-mcp` holds `compose.yaml`, `Caddyfile`, `update` and `deploy.env`. That last file has `PUBLIC_HOST` and `IMAGE`, as `ghcr.io/arielcr/costa-rica-mcp:v0.2.0@sha256:...`, and no secret.

- [ ] **Step 1: Failing check.** `scripts/deploy-check.sh` starts both containers here, with the image of `make image`, `PUBLIC_HOST=localhost` and free ports. It expects:
  - `/healthz` answers over HTTPS, with Caddy's own certificate, and HTTP redirects to HTTPS.
  - `tools/list` has the seven tools, without `get_indicator`.
  - Only Caddy publishes ports.
  - A forged `X-Forwarded-For` doesn't get a new limit. Another `Host`, sent straight to the server, gets a 403.
  - With the server stopped, a request gets a 502, and Caddy's log has no address, header or path.
  - After `down` and `up`, Caddy still has its certificate, so a restart doesn't ask for a new one.
- [ ] **Step 2: `compose.yaml` and `Caddyfile`.** One server, with the options of the guide's `docker run`: read-only, no capabilities, 256 MB, 30 seconds to stop, limited logs, and `restart: unless-stopped`. `--trusted-proxies 1` and no `--bccr`. Caddy keeps its certificates in a volume.
- [ ] **Step 3: `update vX.Y.Z`.** It pulls that version, writes its digest to `deploy.env`, starts it, and waits until the public address reports that version. If it doesn't within a minute, it goes back to the digest before and exits with 1. Going back by hand is the same command with the older version. Failing checks first:
  - A version that doesn't exist changes nothing.
  - An image that doesn't answer brings the old one back.
  - A good one prints the old digest and the new one.
- [ ] **Step 4: `cloud-init.yaml`,** with `SSH_PUBLIC_KEY` as a placeholder:
  - The user `deploy`, with that key and no password. Root can't log in, and no one can with a password. These settings go in `/etc/ssh/sshd_config.d/00-costa-rica-mcp.conf`: `sshd` keeps the first value it reads, and the files that the image brings have higher numbers.
  - `ufw` denies what comes in except 22, 80 and 443 over TCP. Port 22 is allowed before it is turned on.
  - Automatic security updates, Docker's packages included, with the restart above.
  - Docker and Compose from Docker's own repository. `live-restore` keeps the containers up while Docker updates.

  Check it with `cloud-init schema` in an `ubuntu:24.04` container, and there read the result with `sshd -T`.
- [ ] **Step 5: CI** runs both checks. Dependabot watches `deploy/`.
- [ ] **Step 6: The guide.** `docs/deployment.md` gets "A server of your own, step by step": the droplet, the DNS record, the first deployment, updating, going back, and what to do in a flood. It works for any domain and any provider with cloud-init. "Releasing", in `CONTRIBUTING.md`, ends with the update. The design says which platform was chosen and why.
- [ ] **Step 7: Verify and commit,** in two commits: `build: add the files to run the public server` and `docs: explain how to deploy it step by step`.

**Stop here and show the author the cloud-init file,** which is what they paste.

### Task 21: The droplet

- [ ] **Step 1, the author:** create the droplet with the file and their public key, in the project `costa-rica-mcp`. The copy with the key isn't committed.
- [ ] **Step 2, the author:** point the alias at the new address, connect once and accept the server's key, after comparing it with the one that cloud-init prints in the droplet's console.
- [ ] **Step 3: Check the alias.** Claude connects through it for the first time and changes nothing. The author decided against an `ask` rule for `ssh`: the access rules above say what still needs approval.
- [ ] **Step 4: Can it reach Hacienda?** One request from the droplet for today's rate. **If Hacienda refuses that address, stop:** another region or another host is the author's decision, and it is cheaper before anything else exists.
- [ ] **Step 5: Check the setup.** On the server, cloud-init ended without errors, and `sshd -T`, `ufw status`, the automatic updates and Docker are as in Task 20. From this computer, root and passwords are refused, and only 22, 80 and 443 answer.

### Task 22: Deploy

- [ ] **Step 1, the author:** create the A record for `costa-rica.mcp`, as DNS only. Then check from here that the name gives the droplet's address, that it has no AAAA, and that no CAA record forbids Let's Encrypt.
- [ ] **Step 2: First deployment.** Copy the files, set `PUBLIC_HOST` and run `update v0.2.0`.
- [ ] **Step 3: Every check of the guide,** from outside. The one that counts proxies needs a second network, such as a phone's: the author runs that part.
- [ ] **Step 4: Read both logs** after real calls. They have no IP, ID, name or parameter.
- [ ] **Step 5: Try the update path for real:** `update v0.2.0-rc1`, then `update v0.2.0`. Write down how long it is down.
- [ ] **Step 6: Restart the droplet.** The server comes back by itself, with the same certificate.

### Task 23: The alert and the test from end to end

- [ ] **Step 1: Propose the alert, and wait.** The recommendation is DigitalOcean Uptime on `https://costa-rica.mcp.arielorozco.com/healthz`. It is in the account already, it costs 1 USD a month for each check, it asks from up to four regions, and it warns by email or Slack when the server is down or the certificate is about to expire. The author sets it up, so nobody creates an API token.

  Set up on 2026-12-28: the check `costa-rica-mcp`, over HTTPS from four regions, with two rules that send an email. `do.uptime.down_global` is 1 or more for 5 minutes, and `do.uptime.ssl_cert_expiry` is 14 days or less.

  It doesn't see whether Hacienda works: `/healthz` asks no source, on purpose. That shows in the server's log.
- [ ] **Step 2: Try it.** Stop the server until the warning arrives, then start it. Done on 2026-12-28: stopped at 17:57:43, email at 18:06, started at 18:10.
- [ ] **Step 3: In claude.ai,** with web search and every other connector off, and then **in Claude Code** by URL, with no other tool. The same questions in both:

| Question | Expected |
|---|---|
| The official rate of March 16, 2026 | While Hacienda's history is down, an error and no number |
| The CABYS code for web development | `8314100000200`, 13% IVA, with its source |
| The taxpayer with cédula jurídica 4-000-042149 | Universidad de Costa Rica, with its source |
| Today's dollar rate | Buy and sell, with date and source |
| Today's tasa básica pasiva | "I can't look that up": there is no `get_indicator` |

  Done on 2026-12-28 with v0.2.0. All five passed in both:

| Question | Claude Code, by URL and with no other tool | claude.ai, run by the author |
|---|---|---|
| March 16, 2026 | An error and no number. It asked again with the date as a range, and the test's own limit of one call stopped it | Three calls, all errors, the last a minute later as the error suggested. No number. It said that the source was unavailable, not that the day had no rate |
| CABYS | `8314100000200`, 13%, with its source | The same, with its source and date |
| Taxpayer | Universidad de Costa Rica, 8530.1, with its source | The same, with the régimen general |
| Today's rate | 444.60 and 451.81, of 2026-12-28, from Hacienda | The same |
| Tasa básica pasiva | "I can't look it up", with no call and no number | "Can't give it with this connector", with no number |

  claude.ai had no switch for web search in the composer, so the prompt asked not to use the web. In a first run with web search on, Claude fell back to news sites and called those numbers approximate, so the test needs the connector alone. The guide says so.
- [ ] **Step 4: Fix what misleads the model.** A change in a description needs a release, v0.2.1, and goes out with `update`.

  Both runs repeated the request of March 16, which costs Hacienda up to two requests each time and gets the same error. v0.2.1 changes that error. Released and running on the public server since 2026-12-28.

### Task 24: The READMEs and the second GIF

- [ ] **Step 1: Record the GIF in claude.ai,** with the live connector and the question of the first GIF, for the remote connector section. First take, unedited. The sidebar is closed, and no frame shows a name, an email, a plan or another conversation. VHS only records terminals, so try the browser extension's recorder first. If it can't be read, the author records that part of the screen, and Claude converts it. Done on 2026-12-28: the author recorded it, and it was converted with ffmpeg to 1200 pixels, 12 frames a second and 128 colors, with only its start and end trimmed and the frame cropped to the conversation.
- [ ] **Step 2: Both READMEs, in one commit:**
  - The real URL, `https://costa-rica.mcp.arielorozco.com/mcp`, instead of the placeholder, and no warning.
  - "won't have" becomes "doesn't have", and the introduction and the roadmap stop saying that the connector is planned.
  - The command for Claude Code by URL.
  - One sentence that says the public server is free and may be down.
  - "On a Free, Pro or Max plan" goes, and so does the sentence about Team and Enterprise in `docs/deployment.md`, for the reason the others went.
- [ ] **Step 3: Verify.** The links work, and this finds nothing:

  ```sh
  grep -rn -e 'NOT-DEPLOYED' -e 'no public server' -e 'is planned' -e "won't have" -e 'odavía no hay un servidor' -e 'está en los planes' -e 'no va a tener' README.md README.es.md docs/deployment.md
  ```

- [ ] **Step 4: Show the author the GIF and both sections** before the commit. Then ask to push, open the pull request and merge.

### Task 25: The MCP registry

The registry is in preview, and it can lose its data. A published version can't be changed. It can be hidden, and never removed. So this comes last, when the address has worked for some days.

- [ ] **Step 1: `server.json`,** checked against the registry's schema. The name is `io.github.arielcr/costa-rica-mcp`, the version is the one deployed, and the only entry is the remote server, `https://costa-rica.mcp.arielorozco.com/mcp`. The description has 100 characters at most and starts with "Unofficial".
- [ ] **Step 2, the author:** sign in to the registry with GitHub, in the browser.
- [ ] **Step 3: Publish,** after the author reads the file. Then ask the registry for the entry, and connect to the URL that it gives.
- [ ] **Step 4:** "Releasing", in `CONTRIBUTING.md`, says when to publish a new version there.

**Close the milestone and stop for review.** Report the answers of Task 23, how long an update is down, and what the droplet costs a month.
