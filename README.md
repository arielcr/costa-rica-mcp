# costa-rica-mcp

An open-source [MCP](https://modelcontextprotocol.io) server, written in Go, that gives AI agents official Costa Rican public data: exchange rates, taxpayers, the CABYS catalog, the territorial division and ID formats.

It is an independent project. It is not affiliated with the BCCR, the Ministerio de Hacienda or any government body.

**Under construction.** `validate_id` and `find_territory` work over stdio. Exchange rates, taxpayers and CABYS come next.

To try it with [Claude Code](https://claude.com/claude-code), from a clone of this repository:

```sh
make build
claude mcp add costa-rica -- "$PWD/bin/costa-rica-mcp"
```

## Known limitations

- `validate_id` checks the format only. It doesn't say whether an ID exists or whose it is.
- A cédula jurídica with a digit too many, such as `2100-0042005`, can pass as a DIMEX: 11 digits fit one, and no official source says how a DIMEX is grouped.

## Documents

- [Design](docs/specs/2026-12-25-costa-rica-mcp-design.md)
- [Implementation plan](docs/plans/2026-12-25-costa-rica-mcp-plan.md)

## License

[MIT](LICENSE)
