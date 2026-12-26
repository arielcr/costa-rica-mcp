#!/usr/bin/env bash
# Asks Claude Code a question with this server as its only tool, and prints the
# tool calls and the answer as they come. docs/demo.tape records it. It needs
# claude, signed in, jq, and costa-rica-mcp in the PATH.
#
#   docs/demo.sh "Which districts does the canton of Barva have?"
set -euo pipefail

claude -p "${1:?usage: docs/demo.sh question}" \
	--setting-sources "" --tools "" --strict-mcp-config \
	--mcp-config '{"mcpServers":{"costa-rica":{"command":"costa-rica-mcp"}}}' \
	--allowedTools "mcp__costa-rica" \
	--append-system-prompt "Answer in a few lines of plain text for a terminal, without Markdown." \
	--no-session-persistence --output-format stream-json --verbose |
	jq --unbuffered --raw-output '
		select(.type == "assistant") | .message.content[] |
		if .type == "tool_use" then
			"\u001b[34m●\u001b[0m \(.name | ltrimstr("mcp__costa-rica__")) \u001b[2m\(.input | tojson)\u001b[0m"
		elif .type == "text" then
			# Wrapped between words, at 95 columns.
			"\n" + (.text | gsub("(?=[^\n]{96})(?<line>[^\n]{1,95}) +"; "\(.line)\n"))
		else empty end'
