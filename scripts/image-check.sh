#!/usr/bin/env bash
# Checks the Docker image: it serves read-only, without capabilities and not as
# root. It needs docker, curl and jq, and it asks no source: neither call needs
# one. CI runs it too.
#
#   make image && scripts/image-check.sh [image]
set -euo pipefail

image="${1:-costa-rica-mcp:dev}"

fail() {
	echo "image-check: $*" >&2
	exit 1
}

# expect compares what a check got with what it should have got.
expect() {
	[[ "$2" == "$3" ]] || fail "$1: got '$2', want '$3'"
	echo "ok: $1"
}

for tool in docker curl jq; do
	command -v "$tool" >/dev/null || fail "$tool is missing"
done

# Created first and started after the trap, so that a container that can't
# start is removed too. Docker picks a free port, on this computer only. The
# image is the one at hand, never one of a registry with the same name.
container="$(docker create --pull never --read-only --cap-drop ALL --publish 127.0.0.1::8080 "$image")"

cleanup() {
	status=$?
	if ((status != 0)); then
		echo "image-check: the container's log:" >&2
		docker logs "$container" >&2 || true
	fi
	docker rm --force "$container" >/dev/null
}
trap cleanup EXIT

# Without the certificates it serves, and every request to a source fails. No
# check here asks one.
certificates=/etc/ssl/certs/ca-certificates.crt
size="$(docker cp "$container:$certificates" - | tar -xOf - | wc -c)" || fail "no CA certificates at $certificates"
((size > 0)) || fail "$certificates is empty"
echo "ok: the CA certificates"

docker start "$container" >/dev/null

address="$(docker port "$container" 8080/tcp)"

for attempt in {1..50}; do
	health="$(curl --silent --fail --max-time 2 "http://$address/healthz")" && break
	((attempt < 50)) || fail "/healthz didn't answer"
	sleep 0.2
done
expect "/healthz" "$health" "ok"

# mcp sends one message to POST /mcp and prints the answer.
mcp() {
	curl --silent --show-error --fail --max-time 10 \
		--header 'Content-Type: application/json' \
		--header 'Accept: application/json, text/event-stream' \
		--data "$1" "http://$address/mcp"
}

answer="$(mcp '{"jsonrpc":"2.0","id":1,"method":"tools/list"}')"
# No get_indicator: the BCCR is off.
expect "tools/list" \
	"$(jq -r '[.result.tools[].name] | sort | join(" ")' <<<"$answer")" \
	"convert_currency find_territory get_cabys get_exchange_rate lookup_taxpayer search_cabys validate_id"

answer="$(mcp '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"validate_id","arguments":{"id":"4-000-042149"}}}')"
expect "validate_id" \
	"$(jq -c '.result.structuredContent | {valid, normalized, types: [.types[].type]}' <<<"$answer")" \
	'{"valid":true,"normalized":"4000042149","types":["juridica","nite"]}'

# The image says who runs it, and the process really is that one.
user="$(docker image inspect --format '{{.Config.User}}' "$image")"
[[ ! "${user%%:*}" =~ ^(0|root)?$ ]] || fail "the image runs as root: USER is '$user'"
echo "ok: the image's user is $user"
running="$(docker top "$container" -eo user,pid | awk 'NR == 2 { print $1 }')"
[[ ! "$running" =~ ^(0|root)?$ ]] || fail "the server runs as '$running'"
echo "ok: the server runs as $running"
