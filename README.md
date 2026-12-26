# costa-rica-mcp

[![CI](https://github.com/arielcr/costa-rica-mcp/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/arielcr/costa-rica-mcp/actions/workflows/ci.yml)
[![Go version](https://img.shields.io/github/go-mod/go-version/arielcr/costa-rica-mcp)](go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/arielcr/costa-rica-mcp.svg)](https://pkg.go.dev/github.com/arielcr/costa-rica-mcp)
[![License: MIT](https://img.shields.io/github/license/arielcr/costa-rica-mcp)](LICENSE)

[Install](#installation) · [Quick start](#quick-start) · [Usage](#usage) · [Exchange rates](#exchange-rates) · [Sources](#sources-and-dates) · [Limitations](#known-limitations) · [En español](#en-español)

An open-source [MCP](https://modelcontextprotocol.io) server, written in Go, that gives AI agents official Costa Rican public data: exchange rates, taxpayers, the CABYS catalog, the territorial division and ID formats.

It is an independent project. It is not affiliated with the BCCR (Banco Central de Costa Rica), the Ministerio de Hacienda or any government body.

It runs on your computer, and your MCP client starts it over stdio. You can also [run it as an HTTP server](#run-the-server-yourself). A public remote connector, to use without installing anything, is planned and there is none yet.

## Why

An agent with only web search answers Costa Rican questions badly. It can mix the BCCR reference exchange rate with Monex prices, return rates from Bolivia or the Dominican Republic, or look up a Costa Rican ID in the tax agency of Colombia or Peru.

With this server, one tool call returns the value from an official source, with that source and its date. When the server can't get it, the answer is an error, not a guess: a clear error is better than a plausible wrong number.

## Installation

You need [Go](https://go.dev/dl/) 1.26 or later.

```sh
go install github.com/arielcr/costa-rica-mcp/cmd/costa-rica-mcp@latest
```

Or from a clone:

```sh
git clone https://github.com/arielcr/costa-rica-mcp.git
cd costa-rica-mcp
go install ./cmd/costa-rica-mcp
```

`go install` puts the binary in `$(go env GOPATH)/bin`, unless `GOBIN` is set. That directory has to be in your `PATH` for a client to find the binary by name. To check:

```sh
costa-rica-mcp version
```

## Quick start

### Claude Code

```sh
claude mcp add costa-rica -- costa-rica-mcp
```

This adds the server to the project in the current directory. Add `--scope user` after `add` to have it in all your projects.

### Claude Desktop

Open the app's config file from Settings, Developer, Edit Config. It is `claude_desktop_config.json`, in `~/Library/Application Support/Claude/` on macOS and in `%APPDATA%\Claude\` on Windows. Add the server, then restart the app:

```json
{
  "mcpServers": {
    "costa-rica": {
      "command": "/full/path/to/costa-rica-mcp"
    }
  }
}
```

Use the full path, because the app doesn't read your shell's `PATH`. This prints it on macOS and Linux:

```sh
echo "$(go env GOPATH)/bin/costa-rica-mcp"
```

On Windows the file is `costa-rica-mcp.exe`, and each `\` of its path is written `\\` in the JSON.

Then ask something, such as "¿A cuánto está el dólar hoy en Costa Rica?" (what is the dollar rate in Costa Rica today?).

### BCCR token (optional)

Without a token, exchange rates come from the Ministerio de Hacienda, and [past dates don't work for now](#past-dates). With `BCCR_TOKEN` set, the server also asks the BCCR when Hacienda can't answer or doesn't show today's rate yet, and it has one more tool, [`get_indicator`](#economic-indicators). To get a free token, sign in to the [BCCR indicators site](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/), open My profile and choose Generate token.

In Claude Code (if you already added the server, run `claude mcp remove costa-rica` first):

```sh
claude mcp add costa-rica -e BCCR_TOKEN=your-token -- costa-rica-mcp
```

In Claude Desktop:

```json
{
  "mcpServers": {
    "costa-rica": {
      "command": "/full/path/to/costa-rica-mcp",
      "env": {
        "BCCR_TOKEN": "your-token"
      }
    }
  }
}
```

The token stays in that client's config file, in plain text. The `claude` command also stays in your shell's history. The server reads the token from the environment only and never logs it.

## Run the server yourself

`costa-rica-mcp serve` serves the same tools over Streamable HTTP, at `POST /mcp`, without sessions. `GET /healthz` says that the process is up and asks no source. There is no public server yet.

`serve` is not in v0.1.0, which is what `@latest` installs. Until a release has it, build it from the `main` branch:

```sh
go install github.com/arielcr/costa-rica-mcp/cmd/costa-rica-mcp@main
```

Start the server. It runs until you stop it:

```sh
costa-rica-mcp serve
```

Then, in another terminal, connect a client to it. If you followed the [Quick start](#quick-start), run `claude mcp remove costa-rica` first, because that name exists already:

```sh
claude mcp add --transport http costa-rica http://127.0.0.1:8080/mcp
```

**It has no sign-in: anyone who can reach the address can use it.** It speaks plain HTTP, so put TLS in front of it before you open it to others.

**Run one instance only.** The limits towards the sources, their pauses and the cache live in the process's memory. Every extra instance sends Hacienda as many requests again, and Hacienda blocks an IP for 10 minutes above 10 requests per second.

| Flag | Variable | Default | What it does |
|---|---|---|---|
| `--addr` | `COSTA_RICA_MCP_ADDR` | `127.0.0.1:8080` | Where it listens |
| `--public-host` | `COSTA_RICA_MCP_PUBLIC_HOST` | none | The name it is reached by. Then only that name and the loopback ones are accepted. Set it behind a proxy on the same machine: without it, the requests that the proxy passes on get a 403 |
| `--trusted-proxies` | `COSTA_RICA_MCP_TRUSTED_PROXIES` | `0` | How many proxies are in front, to take each client's address from `X-Forwarded-For`. With `0` the header is ignored |
| `--hacienda-rps` | `COSTA_RICA_MCP_HACIENDA_RPS` | `2` | Requests per second to Hacienda: 1 or 2 |
| `--bccr` | `COSTA_RICA_MCP_BCCR` | off | Serves the BCCR's data too, with the token in `BCCR_TOKEN`. Use it only with the BCCR's authorization |

A flag wins over its variable. Without `--bccr`, `BCCR_TOKEN` is ignored.

It takes 10 requests per second from each address, with bursts of 40, and 50 per second in all, and answers 429 above that. Behind a proxy, set `--trusted-proxies`, or all clients count as one, and let nothing else reach the port. A request has up to 64 KB and 5 seconds to arrive, carries one message and ends within 25 seconds, or about 30 if the client doesn't read its answer. A request that a browser sends from another site is refused. On SIGTERM it lets the calls in flight finish.

To run it in a container for others, follow the [deployment guide](docs/deployment.md).

## Usage

Ask in English or in Spanish. The client picks the tool.

| Tool | What it does | A question it answers |
|---|---|---|
| `get_exchange_rate` | Buy and sell reference rate of the US dollar: today, one date or up to 92 days | "What is the dollar rate today?" |
| `convert_currency` | Converts up to 100 amounts between USD and CRC, each with its own date | "What do these five dollar invoices add up to in colones?" |
| `get_indicator` | Three interest rates (tasa básica pasiva, monetary policy rate and effective rate in dollars) or year-on-year inflation. Needs a [BCCR token](#bccr-token-optional) | "What is the tasa básica pasiva today?" |
| `lookup_taxpayer` | Name, regime, tax status and economic activities of an ID in Hacienda's registry | "What are the economic activities of cédula jurídica 4-000-042149?" |
| `search_cabys` | Searches the CABYS catalog of goods and services by description | "Which CABYS code is web development?" |
| `get_cabys` | Description, IVA rate and category path of a 13-digit CABYS code | "What IVA does code 8314100000200 have?" |
| `find_territory` | Provinces, cantons and districts, with their codes | "Which districts does the canton of Barva have?" |
| `validate_id` | Whether an ID has a valid format, and which types it fits | "Is 4-000-042149 a valid cédula?" |

`validate_id` and `find_territory` work offline. `get_indicator` asks the BCCR. The other tools ask Hacienda, and the exchange rate tools can also ask the BCCR.

### Examples

These are real answers, recorded on 2026-12-25 and 2026-12-26 in Claude Code (model `claude-opus-5-6`) with this server as its only tool. The first three had no BCCR token. The wording is the model's, so yours will differ.

**Today's rate.** Asked "¿A cuánto está el dólar hoy en Costa Rica?" (what is the dollar rate in Costa Rica today?), it called `get_exchange_rate`:

> Dólar hoy, 25 de diciembre de 2026:
>
> - **Compra:** ₡444,60
> - **Venta:** ₡451,81
>
> Es el tipo de cambio de referencia del BCCR, publicado por el Ministerio de Hacienda (consultado el 25/12/2026). El precio en la ventanilla de cada banco puede variar.

**Three invoices in one call.** Asked "Tengo estas facturas de hoy: F-101 por $1.500,75, F-102 por $320 y F-103 por ₡85.000. ¿Cuánto suman en colones, con el tipo de cambio que pide la ley?" (I have these invoices from today. What do they add up to in colones, at the rate that the law asks for?), it called `convert_currency` once. The amount written "$1.500,75" reached the tool as `1500.75`:

> **Suman ₡907.633,06**, con el tipo de cambio de venta de hoy: ₡451,81 por dólar.
>
> | Factura | Monto | En colones |
> |---|---|---|
> | F-101 | $1.500,75 | ₡678.053,86 |
> | F-102 | $320,00 | ₡144.579,20 |
> | F-103 | ₡85.000,00 | ₡85.000,00 |
> | **Total** | | **₡907.633,06** |
>
> El artículo 15 de la Ley del IVA pide el tipo de cambio de venta de la fecha del hecho generador, que puede no ser la de la factura. Usé hoy para F-101 y F-102. Si la venta o el servicio fue otro día, pasame la fecha y recalculo.
>
> Fuente: tipo de cambio de referencia del BCCR, publicado por el Ministerio de Hacienda, 25/12/2026.

**A past date while Hacienda's history was down.** Asked "What was Costa Rica's official USD exchange rate on March 16, 2026?", it called `get_exchange_rate`, got an error twice and gave no number:

> I couldn't get the March 16, 2026 rate. The source, Ministerio de Hacienda, gave no usable answer on two attempts. I won't quote a figure from memory because it could be wrong.
>
> Options:
> - **Retry later:** ask me again, since the error says to try again later.
> - **Use the central bank (BCCR) as a source:** if the `costa-rica` server runs on your own computer, set a free BCCR token in `BCCR_TOKEN`.
> - **Check it yourself:** look up the "tipo de cambio de referencia" (compra/venta) for that date on the BCCR site, https://www.bccr.fi.cr.

**The same question with a BCCR token.** Hacienda's history was still down, so the server asked the BCCR:

> BCCR reference rate for March 16, 2026, in colones per US dollar:
>
> - **Buy (compra):** ₡466.60
> - **Sell (venta):** ₡472.88
>
> Source: [Banco Central de Costa Rica](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/), rate dated 2026-03-16.

**An economic indicator, with the token.** Asked "¿Cuál fue la inflación interanual de Costa Rica en marzo de 2026?" (what was Costa Rica's year-on-year inflation in March 2026?), it called `get_indicator`:

> **−2,09 %**: los precios bajaron respecto a marzo de 2025.
>
> Fuente: [Banco Central de Costa Rica](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/), indicador 98407 (variación interanual del IPC), dato al 31 de marzo de 2026, consultado el 26 de diciembre de 2026.

## Exchange rates

- **Which rate.** The BCCR reference rate, buy (compra) and sell (venta). It is not the rate of a bank's window (ventanilla) or of Monex.
- **Sell by default.** Conversions use the sell rate unless you ask for buy. [Article 15 of the Ley del IVA](https://www.asamblea.go.cr/sd/Documents/BIBLIOTECADIGITAL/DOCUMENTOS/LEYES/LEY%206826-LEY%20DEL%20IMPUESTO%20SOBRE%20EL%20VALOR%20AGREGADO.pdf) asks for the sell rate in force at the taxable event (hecho generador), which may not be the day of the invoice. The server uses the date you give it. This is not tax advice.
- **Weekends and holidays** have their own rate. The server never moves a date to a business day.
- **Today.** "Today" is the date in Costa Rica. If no source shows today's rate yet, you get the latest one found, at most 7 days old, with a note that says its date. A future date is an error.
- **A past date without a rate is an error**, never another day's rate. The error names the closest published rates up to 7 days away, if there are any, so that you can choose one. In a range, that date is listed as missing.
- **Rounding.** Converted amounts are rounded half-up to 2 decimals, and a total adds the rounded amounts. The rate is never rounded. Invoicing software should take the rate and compute its own lines.
- **Amounts** use a dot for decimals and no thousands separator. The model is told to write your "1.500,75" as `1500.75`. An amount with exactly three decimals, such as `1.500`, is rejected, because it can mean 1500 or 1.50. The error gives both, so that the right one can be sent. Three real decimals are sent as four: `1.1250`. An amount is sent as text: an item with a JSON number is rejected, because zeros can be lost on the way, and the other items are converted. Check the amounts in the answer.

### Past dates

Hacienda's endpoint for historical rates has answered 503 every time it was tried, last on 2026-12-26. Until it works, a past date returns an error without a [BCCR token](#bccr-token-optional). Today's rate works, with one possible exception. The BCCR publishes the next day's rate in the afternoon: if Hacienda's current rate moves to it before midnight, today's rate fails until midnight without a token, unless the server already had it in memory. So far this has only been checked on a holiday.

With a token, the server asks the BCCR for those dates. On 2026-12-26 the BCCR had a rate for each of the last 368 days, weekends and holidays included.

## Economic indicators

With a [BCCR token](#bccr-token-optional), `get_indicator` gives four series of the BCCR:

| `indicator` | What it is | A value for |
|---|---|---|
| `tasa_basica_pasiva` | Tasa básica pasiva (TBP), an interest rate in percent | every day |
| `tasa_politica_monetaria` | Tasa de política monetaria (TPM), an interest rate in percent | every day |
| `tasa_efectiva_dolares` | Tasa efectiva en dólares (TED), the effective interest rate in dollars, in percent | every day |
| `inflacion_interanual` | Change of the consumer price index (IPC) over twelve months, in percent | each month |

- **A date means the latest value dated that day or before.** A month's value of inflation is dated on its last day. When the value isn't of the day asked, or of its month, the result says so.
- **An old value is never given as the latest.** It looks 7 days back for an interest rate and 75 for inflation, and then answers `not_found`. The BCCR replaces a series with another one from time to time, and the former one keeps answering.
- A range has up to 366 days. Values are shown as published, and can be negative. A future date is an error.

## Sources and dates

| Data | Source |
|---|---|
| Exchange rates | BCCR reference rate, as published by the [Ministerio de Hacienda API](https://api.hacienda.go.cr/docs/), or by the BCCR with your token |
| Economic indicators | The [BCCR indicators service](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/), with your token |
| Taxpayers and CABYS | [Ministerio de Hacienda API](https://api.hacienda.go.cr/docs/) |
| ID formats | Hacienda's [Anexos y Estructuras v4.4](https://www.hacienda.go.cr/docs/ANEXOS_Y_ESTRUCTURAS_V4.4.pdf), updated 2026-04-22 |
| Territorial division | [Decreto Ejecutivo 44882-MGP](https://www.imprentanacional.go.cr/pub/2025/01/28/ALCA12_28_01_2025.pdf) (2025-01-28) and the [laws published on 2025-05-30](https://www.imprentanacional.go.cr/pub/2025/05/30/ALCA69_30_05_2025.pdf), checked on 2026-12-25: 7 provinces, 84 cantons and 494 districts |

- Every result names its source and, except for a taxpayer, says when the data was retrieved, or for the built-in data, last checked. Hacienda gives no publication date for a taxpayer or a CABYS code, and the result says so. A conversion that uses no rate, because everything is already in the target currency, has no source to name.
- Answers are cached in memory: taxpayers for up to 12 hours, CABYS for 24, indicators for 6. A cached answer keeps its original retrieval time. That of a taxpayer has none, because it would tell that someone else had looked up the same ID, and when: it says that it can be up to 12 hours old.
- A failure has a kind, such as `not_found` (no such record came back) or `source_unavailable` (the source failed). A source that leaves days out of its answer without saying so can turn up as `not_found`. A call that doesn't match a tool's schema is rejected with a plain text message instead.
- Logs go to stderr. They never hold parameters, results, IDs, names, IP addresses or tokens.

## Known limitations

- Currencies are USD and CRC only.
- `validate_id` checks the format only. It doesn't say whether an ID exists or whose it is.
- A cédula jurídica with a digit too many, such as `2100-0042005`, can pass as a DIMEX: 11 digits fit one, and no official source says how a DIMEX is grouped.
- IDs with letters can't be looked up yet: Hacienda's lookup doesn't support them.
- CABYS search results come in Hacienda's order, and the first one may not be the right one.
- The territorial division is built into the binary. A later law needs a new version.
- Past exchange rates need a BCCR token for now: see [Past dates](#past-dates).
- Over stdio, each client session starts its own server, which sends Hacienda at most 2 requests per second, with bursts of 4. Several busy sessions on one network add up, and Hacienda blocks an IP for 10 minutes above 10 requests per second.
- There is no public remote connector yet.
- `get_indicator` has four series only. Another of the BCCR's indicators can't be asked for.

## How it is built

- One Go binary on the [official MCP SDK](https://github.com/modelcontextprotocol/go-sdk). Adapters for each source sit behind small interfaces, and a lint rule checks which package may import which.
- No binary floating point holds an amount or a rate. A test fails if a float appears in the code.
- One HTTP client limits, retries and pauses the requests to each source.
- `go test ./...` needs no network. Tests of time use a fake clock, and a golden file shows any change to what the model reads.

`make lint test` runs the checks, with [golangci-lint](https://golangci-lint.run) 2.x. The [design](docs/specs/2026-12-25-costa-rica-mcp-design.md) has the reasons, and the [plan](docs/plans/2026-12-25-costa-rica-mcp-plan.md) the order of work. Changes are in the [changelog](CHANGELOG.md).

## Related projects

| Project | Covers | Difference |
|---|---|---|
| [mcp-hacienda-cr](https://github.com/jmnzcn/mcp-hacienda-cr) | Today's rate, taxpayer, CABYS, exemptions, invoice XML checks | stdio only, PolyForm Noncommercial license |
| [ticorates](https://github.com/jonach1998/ticorates) | BCCR rates in 43 currencies, with history | Rates only, remote and local, MIT |
| [hacienda-cr](https://github.com/DojoCodingLabs/hacienda-cr) | Issues electronic invoices | Complementary: this server doesn't issue them |

costa-rica-mcp is one MIT binary that adds the territorial division and ID validation, and cites the source and date in its answers.

## En español

costa-rica-mcp es un servidor MCP de código abierto que le da a un asistente de IA datos públicos oficiales de Costa Rica.
Responde el tipo de cambio de referencia del dólar y convierte montos entre dólares y colones.
Con un token gratuito del BCCR, también da la tasa básica pasiva, la tasa de política monetaria, la tasa efectiva en dólares y la inflación interanual.
Consulta contribuyentes por cédula, códigos CABYS y su IVA, provincias, cantones y distritos, y revisa el formato de una cédula.
Se instala en su computadora y funciona con Claude Code o Claude Desktop.
Para instalarlo se necesitan Go y una terminal.
Las conversiones usan el tipo de cambio de venta, salvo que usted pida el de compra; no es el de ventanilla, y esto no es asesoría fiscal.
Para el tipo de cambio de fechas pasadas, por ahora necesita un token gratuito del BCCR.
Es un proyecto independiente: no es del BCCR, del Ministerio de Hacienda ni de ninguna institución del Gobierno.

## License

[MIT](LICENSE)
