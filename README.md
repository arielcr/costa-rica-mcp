<p><a name="banner"><img alt="costa-rica-mcp: Costa Rica's public data for AI agents, from the official sources. An independent MCP server, written in Go. A terminal shows an agent, asked in Spanish, search the CABYS catalog and answer 8314100000200, with 13% IVA and its source." src="docs/assets/banner.png" width="100%"></a></p>

<div align="center">

[![CI](https://github.com/arielcr/costa-rica-mcp/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/arielcr/costa-rica-mcp/actions/workflows/ci.yml)
[![Go version](https://img.shields.io/github/go-mod/go-version/arielcr/costa-rica-mcp)](go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/arielcr/costa-rica-mcp.svg)](https://pkg.go.dev/github.com/arielcr/costa-rica-mcp)
[![License: MIT](https://img.shields.io/github/license/arielcr/costa-rica-mcp)](LICENSE)

  <p>
    <a href="#use-it-without-installing-anything">Connect</a> ·
    <a href="#install-it-on-your-computer">Install</a> ·
    <a href="#usage">Usage</a> ·
    <a href="#how-it-works">How it works</a> ·
    <a href="#safety">Safety</a> ·
    <a href="README.es.md">En español</a>
  </p>
</div>

![Claude Code is asked, in Spanish, for the CABYS code of web page development. It calls this server twice, and answers 8314100000200, with 13% IVA and its source](docs/demo.gif)

<sub>A real session of Claude Code with this server as its only tool, recorded with [VHS](https://github.com/charmbracelet/vhs) from [`docs/demo.tape`](docs/demo.tape). The question is "What is the CABYS code for web page development?"</sub>

costa-rica-mcp is an open-source [MCP](https://modelcontextprotocol.io) server, written in Go, that gives an AI agent Costa Rica's official public data: the exchange rate of the US dollar, the taxpayers registered with Hacienda (the finance ministry and tax authority), CABYS (the official catalog of goods and services, with the VAT rate, or IVA, of each one), the territorial division and ID formats. An agent needs them to prepare an invoice, check a supplier or convert a price.

When the server can't get the data from a source, the answer is an error and not a guess. It is an independent project, not affiliated with the BCCR (Banco Central de Costa Rica), the Ministerio de Hacienda or any government body.

**You don't need to install anything:** [add the public server](#use-it-without-installing-anything) to Claude with its URL. You can also [install it on your computer](#install-it-on-your-computer), which adds the BCCR's indicators and past exchange rates with a free token, or [run a server of your own](#run-the-server-yourself) for others.

## What you can ask

One question for each tool. [Usage](#usage) has the tools and recorded answers.

- "What is the dollar rate today?"
- "What do these five dollar invoices add up to in colones?"
- "What is the tasa básica pasiva today?" (an interest rate; only with the server [on your computer](#install-it-on-your-computer) and a free BCCR token)
- "What are the economic activities of cédula jurídica 4-000-042149?" (the ID of a company or an institution)
- "Which CABYS code is web development?"
- "What IVA does code 8314100000200 have?"
- "Which districts does the canton of Barva have?"
- "Is 4-000-042149 a valid cédula?"

To try it in Claude Code, with nothing to install:

```sh
claude mcp add --transport http costa-rica https://costa-rica.mcp.arielorozco.com/mcp
claude "¿Cuál es el código CABYS para desarrollo de páginas web?"
```

With the server [on your computer](#install-it-on-your-computer), the first line is `claude mcp add costa-rica -- costa-rica-mcp`.

## Use it without installing anything

**This is the recommended way.** The server is public, and it asks for no sign-in and no token. This is its URL:

```text
https://costa-rica.mcp.arielorozco.com/mcp
```

The public server is free, and it may be down. It doesn't have:

- **The BCCR's indicators** (`get_indicator`).
- **Past exchange rates**, while Hacienda's [history endpoint is down](#past-dates).

To have both, [install the server](#install-it-on-your-computer) on your computer, create a free token on the [BCCR indicators site](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/) (My profile, Generate token) and set it as [`BCCR_TOKEN`](#bccr-token-optional).

Its log says which tool was called, and never who called it or what they asked. It has one cache for all its users, so someone who tries can learn that an ID was looked up, and roughly when, never by whom: see [Logs and privacy](docs/deployment.md#logs-and-privacy).

### In claude.ai

1. In [claude.ai](https://claude.ai), open **Plugins**, then **Connectors**.
2. Select **Add**, then **Add custom connector**.
3. Paste `https://costa-rica.mcp.arielorozco.com/mcp` and select **Continue**.
4. The name, "Costa Rica MCP (unofficial)", and the sign-in method, **No sign-in**, are detected automatically. Select **Add**.

It connects right away. Claude's [help page](https://claude.com/docs/connectors/custom/add-unlisted) has the current steps.

<img src="docs/demo-claude-ai.gif" width="640" alt="In claude.ai, Claude is asked, in Spanish, for the CABYS code of web page development. It uses the connector Costa Rica MCP (unofficial), and answers 8314100000200, with 13% IVA and its source">

<sub>A real claude.ai session with this connector, recorded on December 28, 2026. Only its start and end are trimmed, and the frame is cropped to the conversation. The question is "What is the CABYS code for web page development?" The paragraph about clients abroad is Claude's own, and not from the source.</sub>

### In Claude Code

```sh
claude mcp add --transport http costa-rica https://costa-rica.mcp.arielorozco.com/mcp
```

This adds the server to the project in the current directory. Add `--scope user` after `add` to have it in all your projects.

Then ask something, such as "¿A cuánto está el dólar hoy en Costa Rica?" (what is the dollar rate in Costa Rica today?).

### Other MCP clients

Any client that connects to remote MCP servers over Streamable HTTP can use the same URL, with no sign-in. These examples follow each client's documentation, and we haven't tested them with this server.

**VS Code**, with Copilot, in `~/.copilot/mcp-config.json` ([documentation](https://code.visualstudio.com/docs/agents/reference/mcp-configuration)):

```json
{
  "mcpServers": {
    "costa-rica": {
      "type": "http",
      "url": "https://costa-rica.mcp.arielorozco.com/mcp",
      "tools": ["*"]
    }
  }
}
```

**Grok Build (formerly Cursor)**, in `~/.cursor/mcp.json` ([documentation](https://docs.grok.com/build/agents-window/mcp)):

```json
{
  "mcpServers": {
    "costa-rica": {
      "url": "https://costa-rica.mcp.arielorozco.com/mcp"
    }
  }
}
```

**ChatGPT:** its [help page](https://help.openai.com/en/articles/12584461-connecting-custom-mcp-servers-in-chatgpt) has the steps, and says who can add a server.

## Install it on your computer

It takes a few more steps, and it adds:

- **The BCCR's indicators and past exchange rates**, with a free [BCCR token](#bccr-token-optional).
- **No public server in the middle.** Yours asks the sources directly, and works when the public one is down.

First get the program, in one of these three ways, and then add it to [Claude Code](#add-it-to-claude-code) or [Claude Desktop](#add-it-to-claude-desktop), which starts it by itself. Only `go install` needs Go.

### With Go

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

### Homebrew

```sh
brew install arielcr/tap/costa-rica-mcp
```

### Archives

The [releases page](https://github.com/arielcr/costa-rica-mcp/releases) has an archive for each system and processor, and a `checksums.txt` to check it with. A name such as `costa-rica-mcp_0.2.0_linux_amd64.tar.gz` has the version without its `v`, and the Windows ones end in `.zip`. For that file, on Linux:

```sh
sha256sum --ignore-missing -c checksums.txt
tar -xzf costa-rica-mcp_0.2.0_linux_amd64.tar.gz
./costa-rica-mcp version
```

Nobody has signed the binary, so macOS blocks one that came through a browser until its quarantine mark is taken off. The Homebrew install does that by itself. By hand:

```sh
xattr -dr com.apple.quarantine costa-rica-mcp
```

### Add it to Claude Code

```sh
claude mcp add costa-rica -- costa-rica-mcp
```

If you added the public server with that name, run `claude mcp remove costa-rica` first. `--scope user` after `add` adds it to all your projects.

### Add it to Claude Desktop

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

Use the full path, because the app doesn't read your shell's `PATH`. If your shell finds the binary, this prints it on macOS and Linux:

```sh
command -v costa-rica-mcp
```

On Windows, `where.exe costa-rica-mcp` does the same. If nothing is printed, give the path where you put the file: `go install` puts it in `$(go env GOPATH)/bin`, unless `GOBIN` is set.

On Windows the file is `costa-rica-mcp.exe`, and each `\` of its path is written `\\` in the JSON.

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

## Why costa-rica-mcp

The author asked three questions to an agent that only had web search (Claude Opus 5.5 in claude.ai, in December 2026), and then to an agent with this server.

### The official rate of March 16, 2026

**Web search only:** news articles with Monex prices and bank ranges, none of them the BCCR reference rate, and results from Bolivia and the Dominican Republic for the same date.

**With this server**, asked "What was Costa Rica's official USD exchange rate on March 16, 2026?": buy ₡466.60 and sell ₡472.88, from the Banco Central de Costa Rica. This needed a free BCCR token on the author's computer, because Hacienda's rate history was down. Without one, the agent got an error and gave no number. [Both answers are below](#get_exchange_rate-and-convert_currency).

### The CABYS code for web development

**Web search only:** general explanations and codes of other services, never the code asked for.

**With this server**, asked "What's the CABYS code for web development services?", the agent searched the catalog twice and answered:

> **`8314100000200`**: "Servicios de diseño y desarrollo de tecnologías de información para páginas web", 13% IVA.
>
> Related codes, also 13%, if the work isn't strictly a website:
>
> | Code | Description |
> |---|---|
> | `8314100000100` | Servicios de diseño y desarrollo de tecnologías de información para aplicaciones |
> | `8314100009900` | Servicios de diseño y desarrollo de aplicaciones informáticas, n.c.p. |
> | `8315100000000` | Servicios de hospedaje (hosting) de sitios web |
>
> Source: Ministerio de Hacienda, CABYS catalog (https://api.hacienda.go.cr/docs/), retrieved 2026-12-26. The source doesn't publish a date for the catalog.

### The taxpayer behind a public institution's cédula jurídica

**Web search only:** every result was from Colombia (DIAN) or Peru (SUNAT), none from Costa Rica.

**With this server**, asked "Is cédula jurídica 4-000-042149 registered with Hacienda, and what are its economic activities?", about a public university:

> Yes. 4-000-042149 is **Universidad de Costa Rica**, and its status with Hacienda is "Inscrito" (registered).
>
> It has one economic activity: **8530.1, Enseñanza universitaria** (university education), which is active and primary.
>
> - **Regime:** Régimen general
> - **Delinquent (moroso):** no
> - **Non-filer (omiso):** no
> - **Tax office:** Dirección de Grandes Contribuyentes Nacionales
>
> Source: [Ministerio de Hacienda](https://api.hacienda.go.cr/docs/). It publishes no date for this data, and the answer can be up to 12 hours old.

The answers with this server are real, recorded with `claude-opus-5-6` and this server as its only tool. The CABYS and taxpayer answers are from 2026-12-26. The wording is the model's, so yours will differ.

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

The quoted answers below are real, recorded on 2026-12-25 and 2026-12-26 in Claude Code (model `claude-opus-5-6`) with this server as its only tool. The wording is the model's, so yours will differ.

### `get_exchange_rate` and `convert_currency`

The reference rate of the US dollar, and conversions between dollars and colones. See [Exchange rates](#exchange-rates) for the rules. The first three answers here had no BCCR token.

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

### `get_indicator`

It exists only with a [BCCR token](#bccr-token-optional). See [Economic indicators](#economic-indicators).

**An economic indicator, with the token.** Asked "¿Cuál fue la inflación interanual de Costa Rica en marzo de 2026?" (what was Costa Rica's year-on-year inflation in March 2026?), it called `get_indicator`:

> **−2,09 %**: los precios bajaron respecto a marzo de 2025.
>
> Fuente: [Banco Central de Costa Rica](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/), indicador 98407 (variación interanual del IPC), dato al 31 de marzo de 2026, consultado el 26 de diciembre de 2026.

### `lookup_taxpayer`, `search_cabys` and `get_cabys`

`lookup_taxpayer` takes an ID as people write it, with or without dashes, and looks up by ID only, not by name. `search_cabys` takes words in Spanish and shows up to 25 matches, 10 unless asked otherwise. `get_cabys` takes a 13-digit code. Recorded answers are above, for a [taxpayer](#the-taxpayer-behind-a-public-institutions-cédula-jurídica) and for a [CABYS search](#the-cabys-code-for-web-development).

### `find_territory` and `validate_id`

Both work offline. `find_territory` takes a name or an official code and returns each match with its full path, at most 25. `validate_id` checks the format of a cédula física, a cédula jurídica, a DIMEX or a NITE.

## Exchange rates

- **Which rate.** The BCCR reference rate, buy (compra) and sell (venta). It is not the rate of a bank's window (ventanilla) or of Monex.
- **Sell by default.** Conversions use the sell rate unless you ask for buy. [Article 15 of the Ley del IVA](https://www.asamblea.go.cr/sd/Documents/BIBLIOTECADIGITAL/DOCUMENTOS/LEYES/LEY%206826-LEY%20DEL%20IMPUESTO%20SOBRE%20EL%20VALOR%20AGREGADO.pdf) asks for the sell rate in force at the taxable event (hecho generador), which may not be the day of the invoice. The server uses the date you give it. This is not tax advice.
- **Weekends and holidays** have their own rate. The server never moves a date to a business day.
- **Today.** "Today" is the date in Costa Rica. If no source shows today's rate yet, you get the latest one found, at most 7 days old, with a note that says its date. A future date is an error.
- **A past date without a rate is an error**, never another day's rate. The error names the closest published rates up to 7 days away, if there are any, so that you can choose one. In a range, that date is listed as missing.
- **Rounding.** Converted amounts are rounded half-up to 2 decimals, and a total adds the rounded amounts. The rate is never rounded. Invoicing software should take the rate and compute its own lines.
- **Amounts** use a dot for decimals and no thousands separator. The model is told to write your "1.500,75" as `1500.75`. An amount with exactly three decimals, such as `1.500`, is rejected, because it can mean 1500 or 1.50. The error gives both, so that the right one can be sent. Three real decimals are sent as four: `1.1250`. An amount is sent as text: an item with a JSON number is rejected, because zeros can be lost on the way, and the other items are converted. Check the amounts in the answer.

### Past dates

Hacienda's endpoint for historical rates has answered 503 every time it was tried, last on 2026-12-28. Until it works, a past date returns an error without a [BCCR token](#bccr-token-optional). Today's rate works, with one possible exception. The BCCR publishes the next day's rate in the afternoon: if Hacienda's current rate moves to it before midnight, today's rate fails until midnight without a token, unless the server already had it in memory. On Monday, December 28, 2026, it hadn't moved at 19:43. Later in the evening it has only been checked on a holiday.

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
- Answers are cached in memory: taxpayers for up to 12 hours, CABYS for 24, indicators for 6. A cached answer keeps its original retrieval time. A taxpayer's answer has no retrieval time, because the time would tell that someone else had looked up the same ID, and when. It says instead that it can be up to 12 hours old.
- A failure has a kind, such as `not_found` (no such record came back) or `source_unavailable` (the source failed). A source that leaves days out of its answer without saying so can turn up as `not_found`. A call that doesn't match a tool's schema is rejected with a plain text message instead.

## Run the server yourself

`costa-rica-mcp serve` serves the same tools over Streamable HTTP, at `POST /mcp`, without sessions. `GET /healthz` says that the process is up and asks no source.

Start the server. It runs until you stop it:

```sh
costa-rica-mcp serve
```

Then, in another terminal, connect a client to it. If you have already added a server with the name `costa-rica`, run `claude mcp remove costa-rica` first:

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

The image at `ghcr.io/arielcr/costa-rica-mcp`, for amd64 and arm64, runs this same server in a container:

```sh
docker run --rm --read-only --cap-drop ALL -p 127.0.0.1:8080:8080 ghcr.io/arielcr/costa-rica-mcp:latest
```

To put it on the internet for others, follow the [deployment guide](docs/deployment.md). The public server follows it too.

## How it works

- One Go binary on the [official MCP SDK](https://github.com/modelcontextprotocol/go-sdk). A tool that asks a source declares what it needs as a small interface, and a lint rule checks which package may import which.
- Exchange rates come from a chain of sources, asked in order. A past date gets its own rate or none.
- No binary floating point holds an amount or a rate. A test fails on a float type, a float literal or a known float function under `internal/`.
- One HTTP client per source limits, retries and pauses the requests to it. A cache in memory keeps what it answered.
- `go test ./...` needs no network. Tests of time use a fake clock, and a golden file shows any change to the tools' names, descriptions and schemas.

[How it works](docs/how-it-works.md) follows one question from the client to the source and back.

## Safety

- **Read-only.** No tool changes or writes anything.
- **Logs** go to stderr. They never hold parameters, results, IDs, names, clients' IP addresses or tokens. In stdio mode, only the protocol writes to stdout.
- **Answers** never carry your token or the address of a request. A taxpayer's answer doesn't say when it was fetched.
- **Limits.** Each server process sends Hacienda at most 2 requests per second, with bursts of 4, and the BCCR at most 1. No setting raises them. After repeated failures it pauses the requests of that kind.

## Known limitations

- Currencies are USD and CRC only.
- `validate_id` checks the format only. It doesn't say whether an ID exists or whose it is.
- A cédula jurídica with a digit too many, such as `2100-0042005`, can pass as a DIMEX: 11 digits fit one, and no official source says how a DIMEX is grouped.
- IDs with letters can't be looked up yet: Hacienda's lookup doesn't support them.
- CABYS search results come in Hacienda's order, and the first one may not be the right one.
- The territorial division is built into the binary. A later law needs a new version.
- Past exchange rates need a BCCR token for now, so the public server doesn't have them: see [Past dates](#past-dates).
- Over stdio, each client session starts its own server, which sends Hacienda at most 2 requests per second, with bursts of 4. Several busy sessions on one network add up, and Hacienda blocks an IP for 10 minutes above 10 requests per second.
- `get_indicator` has four series only. Another of the BCCR's indicators can't be asked for.

## Contributing

Issues and pull requests are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) covers the make targets, the tests and the conventions, and [Adding a tool](docs/adding-a-tool.md) walks through a change. The [design](docs/specs/2026-12-25-costa-rica-mcp-design.md) has the reasons and is the source of truth, the [plan](docs/plans/2026-12-25-costa-rica-mcp-plan.md) has the order of work, and changes are in the [changelog](CHANGELOG.md).

## Related projects

| Project | Covers | Difference |
|---|---|---|
| [mcp-hacienda-cr](https://github.com/jmnzcn/mcp-hacienda-cr) | Today's rate (dollar and euro), taxpayers, CABYS, tax exemptions, checks of an electronic invoice's XML | Runs over stdio, from npm. PolyForm Noncommercial license |
| [ticorates](https://github.com/jonach1998/ticorates) | BCCR rates in 43 currencies, with history and conversion | Exchange rates only. Remote server with no token, local server and REST API. MIT |
| [hacienda-cr](https://github.com/DojoCodingLabs/hacienda-cr) | Electronic invoices: SDK, CLI and MCP server | Complementary: this server makes no invoices. MIT |

costa-rica-mcp is one MIT binary. It also has tools for the territorial division and ID formats, and its results name their [source](#sources-and-dates).

## License

[MIT](LICENSE)
