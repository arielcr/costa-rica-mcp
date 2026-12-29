# Changelog

All notable changes to this project are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.1] - 2026-12-28

### Added

- Use the public server, at `https://costa-rica.mcp.arielorozco.com/mcp`, with nothing to install. It is free, and it may be down. The [README](https://github.com/arielcr/costa-rica-mcp#use-it-without-installing-anything) has the steps.
- Put a server of your own on the internet with the files in [`deploy/`](https://github.com/arielcr/costa-rica-mcp/tree/main/deploy). The [deployment guide](https://github.com/arielcr/costa-rica-mcp/blob/main/docs/deployment.md) goes step by step.

### Changed

- Clients show the server as "Costa Rica MCP (unofficial)".
- When Hacienda's history of exchange rates fails, the error says that the source failed and not the date, and that asking again soon, or for the same date as a range, would most likely fail too. It no longer gives a time to try again, because models repeated the request.

## [0.2.0] - 2026-12-26

### Added

- Download a binary for macOS, Linux or Windows from the releases page, or install it with Homebrew.
- Run your own remote server over Streamable HTTP with `costa-rica-mcp serve`. It has no sign-in, limits the requests of each address and of all of them, and runs as one instance only. It serves the BCCR's data only with `--bccr`.
- Run the remote server from the image `ghcr.io/arielcr/costa-rica-mcp`, for amd64 and arm64, or build your own from the source. The [deployment guide](https://github.com/arielcr/costa-rica-mcp/blob/main/docs/deployment.md) explains how to run it.
- The log warns once when a client's address can't be read from `X-Forwarded-For`, which means that the number of trusted proxies is wrong, that a proxy adds the port to the address, or that something else reaches the server.
- The log has a warning when a source answers with incomplete or unexpected data or with an unexpected 404, when it shows an exchange rate that is too old, or one of a future date and none for today, and when the BCCR has no rate for the last 7 days.

### Changed

- When Hacienda refuses a request, only a CABYS search says that simpler words may work.
- Three answers of 401 in a row pause that kind of request for 60 seconds, as three of 500 do. While requests to the BCCR are paused after either, the message still says to check `BCCR_TOKEN`.
- A slow Hacienda no longer uses up the whole call when it is asked for today's rate. After 14 seconds in all, the next source is asked.

## [0.1.0] - 2026-12-26

The first public version.

### Added

- Run the server on your computer and connect it to Claude Code, Claude Desktop or another MCP client over stdio.
- Get the official buy and sell exchange rate of the US dollar, for today, one date or up to 92 days.
- Convert up to 100 amounts between USD and CRC in one call, each with the rate of its own date. An amount with exactly three decimals, such as `1.500`, is rejected, because it can mean 1500 or 1.50.
- Set `BCCR_TOKEN` to read rates from the BCCR when Hacienda can't answer or doesn't show today's rate yet.
- With `BCCR_TOKEN`, get one of three interest rates, which have a value for every day (tasa básica pasiva, monetary policy rate and effective rate in dollars), or the year-on-year inflation, for today, one date or up to 366 days.
- Look up a taxpayer by ID in Hacienda's registry.
- Search the CABYS catalog by description, or get one code with its IVA rate.
- Find a province, canton or district, by name or code.
- Check whether an ID has a valid format.
- Print the version with `costa-rica-mcp version`.

Past exchange rates need `BCCR_TOKEN` for now: Hacienda's history endpoint answered 503 every time it was tried.

[Unreleased]: https://github.com/arielcr/costa-rica-mcp/compare/v0.2.1...HEAD
[0.2.1]: https://github.com/arielcr/costa-rica-mcp/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/arielcr/costa-rica-mcp/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/arielcr/costa-rica-mcp/releases/tag/v0.1.0
