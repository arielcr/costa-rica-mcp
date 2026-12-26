# costa-rica-mcp

An open-source [MCP](https://modelcontextprotocol.io) server, written in Go, that gives AI agents official Costa Rican public data: exchange rates, taxpayers, the CABYS catalog, the territorial division and ID formats.

It is an independent project. It is not affiliated with the BCCR, the Ministerio de Hacienda or any government body.

**Under construction.** `validate_id`, `find_territory`, `lookup_taxpayer`, `search_cabys` and `get_cabys` work over stdio. Exchange rates come next.

To try it with [Claude Code](https://claude.com/claude-code), from a clone of this repository:

```sh
make build
claude mcp add costa-rica -- "$PWD/bin/costa-rica-mcp"
```

## Known limitations

- `validate_id` checks the format only. It doesn't say whether an ID exists or whose it is.
- A cédula jurídica with a digit too many, such as `2100-0042005`, can pass as a DIMEX: 11 digits fit one, and no official source says how a DIMEX is grouped.
- IDs with letters can't be looked up yet: Hacienda's lookup doesn't support them.
- CABYS search results come in Hacienda's order, and the first one may not be the right one.
- Each client session starts its own server, which asks Hacienda about 2 times per second at most. Several busy sessions on one network add up, and Hacienda blocks an IP for 10 minutes above 10 requests per second.

## Documents

- [Design](docs/specs/2026-12-25-costa-rica-mcp-design.md)
- [Implementation plan](docs/plans/2026-12-25-costa-rica-mcp-plan.md)

## License

[MIT](LICENSE)
