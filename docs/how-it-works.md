# How it works

This page follows one question through the server: *"What was the official exchange rate on March 16, 2026?"* Then it covers the rules that shape the answer. The [design](specs/2026-12-25-costa-rica-mcp-design.md) has the reasons in full.

```mermaid
flowchart LR
    client["MCP client"] -->|"stdio or HTTP"| server["server<br/>time limit, panics, log"]
    server --> tool["tools<br/>checks the input"]
    tool --> rates["rates<br/>date rule, chain"]
    rates --> cache["cache<br/>one per source"]
    cache --> adapter["adapter<br/>reads the answer"]
    adapter --> upstream["upstream<br/>limit, retry, pauses"]
    upstream --> source[("Hacienda or BCCR")]
```

## One question, there and back

### 1. The client calls a tool

The model picks `get_exchange_rate` from the names, descriptions and schemas that the server lists, and sends `{"date": "2026-03-16"}`.

A middleware in [`internal/server`](../internal/server/middleware.go) sees every tool call first. It gives the call 20 seconds, recovers a panic, and writes one log line with the tool, the duration and the outcome. The arguments aren't logged.

The SDK checks the arguments against the tool's schema, which it gets from a Go struct. An unknown field or a wrong type ends the call here, with a plain text message.

### 2. The tool checks the input

[`internal/tools`](../internal/tools/get_exchange_rate.go) has one file for each tool. This one refuses `date` together with `from` and `to`, and parses the date, which is `YYYY-MM-DD` and nothing else. `03/04/2026` means different days to different people.

The tool doesn't know which sources exist. It asks a `RateService`, an interface that `tools` declares for what it needs.

### 3. The date rule and the chain

[`internal/rates`](../internal/rates/service.go) decides which rate applies. "Today" is the date in `America/Costa_Rica`. A date after today, or before 1900, is refused, and no source is asked.

March 16 is in the past, so the service asks for a window of history: 7 days before and 7 after, never past yesterday. The extra days are there for the case where the date has no rate.

The sources are asked in order. Hacienda is always the first. The BCCR is the second, when the server has a token for it. The next one is asked when a source fails, is busy, or has no rate for one of the dates.

### 4. The cache

Each source sits behind its own [cache](../internal/cache/rates.go). It looks for each day of the window in memory, and asks the source only for the span of the days it lacks, with one day more on each side where the window has it. If the same request is already on its way for another caller, this call joins it.

That shared request belongs to no caller. If this client gives up, it goes on for the others, with a time limit of its own of 14 seconds.

### 5. The adapter and the only way out

The [Hacienda adapter](../internal/adapter/hacienda/rates.go) builds the path and the query. It hands them to [`internal/upstream`](../internal/upstream/client.go), the only code of the server that makes an HTTP request. There is one client for each source in the process.

The client checks that these requests aren't paused, waits for its turn in the rate limit, and sends the request. An attempt gets 8 seconds. A connection error, a 502, a 503 or a 504 is retried once after a short random wait. Redirects aren't followed, so the BCCR token can't travel to another host.

### 6. When the source is down

On 2026-12-26, Hacienda's history endpoint answered 503. The retry gets a 503 too, so the client counts one failure and returns a `source_unavailable` error.

With no token, that is the answer. The message adds that the server can also read the BCCR when it runs on your own computer. The model gets no number to repeat.

With a token, the chain goes on to the BCCR, which answers.

### 7. The way back

The adapter reads each rate from the raw text of the JSON number. An answer that has a day nobody asked for, two different rates for one day, or a value that isn't a positive number is refused whole.

The cache keeps each day by its own date. The service takes March 16. The tool builds the result: the buy and sell rates with their dates, the name of the source for each, and a `sources` list with what the data is, its public documentation and when it was retrieved.

## The date rule

- A past date gets its own rate or none. Weekends and holidays have their own rates, so the server never moves a date to a business day.
- If no source has a past date, and every source answered, the result is `not_found`. It names the closest rates up to 7 days away, if there are any. If a source failed, the result is that failure and not `not_found`, because that source might have had the date.
- Today is different. A source can be late, so if it shows an older date the next one is asked. If none has today's rate, the newest one found is given, at most 7 days old, with a note that says its date.
- A rate dated after today is never used. The BCCR publishes tomorrow's rate in the afternoon. If Hacienda's current rate is already tomorrow's, the server looks for today's in Hacienda's history, and then in the next source.

## Money without floats

No `float32` or `float64` holds an amount or a rate. Values are [`decimal.Decimal`](https://github.com/shopspring/decimal), and they leave the server as JSON strings.

- A rate is parsed from the bytes that the source sent. Its form and length are checked first, because a huge exponent can exhaust memory.
- An amount arrives as text. A JSON number fails its item, because zeros can be lost on the way. An amount with exactly three decimals, such as `1.500`, fails too: it can mean 1500 or 1.50.
- Rounding is half-up to 2 decimals, once. Dividing colones by the rate rounds directly, not after a first rounding.
- A total adds the rounded amounts, so it matches what the reader sees.

[A test](../internal/domain/nofloats_test.go) reads every Go file under `internal/`. It fails on `float32`, `float64`, a float literal, and a fixed list of names: `ParseFloat`, `Float64`, `InexactFloat64` and the decimal constructors that start with `NewFromFloat`. It doesn't see a float that another function returns, such as `Duration.Seconds`.

## Limits and pauses

Hacienda blocks an IP for 10 minutes above 10 requests per second. A server that many people use shares one IP, so the protection is in the process.

Each process sends Hacienda at most 2 requests per second, with a burst of 4, and the BCCR at most 1. Retries count against the limit. A setting of the HTTP server can lower Hacienda's rate to 1, and nothing raises it. A call that would wait more than 5 seconds for its turn, or past its deadline, doesn't wait: it gets `busy` at once, with the time to retry.

[Pauses](../internal/upstream/pause.go) stop requests that are likely to fail:

- **3 failures in a row** pause that endpoint for 60 seconds. A timeout, a connection error, an unreadable body, a redirect, a 401 and any 5xx count. Other 4xx don't, because odd input can cause them.
- **5 answers of 403 in a row** pause that endpoint for 60 seconds. Hacienda's firewall answers 403 to input it dislikes, so anyone can cause one. It must not turn off the rest.
- **A 429** pauses every request to that source for at least 10 minutes, longer if `Retry-After` says so, up to a day.

## The cache, and what it can tell

The cache is in memory, with a size limit and least-recently-used eviction. Errors are never kept. An expired entry isn't served because a source is down.

| Data | Kept for |
|---|---|
| A rate of a past day, or today's once it is dated today | Until it is evicted. A published rate doesn't change |
| Today's answer while the source shows an earlier date | 10 minutes |
| A day without a rate, between two days that have one in the same answer | 1 hour |
| A taxpayer | A random time between 6 and 12 hours |
| An ID that Hacienda doesn't have | A random time between 30 and 60 minutes |
| A CABYS search or code | 24 hours |
| A CABYS code that doesn't exist | 1 hour |
| An indicator with values | 6 hours |

A cache that everyone shares says something about the others. A CABYS, exchange rate or indicator answer keeps its original `retrieved_at`, so on a shared server it tells that someone asked for the same data before, and when. Only a taxpayer hides it, because only that is about someone. An answer about a taxpayer has no retrieval time, and a cached one has the same fields and the same note as a new one. Still, someone who tries can learn that an ID was looked up: a cached answer comes faster, it comes while Hacienda fails or is paused, and it can be out of date.

Whoever keeps asking also sees when the answer is dropped, and can work back to when it was looked up. So that time is random, which places the lookup in a window of 6 hours, or of 30 minutes for an ID that Hacienda doesn't have, or less if they started to ask soon after it. One case is more exact. Whoever fills the cache with 5,000 other lookups, which takes about 40 minutes at Hacienda's limit, leaves in it only what was asked for since they began. Nothing tells who looked an ID up.

## Typed errors

A failure is a [`domain.Error`](../internal/domain/errors.go) with a kind, a message for the model, and the source and retry time when they apply.

| Kind | Meaning |
|---|---|
| `invalid_input` | The input is malformed, out of range or in the future |
| `not_found` | The source answered and has no such record |
| `not_supported` | The input is valid, but the source can't look it up yet |
| `source_unavailable` | The source failed, timed out or answered something unusable |
| `busy` | This server is at its own limit towards the source |
| `internal` | A bug |

"This ID isn't registered" and "Hacienda is down" lead to different decisions, so a failure that the source shows is never `not_found`. A source that leaves days out of its answer without saying so can still turn up as `not_found`. For a taxpayer, a 404 means `not_found` only with Hacienda's own JSON body. A gateway's error page doesn't read as "not registered".

A bug goes to the log, and the client learns only that there is one. In `convert_currency`, each item has its own result or error, so one bad invoice doesn't discard the rest.

## stdio and HTTP

Both commands wire the same tools in [`internal/cli`](../internal/cli/wire.go).

| | `costa-rica-mcp` | `costa-rica-mcp serve` |
|---|---|---|
| Transport | stdio, one client for each process | Streamable HTTP, without sessions |
| BCCR | Used when `BCCR_TOKEN` is set | Only with `--bccr` too |
| Inbound limits | None | For each address and in all |
| Stopping | Ends at once | Waits up to 25 seconds for the requests in flight |

The HTTP server takes requests from strangers, so it also limits their size and time, refuses a list of messages in one body and a browser's request from another site, and can check the `Host`. See the [deployment guide](deployment.md). Run one instance only: the limits and the cache live in memory.

## The packages

`domain` imports nothing from the project. `rates` and `territory` import only `domain`. `tools` never imports an adapter: it declares the interfaces it needs, and `cli` passes in what implements them. The linter checks these rules, in [`.golangci.yml`](../.golangci.yml).

The territorial division and the ID formats need no source. The division is a JSON file built into the binary. To add to the server, see [Adding a tool](adding-a-tool.md).
