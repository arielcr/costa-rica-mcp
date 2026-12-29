# costa-rica-mcp: design

Status: approved on 2026-12-25. Section 5.2 is checked again when the results of 5.7 come in.
Date: 2026-12-25

Items marked **(call)** are choices made while writing this document rather than stated requirements. They were reviewed and approved with the rest.

## 1. Intent

costa-rica-mcp is an open-source MCP server, written in Go, that gives AI agents reliable access to Costa Rica's public data: exchange rates, taxpayers, the CABYS catalog, the territorial division and ID formats.

An agent with only web search answers these questions badly. It mixes the BCCR reference rate with Monex prices, returns rates from Bolivia or the Dominican Republic, and looks up Costa Rican IDs in Colombia's and Peru's tax agencies. With this server, one tool call returns the official value with its source and date.

It is a public portfolio project. Someone reading the repository should see senior-level, idiomatic Go, and someone connecting it should get answers they can use in an invoice. Code quality, structure and documentation count as much as features.

### Goals

- Every answer comes from an official source, and says which one and for what date.
- An answer is right or it is an error. The server never guesses, and never presents an old value as the current one.
- One binary serves both a developer's machine (stdio) and a public endpoint (Streamable HTTP) that non-developers add as a connector.
- The remote server can't get its IP address blocked by a government service through its own traffic.
- Adding a tool never touches the server beyond one registration line.

### Non-goals

- Issuing, signing or validating electronic invoices. [hacienda-cr](https://github.com/DojoCodingLabs/hacienda-cr) issues them, and the README points there.
- Currencies other than USD and CRC.
- Proving that an ID belongs to a person. ID validation checks the format only.
- Tax advice. The server states the rule it applies and where it comes from.
- Writing anything anywhere. Every tool is read-only.

### Anti-goals

- A plausible wrong number. A clear error is always better.
- Looking official. The name, the README and the server's own description say that the project is independent and not affiliated with the BCCR, Hacienda or any government body.
- Being a burden on public services.

## 2. Sources, as verified on 2026-12-25

| Source | Used for | Access | Limits and terms |
|---|---|---|---|
| [Hacienda API](https://api.hacienda.go.cr/docs/) `/indicadores/tc/dolar` | Today's rate | Public | Over 10 requests/s for 120 s, or 20/s for 5 s, blocks the IP for 10 minutes. The docs ask for caching and controlled retries |
| Hacienda API `/indicadores/tc/dolar/historico?d=&h=` | Rates by date | Public, documented | Same limits. **Returned 503 on all five tries on 2026-12-25** |
| Hacienda API `/fe/ae?identificacion=` | Taxpayer | Public | Same limits. Documented as 9 to 12 digits, numeric |
| Hacienda API `/fe/cabys?q=` and `?codigo=` | CABYS | Public | Same limits |
| [BCCR SDDE API](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/), base `https://apim.bccr.fi.cr/SDDE/api/Bccr.GE.SDDE.Publico.Indicadores.API` | Rates by date, indicators | Free personal token | 429 exists, but no threshold is published. The old SOAP service is gone (404) |
| [Decreto Ejecutivo 44882-MGP](https://www.imprentanacional.go.cr/pub/2025/01/28/ALCA12_28_01_2025.pdf) and [later laws](https://www.imprentanacional.go.cr/pub/2025/05/30/ALCA69_30_05_2025.pdf) | Territorial division | Public PDFs | Public legal texts |
| [Anexos y Estructuras v4.4](https://www.hacienda.go.cr/docs/ANEXOS_Y_ESTRUCTURAS_V4.4.pdf) | ID formats, rounding, rate for invoices | Public PDF | Reference only |

**BCCR terms.** The [terms of use](https://www.bccr.fi.cr/cr/es/terminos-de-uso.html) of the BCCR website allow personal, business and organizational use, and forbid distributing or transmitting its content without authorization. They don't say whether the API is covered. Two decisions follow:

- The CABYS catalog, which the BCCR publishes as an Excel file, isn't embedded. It is queried live from Hacienda.
- The remote server doesn't serve BCCR data unless the BCCR authorizes it. The author is asking for permission separately.

## 3. Approaches considered

**Tool surface.** The choice is **A plus batch conversion**.

| | Approach | Trade-off |
|---|---|---|
| **A** | One tool per question | Short, strict schemas, so the model picks well. Eight descriptions to maintain |
| B | One tool per source, with an `action` parameter | Fewer tools, but which parameters apply depends on `action`, where models make more mistakes |
| C | One tool per workflow (`convert_invoices`, `check_supplier`) | Good demos, but no answer for loose questions |

Batch conversion comes from C: twenty invoices are one call, and usually one upstream request.

**Exchange rate source.** Hacienda first, on both deployments. Local use adds the BCCR with the user's own token. The alternatives were serving BCCR history remotely with the author's token, which risks its terms of use, and offering no remote server, which leaves out non-developers.

**Similar servers.** The README compares them fairly:

| Server | Covers | Difference |
|---|---|---|
| [mcp-hacienda-cr](https://github.com/jmnzcn/mcp-hacienda-cr) | Today's rate, taxpayer, CABYS, exemptions, invoice XML checks | stdio only, PolyForm Noncommercial license |
| [ticorates](https://github.com/jonach1998/ticorates) | BCCR rates in 43 currencies, with history | Rates only, remote and local, MIT |
| [hacienda-cr](https://github.com/DojoCodingLabs/hacienda-cr) | Issues electronic invoices | Complementary |

This one puts everything in one MIT binary, adds the territorial division and ID validation, and cites the source and date in every answer.

## 4. Tools

| Tool | Input | Source | stdio | remote |
|---|---|---|---|---|
| `get_exchange_rate` | `date`, or `from` and `to` | rate chain | yes | yes |
| `convert_currency` | `items[]`, `to`, `rate_type` | rate chain | yes | yes |
| `get_indicator` | `indicator`, `date` or `from` and `to` | BCCR | with a token | only if enabled |
| `lookup_taxpayer` | `id` | Hacienda | yes | yes |
| `search_cabys` | `query`, `limit` | Hacienda | yes | yes |
| `get_cabys` | `code` | Hacienda | yes | yes |
| `find_territory` | `query`, `level`, `within` | embedded | yes | yes |
| `validate_id` | `id`, `type` | rules | yes | yes |

- A tool that can't work isn't registered, so the model never sees it. `get_indicator` exists only when the BCCR source is configured.
- Every tool has a title and the `readOnlyHint` annotation. `openWorldHint` is false for `find_territory` and `validate_id`, which make no request.
- Names, fields and descriptions are in English. Descriptions include the Spanish terms people use (tipo de cambio, cédula jurídica, código CABYS, cantón), so a question in Spanish finds its tool. Official names are returned in Spanish, as published. **(call)**
- Unknown parameters are rejected. The schemas state types, required fields and, in the descriptions, the limits. Fixed lists of the whole call (`level`, `type`, `to`, `rate_type`, `indicator`) are enums in the schema, and the SDK's error names the valid values. Every other limit is checked by the tool, not by the schema, so a wrong value gets the errors of 4.2. Inside `items`, everything is checked by the tool, because one bad item can't fail the call. The SDK validates the schema before the tool runs, and its failures are plain text and cover the whole call.
- Missing data is `null` with a reason, never an empty string.

### 4.1 Provenance

Every successful response carries a `source` object:

| Field | Meaning |
|---|---|
| `name` | The institution, such as `Ministerio de Hacienda` |
| `reference` | What the data is, such as "BCCR reference exchange rate, as published by Hacienda" |
| `url` | The public documentation or document, never a URL with a token |
| `as_of` | The date the data refers to or was published, when the source states one |
| `retrieved_at` | When this server fetched it, with the Costa Rica offset. A cached answer keeps its original time. For embedded data and rules, it is the day they were last checked against the source |

Hacienda gives no publication date for a taxpayer or a CABYS code. There, `as_of` is `null` and `as_of_note` says "The source doesn't publish a date". The server doesn't fill the gap with today's date.

**A taxpayer has no `retrieved_at`.** The cache is shared by everyone who uses a server, so the original time of a cached answer would tell whoever asks for an ID that someone else had asked for it, and when. `as_of_note` says instead, in every answer, that it can be up to 12 hours old. A cached answer and a new one have the same fields and the same note. Whoever tries can still learn that an answer was cached: it comes faster, it comes while Hacienda fails or is paused, and it can be out of date.

Whoever keeps asking also sees when the answer is dropped, and can work back to when the ID was looked up. So the time is random: between 6 and 12 hours for a found taxpayer, and between 30 and 60 minutes for a `not_found`. That bounds the lookup to a window of 6 hours or of 30 minutes, or less if they started to ask soon after it.

One case is more exact. Whoever fills the cache with 5,000 other lookups, which takes about 40 minutes at Hacienda's limit, leaves in it only what was asked for since they began. Nothing tells who looked an ID up.

In the two exchange rate tools, one call can have many rates and more than one institution. Each rate or item names its source, and `sources` has the object above once for each institution. A copy in each of 100 items would be most of the answer. When the rates have different dates, `as_of` is `null` and its note says that each rate has its own. `retrieved_at` is the oldest one. **(call)**

### 4.2 Errors

Failures return as tool errors that the model can act on. Except for a call that doesn't match the schema at all, such as an unknown parameter, they are JSON with `kind`, `message`, and `source` and `retry_after_seconds` when they apply.

| Kind | Meaning | What the model should do |
|---|---|---|
| `invalid_input` | The input is malformed, out of range or in the future | Fix it. The message says what is expected |
| `not_found` | The source answered and has no such record | Tell the user. Don't retry |
| `not_supported` | The input is valid, but the source can't look it up yet | Tell the user why |
| `source_unavailable` | The source failed, timed out or answered something unusable | Tell the user, or retry after the given time |
| `busy` | This server is at its own limit towards the source | Retry after the given time |
| `internal` | A bug. The SDK doesn't contain a panic in a tool, which would end the process for every user, so the server does | Report it |

`not_found` and `source_unavailable` are never confused. "This ID isn't registered" and "Hacienda is down" lead to very different decisions.

### 4.3 `lookup_taxpayer`

- Accepts an ID as people write it and normalizes it as in 4.6. The request carries only digits. The response shows the ID that was looked up.
- An ID with letters, which the Registro Nacional will issue for new companies, returns `not_supported`: "Not supported by Hacienda's lookup yet". No request is made. On 2026-12-25 Hacienda answered 403 with an HTML page to a non-numeric ID.
- Returns the name, ID type, regime, status (registered, `moroso`, `omiso`), tax office and economic activities, each with its code, state and whether it is the main one.
- A 404 is `not_found` only with Hacienda's own JSON body (`{"error":"Not found"}`). Any other 404, such as a gateway's page, is `source_unavailable`, so a changed path never reads as "this supplier isn't registered".

### 4.4 `search_cabys` and `get_cabys`

- `query` has 3 to 100 characters: letters, digits, spaces and `. , - / % ( )`. Hacienda documents a minimum of 3, and answers shorter ones with an empty list instead of an error. The narrow set also keeps odd input away from Hacienda's firewall (7.2).
- Search ignores accents ("diseno paginas" finds "diseño de páginas"). `limit` is 1 to 25, 10 by default. The server always requests 25 and cuts locally, so one cached entry serves every limit. **(call)**
- Each result has the code, the description, the IVA rate in percent and the top category. `total` says how many matches exist. `get_cabys` returns the whole category path without its consecutive repeats.
- The order is Hacienda's, and it isn't always good: "servicios medicos" returns medical photography first. The description tells the model to use specific words, to read several results and not to assume that the first is right.
- `code` has 13 digits. Spaces, dots and dashes are removed. Hacienda answers an unknown code with 200 and an empty list, which becomes `not_found`.
- An empty search is a success with `total: 0`, not an error.

### 4.5 `find_territory`

- `query` is a name or an official code: 1 digit for a province, 3 for a canton, 5 for a district. Matching ignores case and accents. Exact matches win, and partial ones are used only when there is no exact one. An alias (section 6) counts as exact, so "Pejibaye" finds both the district of Pérez Zeledón and Pejivalle. So does each half of an official double name, such as "Guadalupe o Arenilla". Otherwise a search for "Guadalupe" would leave out the one in Cartago and look complete.
- `level` narrows to `province`, `canton` or `district`. `within` narrows to a parent, by name or code. Six provinces share their name with one of their cantons, so when `within` matches both, the province is used and the response says so. Any other ambiguity is `invalid_input` and lists the candidates. `within` without `query` lists what the parent contains.
- **All matches are returned, each with its full path**, because names repeat: Barva is a canton and a district, and San José is a province, a canton and several districts. A province comes with its cantons and a canton with its districts.
- Without a query it returns the seven provinces. Results are capped at 25, and the response says when it was cut.

"List the districts of the canton of Barva" is `find_territory(query: "Barva", level: "canton")`.

### 4.6 `validate_id`

Formats come from Anexos y Estructuras v4.4 (log updated 2026-04-22), checked after removing spaces and any kind of dash and upper-casing letters:

| Type | Hacienda code | Format |
|---|---|---|
| Cédula física | 01 | 9 digits, not starting with 0 |
| Cédula jurídica | 02 | 10 characters, digits or letters |
| DIMEX | 03 | 11 or 12 digits, not starting with 0 |
| NITE | 04 | 10 digits |

- With `type`, it answers for that type. Without it, it returns every type that matches. Ten digits fit both a cédula jurídica and a NITE, and the response says that the format can't tell them apart.
- **Ten digits that start with 0 are read as a cédula física written with its leading zero**, a form in common use: `01-9876-0543` is `198760543`. The response says so. Without separators, `0198760543` also fits a cédula jurídica and a NITE, and both are listed. A lookup uses the nine digits. **(call)**
- **Missing digits are never filled in.** `3-101-0000` could be a cédula física without its zeros or a mistyped cédula jurídica, and guessing could return a stranger's name. It is invalid, and the message shows the full form of each. **(call)**
- **Separators must fall where the type has them**: after digits 1 and 5 in a cédula física (one more with its leading zero), and after 1 and 4 in a cédula jurídica or a NITE. Some or all may be missing. A DIMEX has no usual grouping, so any is accepted except a first group of one digit, which is how a cédula is written. Without this rule, a mistyped ID passes as another one: `100-040000`, a cédula jurídica without its `2-`, would be the cédula física `100040000`, and a lookup could name a stranger. This rule is the server's own, not Hacienda's, and the reason of a rejection says so. **(call)**
- **Known gap:** `2100-0042005`, a cédula jurídica with a digit too many, passes as a DIMEX, because 11 digits fit one. No official source says how a DIMEX is grouped, so a stricter rule could reject real ones. The README says so.
- The response shows the normalized value of an ID that fits a type. For one that doesn't, it shows none, and the message says not to retry with the digits alone.
- An ID that fits no format is a success with `valid: false` and the reason. It isn't an error: the question was answered.
- Every response says that a valid format doesn't prove that the ID exists.

## 5. Exchange rates

### 5.1 The chain

| Deployment | Sources, in order |
|---|---|
| Remote | Hacienda |
| Remote with `--bccr` and a token | Hacienda, then BCCR. Off by default, for use only if the BCCR authorizes it |
| stdio | Hacienda |
| stdio with a token | Hacienda, then BCCR |

- The next source is tried after `source_unavailable` or `busy`, when a source has no rate for a past date, and when the latest rate it shows is older than today (5.2).
- When every source fails, the result is `source_unavailable` and names each one. If Hacienda is the only source and it is `busy`, the result is `busy`, with its retry time. The remote server says that historical rates also work locally with a free BCCR token.
- When Hacienda's history fails, the error says that the source failed and not the date, and that asking again soon, or for the same date as a range, would most likely fail too. It gives no time to try again. With v0.2.0 the model repeated the request, and each repeat costs Hacienda two that fail.
- The response names the source that answered. The two are never mixed within one rate.
- Each source gets up to 14 seconds of the call's 20, waiting included (7.1). A source that hangs takes 8, or 13 after the longest wait for a turn, so there is time left for the next one.
- Today's rate and history are separate operations, because Hacienda serves them from different endpoints and one can fail alone. In a batch, today's items still work when history is down.

### 5.2 Dates

- The business day is the date in `America/Costa_Rica`, never UTC. At 19:00 in San José it is already tomorrow in UTC. The binary embeds the time zone database, and the clock is injected in tests.
- Dates are `YYYY-MM-DD`. Nothing else is accepted, because `03/04/2026` means different days to different people. The error states the format. **(call)**
- A date after today is `invalid_input`. The BCCR publishes tomorrow's rate in the afternoon, and the server drops it. A rate dated in the future is never used, as in the author's WordPress plugin. If Hacienda's current rate is already tomorrow's, today's comes from the cache, then from Hacienda's history, then from the next source, and this doesn't count as a failure of the endpoint. Whether this happens is one of the checks in 5.7.
- A date before 1900 is `invalid_input` too, and no source is asked. A source that fails on a strange year would be paused for everyone. **(call)**
- `get_exchange_rate` without a date means today.

**Weekends and holidays.** What was verified:

| Source | Weekend | Holiday |
|---|---|---|
| Hacienda, today's rate | Published: Saturday 2026-10-31 has its own date | Published: 2026-12-25 has its own date |
| BCCR, history | Published: Saturday 3 to Monday 5 October 2026 share one rate, which **differs from Friday's** | Published: 2026-12-25 has its own, the same as Hacienda's |
| Hacienda, history | Not verified, the endpoint returns 503 | Not verified |

So a weekend has its own official rate, and assuming Friday's would be wrong: 462.29 on Friday 2 October, 462.08 from Saturday to Monday.

The BCCR's history from 2025-12-24 to 2026-12-26, read on 2026-12-26, has a buy and a sell rate for each of its 368 days, with no gap and no null.

The rules:

1. If a source has a rate for the requested date, that one is used.
2. **If no source shows today's rate yet**, the latest one published in the 7 days before is used, and the response says so with a note. A source that is late doesn't prove that the rate isn't out, because the BCCR publishes it the afternoon before, so the next source is asked first. If that one fails or is late too, the newest rate found is used. The note says what was found, not that the rate isn't out.
3. **If a past date is missing, no other day's rate takes its place.** The next source is tried, and if none has it, the result is `not_found`, with the closest published rates before and after and their dates. Closest means at most 7 days away: a source that cuts a long range short could otherwise offer a rate from months before. The user can then choose one and ask for that date.

Rule 3 exists because every calendar day has an official rate. A missing one means that the source is incomplete, and the previous day's rate would be a wrong number with a note next to it. The alternative, which was rejected, is to apply the previous published rate and state its date. It always gives a number, but for a Saturday it would give Friday's, which isn't the rate in force that Article 15 asks for (5.3).

If Hacienda's history turns out to have business days only, rule 3 would reject every weekend on the remote server, so the rule is checked again after 5.7.

Every conversion shows `requested_date` and `rate_date`, so the date applied is never implicit.

### 5.3 Buy or sell

In `convert_currency`, `rate_type` is `sell` by default, and `buy` is an option. It applies in both directions, and every response says which one was used. `get_exchange_rate` always returns both, labeled. Hacienda dates each one separately, so each keeps its own date.

Sell is the legal rule for invoices. **Article 15 of the Ley del Impuesto sobre el Valor Agregado** (Ley 6826, as amended by Ley 9635) says that for operations priced in another currency "se aplicará el tipo de cambio de venta de referencia del Banco Central de Costa Rica, que esté vigente en el momento en que se produce el respectivo hecho generador" ([text](https://www.asamblea.go.cr/sd/Documents/BIBLIOTECADIGITAL/DOCUMENTOS/LEYES/LEY%206826-LEY%20DEL%20IMPUESTO%20SOBRE%20EL%20VALOR%20AGREGADO.pdf)). Anexos y Estructuras v4.4 requires the same rate in the `TipoCambio` field of an invoice in dollars, and says that Hacienda rejects the document otherwise.

The law sets the date by the taxable event (hecho generador), which may not be the day the invoice is issued. The server uses the date it is given, and the tool's description says which date the law asks for.

### 5.4 Money

- **No `float32` or `float64` holds an amount or a rate, anywhere**, including JSON decoding and tests. Values use `shopspring/decimal`. A test fails if a float type appears in the packages that handle money. **(call)**
- Amounts come in as JSON strings only. The SDK writes a whole number again as an integer, so the number `85.000`, which can mean 85000, would arrive as `85` with nothing to show it. The schema lets a number through only so that it fails its own item, with an error that asks for text and doesn't repeat what arrived. The text must match `^\d{1,13}(\.\d{1,5})?$`, the 13 integers and 5 decimals of Hacienda's invoice format. This is checked before the decimal library sees the value, because an exponent such as `1e999999999` can exhaust memory. Thousands separators, decimal commas, signs and exponents are `invalid_input`. **So is an amount with exactly three decimals:** `1.500` is 1500 to many people in Costa Rica and 1.5 to a program, and a guess would be off by a thousand. The error gives both readings, `1500` and `1.50`, so the model can send the right one. Three real decimals are sent as four: `1.1250`.
- Amounts and rates go out as JSON strings, so no client rounds them.
- **Rounding is half-up to 2 decimals, for CRC and USD.** Hacienda defines the same method for invoices: a digit of 5 or more raises the previous one. Its invoice fields carry up to 5 decimals, and the README says that invoicing software should use the rate, which is never rounded, and compute its own lines.
- USD to CRC multiplies and rounds once. CRC to USD divides and rounds once, directly at 2 decimals.
- Totals add the rounded items, so they match what the reader sees. **(call)**

Tests cover the boundaries: x.xx4, x.xx5, x.xx49999, 0, the largest amount, and values that binary floats get wrong, such as 1.005.

### 5.5 `get_exchange_rate` and `convert_currency`

- A range has up to 92 days, both ends included, and returns only the days the source published. Days that no source has are listed in `missing_dates`, so a gap is never silent. A range in which no day has a rate is `not_found`. **(call)**
- `to` is the target currency of the whole call, `USD` or `CRC`. `items` has 1 to 100 entries: `amount`, `currency`, `date` (today when missing) and an optional `ref` of up to 64 characters, returned as is, so the model can match results to invoices.
- **An item already in the target currency passes through unchanged**, with no rate, and counts in the total. A mixed list of invoices gives one correct total.
- Each item returns its amount, the converted amount, the rate, `requested_date`, `rate_date` and the name of its source. `rate_type` is the same for the whole call, so the result has it once.
- **One bad item doesn't discard the rest.** Each has its own result or error. The call is an error only when all of them fail, and it still has the error of each one. The total covers the items that worked and says how many didn't.
- Dates are fetched as ranges. Past dates are grouped into windows that reach 7 days before the first date and 7 after the last (never past yesterday, nor before 1900), with at most 366 days in all, to find the closest rates for rule 3 of 5.2. They are requested at the same time and through the same limiter, and days already cached aren't requested again. The grouping depends only on the dates asked, never on the cache, so the same batch always gets the same answer. A date missing from a window follows rule 3 of 5.2, so a source that cuts a long range short can't cause a wrong rate. A batch that needs more than 4 windows is `invalid_input` and asks to split it. **(call)**

### 5.6 `get_indicator`

A small fixed list. `indicator` is an enum, so the model can't request arbitrary codes. The codes come from the BCCR's own catalog (`indicadoresEconomicos/descargar`), read on 2026-12-26, and each one was tried:

| `indicator` | Code | Official name | Unit | Frequency |
|---|---|---|---|---|
| `tasa_basica_pasiva` | 423 | Tasa básica pasiva calculada por el BCCR | percent | daily |
| `tasa_politica_monetaria` | 3541 | Tasa política monetaria | percent | daily |
| `tasa_efectiva_dolares` | 23698 | Tasa efectiva en dólares | percent | daily |
| `inflacion_interanual` | 98407 | Índice de Precios al Consumidor (IPC), (Junio 2026 = 100) variación interanual | percent, year on year | monthly |

They come from `GET /indicadoresEconomicos/{code}/series`, with the parameters of 7.1. Values are shown as published, without the zeros at the end, and can be negative.

- **A date means the latest value dated that day or before**, because inflation has one value for each month, dated on its last day. Each value has its date and, for a monthly one, its month. When it isn't dated on the day asked, or in the month asked, a note says so. Without a date it is today. **(call)**
- **A value that is too old isn't given as the latest.** It looks 7 days back for a daily indicator and 75 for the monthly one. The BCCR changes the code when the index changes its base: the former series of inflation, 89638, stopped in October 2026 and still answers. Without this limit, that would turn into an old value presented as the current one. With it, it is `not_found`. **(call)**
- **A value dated after today is never shown.** On 2026-12-26 the three interest rates already had one for the 27th. Values out of the range asked are left out. A daily answer that has days but none in the range is `source_unavailable`, because the BCCR didn't answer what was asked. A monthly one can be right, since its days are the last of each month.
- A range has up to 366 days and returns the values dated in it. One without values is `not_found`. If the last value is older than the limit above, counted from the end of the range, a note says where the values end. **(call)**
- An answer without values isn't kept, for the reason in 7.3: the BCCR may answer empty once, and `not_found` tells the model not to retry.

### 5.7 Open checks

These are done before this section is final:

1. Whether Hacienda's history endpoint recovers. It returned 503 in every try up to 2026-12-28 at 18:06. The weekly test keeps asking (11).
2. If it does: the shape of its response, whether it includes weekends, holidays, yesterday and today, and the longest range it accepts. If it has no rate for yesterday, every question about the last 7 days makes a request, because its window reaches yesterday. Then the margins would be asked for only when a date is missing. A failed history would also get the usual error, with a time to try again (5.1).
3. Whether Hacienda's current rate changes to tomorrow's in the evening of a business day, as the BCCR's does. On the evening of 2026-12-25, a holiday, it didn't. On Monday 2026-12-28 it hadn't at 19:43. Later than that, a business day hasn't been checked.
4. Done on 2026-12-26, with the author's token and 8 requests: the BCCR publishes a rate for holidays (5.2), answers a range of 369 days whole, and the codes are in 5.6.

If the endpoint stays down, its adapter is written from the parameters that Hacienda documents and the shape that public projects read from it, because Hacienda doesn't document the answer: a list of `{"fecha", "compra", "venta"}`, with `fecha` as `2019-12-01 00:00:00` or `2019-12-01`. Anything else is `source_unavailable`. Its fixture is labeled as synthetic, and is replaced with a real one when the weekly test first gets an answer. The rest of the design doesn't change. The remote server launches with today's rate only, returns `source_unavailable` for other dates, and the README says so.

## 6. Territorial data

The dataset is one JSON file, embedded with `go:embed`: **7 provinces, 84 cantons and 494 districts**.

| Document | Published | Effect |
|---|---|---|
| Decreto Ejecutivo 44882-MGP | 2025-01-28, Alcance 12 to La Gaceta 17 | Base: 492 districts |
| Ley 10688 | 2025-05-30, Alcance 69 to La Gaceta 98 | Adds 504 05 Pijije, Bagaces |
| Ley 10709 | same | Adds 603 10 Cabagra, Buenos Aires |
| Ley 10694 | same | Renames 304 03 Pejibaye to Pejivalle, Jiménez **(call)** |

The renaming wasn't in the original request. It was found in the same gazette, and leaving it out would keep a name that is no longer official.

- `make data` regenerates the file. It is run by hand when a law changes, not in CI. A Go program in `scripts/territory` downloads the decree, checks its SHA-256, extracts the text with `pdftotext` and applies `amendments.json`, which is written by hand with one entry per law.
- The file records each source document with its URL, SHA-256 and publication date, and the date it was last checked. Districts changed by a law cite it in the tool's response.
- **Independent check:** the Tribunal Supremo de Elecciones publishes its own division ([Decreto 5-2026](https://www.tse.go.cr/pdf/normativa/5-2026-Divisi%C3%B3n-territ-elect-1a-actualizaci%C3%B3n-elec2028-web.pdf), 2026-09-14). A first comparison found the same 494 codes. It cites Ley 10709 for Pijije, but the gazette shows that it is Ley 10688, so the dataset follows the gazette.
- The names are the decree's. Where the TSE writes a district differently, that form is kept as an alias for search only: La Palmera for La Palmeira, Los Ángeles for Ángeles, Mansión for La Mansión, El Chirripó for Chirripó. Pejibaye stays as an alias of Pejivalle. **(call)**
- Tests check the counts, that codes are unique and well formed, and each amendment.

## 7. Talking to the sources

### 7.1 One client

All requests go through one small HTTP client that owns timeouts, retries, the limiter and the pauses. The adapters only build a path and decode a response.

- BCCR rates come from `GET /cuadro/1/series?fechaInicio=yyyy%2Fmm%2Fdd&fechaFin=yyyy%2Fmm%2Fdd&idioma=ES`, which has buy (indicator 317) and sell (318) in one call. A day with a `null` value in either is treated as missing, not as a failure of the response. `estado: false` with a 200 is `source_unavailable`.
- Hosts are constants. Input reaches a URL only as an encoded query value or a formatted date, after validation. Redirects aren't followed, so a token can't travel to another host.
- 8 seconds per attempt, 14 per source and 20 per tool call. The 14 cover the longest wait for a turn (7.2) and one whole attempt, so this server's own limit never cuts a first attempt that the source could still answer in time. Running out of time is `source_unavailable`. CABYS searches took up to 3.4 seconds when tested. Responses are read up to 2 MB.
- One retry, after a short random wait, for connection errors and 502, 503 and 504. Timeouts aren't retried, because the time is needed for the next source.
- A response that isn't the expected JSON, or lacks a required field, is `source_unavailable`, not a zero value.
- The User-Agent names the project, its version and its repository.
- Each request opens its own HTTP/1 connection. Go's transport sends a request again by itself when a reused connection drops, and HTTP/2 has its own retries. Both would go around the limiter.

### 7.2 Limits and pauses

Hacienda blocks an IP for 10 minutes above 10 requests per second. The remote server shares one IP among all its users, so protection is in the process, not in each user's behavior.

- **2 requests per second to Hacienda, with a burst of 4, across all endpoints, tools and users.** Retries count. The rate can be lowered by configuration, never raised. The BCCR has its own limiter at 1 per second, because its threshold is unknown. **(call)**
- A call waits up to 5 seconds for its turn, then returns `busy`.
- Identical requests in flight are merged into one, which doesn't depend on any single caller: if the first one disconnects, the others still get their answer.
- After 3 failures in a row, that endpoint is paused for 60 seconds and answers `source_unavailable` at once. One slow search can't turn a tool off for everyone. A caller that disconnects isn't a failure. After a 429, the whole host is paused for 10 minutes, or longer if `Retry-After` says so.
- **A 403 never pauses the host.** Hacienda's firewall answers 403 to input it dislikes, so anyone can cause one with an odd request. One 403 fails only its own request. Five in a row on the same endpoint, with no success between them, pause **that endpoint** for 60 seconds and log a warning. The rest keep working, so nobody can switch the server off on demand. A test plays the attacker: it triggers the pause and checks that the other endpoints still answer.
- Only a 429 pauses the whole host, because it is Hacienda saying that the IP is over its limit.
- "Endpoint" here means one operation: today's rate, rate history, taxpayer, CABYS search and CABYS code each have their own pause, although the last two share a path.
- For the BCCR, a 500 can mean an invalid token, so its message names both causes. A 401 says that the token is missing, invalid or expired. Both count as failures, or a server with an expired token would send it once per second for as long as people ask. The message of the pause names the token too. The other 4xx don't count, because odd input can cause them.

### 7.3 Cache

In memory, with a limit on entries and least-recently-used eviction. The caches implement the same interfaces as the sources, so neither tools nor adapters know about them.

| Data | Kept for |
|---|---|
| A rate whose date is in the past, or today's once it is dated today | No expiry. A published rate doesn't change |
| Today's rate while the source still shows an earlier date | 10 minutes |
| A date the source has no rate for, when the same answer has a rate before it and one after it | 1 hour |
| Taxpayer | A random time between 6 and 12 hours, for the reason in 4.1 |
| Taxpayer not found | A random time between 30 and 60 minutes, for the same reason |
| CABYS code not found | 1 hour |
| CABYS search or code | 24 hours |
| Indicators, if the answer has values | 6 hours |
| Any failure | Never cached |

Any other date missing from an answer isn't kept. The source may have cut a long range short, or not have published that day yet, and `not_found` tells the model not to retry. One user's batch would otherwise make a published rate look missing to everyone.

Rates are stored by their own date, never as "the current one", so a cached rate can't pass for today's after midnight. An expired entry is never served when the source is down. Entries leave memory when they expire, not when someone asks for them again, because 8.4 promises it for taxpayers.

## 8. Remote server

### 8.1 Endpoint

- `POST /mcp`, stateless Streamable HTTP with JSON responses. No sessions means nothing to lose on a restart. `GET /healthz` says that the process is up and never calls a source.
- No sign-in, since the data is public. The server holds no user secrets.
- Request bodies are limited to 64 KB. Read, write and idle timeouts are set. SIGTERM drains requests before exiting.
- **One message for each request.** The SDK accepts a list of messages from a client that sends no protocol version, so one body could carry hundreds of tool calls and count as one in 8.2. A list is a 400.
- **Each request ends in 25 seconds:** 5 to arrive, headers and body, and the 20 of a call. A call isn't always ended by its request, so one that started late would otherwise leave an empty answer. A subscription would wait for its client for ever, and a few clients could hold every connection. A client that doesn't read its answer is cut at 30.
- The server announces that its tools don't change, so a client has nothing to subscribe to.
- It listens on `127.0.0.1:8080` by default, and on all interfaces in the Docker image. TLS belongs to the platform.
- The SDK rejects requests that reach a loopback address with another `Host`, as a defense against DNS rebinding. Behind a proxy on the same machine that would reject every call, so `--public-host` names the one public host to accept, besides the loopback names. `/healthz` accepts any, because platforms call it by IP.
- A request that a browser makes from another site is rejected, so that a web page can't use a visitor's browser to reach a server on their computer. Claude's requests don't come from a browser.

### 8.2 Inbound limits

Claude on the web connects from Anthropic's infrastructure, not from the user's computer, so many users can arrive from one IP. A strict limit per IP would treat them as one.

- 10 requests per second per IP with a burst of 40, and 50 per second in total. Above that, HTTP 429 with `Retry-After`. **(call)**
- The client IP comes from `X-Forwarded-For` only when the number of trusted proxies is configured. Otherwise it is the connection's address, because the header can be forged.
- An IPv6 client is counted by its /64, because it owns all of it.
- The table of IPs has at most 10,000 entries and forgets idle ones first.
- A request refused by the limit of its IP doesn't use the total, so one address can't spend it for the rest. Several can, such as a customer with many /64s.
- With too low a number of proxies, everyone shares one limit and nothing warns. With too high a number, a client can invent its address. The server warns once, the first time that the header has no address where the number says.
- A refused request isn't logged, or an attacker would fill the log. An accepted one is, so the deployment guide limits the size of the log.

These limits protect this server. Hacienda is protected by 7.2, whatever happens here. Someone who sends many different searches can still use up the shared budget and make others see `busy`. That is accepted for a free service: it recovers by itself and never reaches Hacienda.

### 8.3 Deployment: one instance

**The remote server runs as a single instance: maximum instances = 1, on any platform.** The limiter, the pauses and the cache live in the process's memory.

If more than one runs:

- Each has its own limiter, so the traffic to Hacienda is 2 requests per second times the number of instances. **With five behind one IP, it reaches the 10 per second that blocks the IP for 10 minutes, for every user.**
- A pause in one instance doesn't stop the others, which keep calling a service that asked to stop.
- Each has its own cache, so the same question is asked upstream several times.
- Answers stay correct. Only the protection is lost.

The same happens on a computer, where each client session starts its own process. One person's sessions are far from the 10 per second, so there it is only a known limitation.

Nothing in the process can detect this, so the documentation has to prevent it. The deployment guide and the startup log state the rule. A rolling deploy that overlaps two instances briefly is safe, at 4 per second. Scaling out would need the limiter and the pauses in a shared store, which is out of scope. As a stopgap, the configured rate can be divided by the number of instances.

The outbound IP should belong to this server alone. On a platform that shares outbound addresses, another tenant's traffic to Hacienda counts against the same limit, and this design can't prevent that.

**The platform is a small virtual server of its own, a DigitalOcean droplet with Ubuntu 24.04, chosen by the author.** Its IPv4 address is only this server's, and it runs one instance because nothing there starts another. It keeps no data, so it has no backups: it is created again from `deploy/`.

- Caddy is in front, with the certificate, and it is the only one that publishes ports. Docker's go around the server's firewall. **(call)**
- The name is `costa-rica.mcp.arielorozco.com`, on Cloudflare as DNS only. Its proxy would read every request, IDs included, and could stop Claude. The price is a public address with nothing in front of it.
- Neither log says who asked: Caddy has no access log, and what its errors would tell about a request is left out.
- The image is deployed by digest, by hand, with one command that goes back by itself when the new version doesn't answer.

### 8.4 Privacy

A cédula física lookup returns a person's name. It is public data, but it is personal.

- Logs have the tool, duration, outcome, source and cache result. They never have parameters, results, IDs, names or clients' IP addresses.
- Taxpayer data is only in memory, for up to 12 hours. An answer doesn't say when it was fetched, and 4.1 has what can still be learned.
- Fixtures and examples use public institutions only, such as the BCCR (4-000-004017). No real person's ID appears in the repository. A well-formed made-up cédula could be someone's, so tests use the volume 9876, which the Registro Civil is centuries from reaching, or the entry 0000. A made-up DIMEX is a 1 and zeros.

## 9. Architecture

Ports and adapters, with each interface declared in the package that uses it. There is no `ports` package.

```
cmd/costa-rica-mcp/     main: calls cli.Execute
internal/
  domain/               Date, Rate, Quote, Currency, Taxpayer, CabysItem, IDCheck,
                        Source, Error and its kinds
  rates/                the chain, the date rule, conversion and rounding; declares Source
  territory/            the embedded dataset and its search
  tools/                one file per tool; declares the interfaces it needs
  cache/                TTL and LRU store, and the caching version of each source
  upstream/             the HTTP client: timeouts, retry, limiter, pauses
  adapter/
    hacienda/           rates, taxpayers, CABYS
    bccr/               rates, indicators
  server/               the MCP server, tool registration, HTTP handler, inbound limits
  config/               environment and flags, validation
  cli/                  cobra commands and wiring
scripts/territory/      regenerates the dataset
```

- `domain` imports nothing from the project. `rates` and `territory` import only `domain`. `tools` never imports an adapter. Adapters are imported only by `cli`. A lint rule checks this (`depguard`).
- Territories and ID formats have no interface. Each has one implementation, and tests use the real one.

Signatures are indicative:

```go
// package rates
type Source interface {
    Name() string
    Today(ctx context.Context) (domain.Quote, error) // buy and sell, each with its date
    History(ctx context.Context, from, to domain.Date) ([]domain.Quote, error)
}

// package tools
type TaxpayerFinder interface {
    Taxpayer(ctx context.Context, number string) (domain.Taxpayer, error)
}

type CabysCatalog interface {
    SearchCabys(ctx context.Context, query string) (domain.CabysPage, error)
    CabysItem(ctx context.Context, code string) (domain.CabysItem, domain.Source, error)
}

type IndicatorSource interface {
    Indicator(ctx context.Context, name domain.Indicator, from, to domain.Date) ([]domain.Observation, error)
}
```

- `domain.Error` has a kind, a message, a source and a retry time. Adapters create it and one function in `tools` turns it into the tool result. Its message never contains a raw response, a URL or a token.
- Built with the official SDK, `github.com/modelcontextprotocol/go-sdk` v1.9.1, on Go 1.26. Handlers are typed, and schemas are inferred from the Go types.

### 9.1 Commands and configuration

| Command | What it does |
|---|---|
| `costa-rica-mcp` | Serves over stdio |
| `costa-rica-mcp serve` | Serves over HTTP: `--addr`, `--bccr`, `--hacienda-rps`, `--trusted-proxies`, `--public-host` |
| `costa-rica-mcp version` | Prints the version |

- `BCCR_TOKEN` is read only from the environment, never from a flag, because flags show up in process lists. It is never logged.
- **With `serve`, a token alone does nothing.** Without `--bccr` it is ignored, and the startup log says so. This way a leftover variable can't start serving BCCR data to the public. `--bccr` without a token is a startup error.
- Every flag has an environment variable for containers, with the `COSTA_RICA_MCP_` prefix. **(call)**
- Logs use `log/slog` and go to stderr. In stdio mode, stdout belongs to the protocol. A test runs the binary and checks that every line on stdout is valid JSON-RPC.

## 10. README

`README.md` is in English and `README.es.md` is the same document in Spanish, with the same facts. A change to one goes to the other in the same commit. Besides the usual content (header, steps for the remote connector, Claude Code and Claude Desktop, tools table, example conversations, sources and dates, license), it must have:

- **What you can ask:** right after the introduction, one question for each tool, with no answers. They are the questions of the tools table.
- **The public server first**, as the recommended way, with its URL. Installing it comes second, and starts with what it adds.
- **Why**, after both: the three questions from the original test, before and after. The "after" is copied from real runs of the server. If Hacienda's history is still down by then, the March 16, 2026 rate is answered locally with a BCCR token, and the README says that it was.
- **What the remote connector doesn't have**, stated before the instructions to add it: BCCR indicators, and historical rates while Hacienda's endpoint is down. Next to it, how to get both locally: create a free token on the [BCCR indicators site](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/) (My profile, Generate token) and set `BCCR_TOKEN`.
- **Limitations:** ID checks are format only, a cédula jurídica with a digit too many can pass as a DIMEX, IDs with letters can't be looked up yet, CABYS results follow Hacienda's order, the date of the territorial data, and USD and CRC only.
- **Independence:** not affiliated with the BCCR, Hacienda or any government body.
- **Related projects:** the table in section 3.

## 11. Quality

- Failing test first. Table-driven tests with testify, and fakes at the interfaces.
- `go test ./...` needs no network. Adapters are tested against `httptest` servers that replay recorded responses, with the origin and date of each fixture in a README. Synthetic fixtures are labeled.
- Tests with the `integration` tag call the real APIs with a handful of requests. They run by hand and once a week in CI, not on each push. The BCCR ones are skipped without a token. **(call)** Hacienda's history gets one request, for five days. While it gives no rates, the test is skipped and says what the answer was. Once it answers 200, the test fails on purpose, so that someone looks at 5.7.
- The limiter, pauses, cache expiry and midnight in Costa Rica are tested with a fake clock, never with sleeps.
- Tool definitions have a golden file, so any change to what the model reads shows up in review.
- golangci-lint, Makefile, GitHub Actions pinned by SHA and Dependabot, as in wp-agent.
- GoReleaser builds the binaries, the Homebrew cask and a Docker image on `ghcr.io`. The image has a non-root user and nothing but the binary and CA certificates.

## 12. Order of work

Each milestone ends with a stop for review. A milestone that adds tools first tries them in a real Claude Code session, and a description that misleads the model is fixed before the stop. The public repository is created after the first milestone, so CI runs on Linux from the start.

1. **Skeleton and offline tools.** Domain, ID validation, territorial dataset and its script, stdio server, CI.
2. **Hacienda.** HTTP client with limiter and pauses, cache, `lookup_taxpayer`, `search_cabys`, `get_cabys`.
3. **Exchange rates.** Money, date rule, chain, `get_exchange_rate`, `convert_currency`, BCCR adapter, `get_indicator`. **Tag v0.1.0**, installable with `go install`, once the stdio server is complete.
4. **Remote.** HTTP transport, inbound limits, Docker image, deployment guide.
5. **Release.** README with real results, GoReleaser, Homebrew.
6. **Deployment.** The public server, its guide, the test from end to end in Claude, and the MCP registry.

Creating the GitHub repository, pushing, tagging, deploying, creating tokens and publishing to the MCP registry each need the author's approval first.

## 13. Left to the builder

- The exact text of names, descriptions and messages, reviewed through the golden file.
- The decode structs of each adapter, from the fixtures.
- Cache sizes, within a few tens of megabytes in total.
- How the date windows are grouped, within the limits in 5.5.
- The exact wording of hints, such as the full forms shown for an incomplete ID.
