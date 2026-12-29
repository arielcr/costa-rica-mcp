#!/usr/bin/env bash
# Tries the files of deploy/ on this computer: the server behind Caddy, and the
# update command. It needs docker, go, curl, jq and openssl, and the image that `make
# image` builds. It asks no source: no call here needs one.
#
#   make deploy-check
set -euo pipefail
cd "$(dirname "$0")/.."

image="${1:-costa-rica-mcp:dev}"

# It stands in for ghcr.io, so that update has versions to choose from.
registry_image="registry:3.1.5@sha256:b16f50434f3fc0f545c4b340b166b0d80f229c027859729bff1407396d006586"

fail() {
	echo "deploy-check: $*" >&2
	exit 1
}

# expect compares what a check got with what it should have got.
expect() {
	[[ "$2" == "$3" ]] || fail "$1: got '$2', want '$3'"
	echo "ok: $1"
}

for tool in docker go curl jq openssl; do
	command -v "$tool" >/dev/null || fail "$tool is missing"
done
docker image inspect "$image" >/dev/null 2>&1 || fail "there is no image $image: run make image"

# The files are used as they are. Only the ports change: free ones, on this
# computer only.
work="$(mktemp -d)"
cp deploy/compose.yaml deploy/Caddyfile deploy/update "$work/"
cat >"$work/ports.yaml" <<'YAML'
services:
  caddy:
    ports: !override ["127.0.0.1::80", "127.0.0.1::443"]
YAML
export COMPOSE_PROJECT_NAME="costa-rica-mcp-check-$$" COMPOSE_FILE="$work/compose.yaml:$work/ports.yaml"
registry="$COMPOSE_PROJECT_NAME-registry"
repository=""
flood=""

compose() {
	docker compose --env-file "$work/deploy.env" "$@"
}

stop_flood() {
	[[ -z "$flood" ]] || kill "$flood"
	wait
	flood=""
}

cleanup() {
	status=$?
	stop_flood 2>/dev/null || true
	if ((status != 0)); then
		echo "deploy-check: the containers' logs:" >&2
		compose logs --tail 40 >&2 || true
	fi
	compose down --volumes --timeout 5 >/dev/null 2>&1 || true
	docker rm --force --volumes "$registry" >/dev/null 2>&1 || true
	if [[ -n "$repository" ]]; then
		docker image ls --quiet --no-trunc "$repository" | sort -u | xargs docker image rm --force >/dev/null 2>&1 || true
	fi
	rm -rf "$work"
}
trap cleanup EXIT

# env_file writes the only file that differs between servers.
env_file() {
	printf 'PUBLIC_HOST=localhost\nIMAGE=%s\n' "$1" >"$work/deploy.env"
}

# port prints the port of this computer that leads to one of Caddy's.
port() {
	local address
	address="$(compose port caddy "$1")"
	echo "${address##*:}"
}

# https sends a request to the public address, whatever its port is today.
https() {
	curl --silent --show-error --max-time 20 --cacert "$work/root.crt" \
		--connect-to "localhost:443:127.0.0.1:$(port 443)" "$@"
}

mcp_headers=(--header 'Content-Type: application/json' --header 'Accept: application/json, text/event-stream')
list='{"jsonrpc":"2.0","id":1,"method":"tools/list"}'

# up starts both and waits for Caddy's own certificate, which stands in for the
# one that a public name gets.
up() {
	compose up --detach --quiet-pull 2>/dev/null
	for _ in {1..60}; do
		compose cp caddy:/data/caddy/pki/authorities/local/root.crt "$work/root.crt" >/dev/null 2>&1 &&
			[[ "$(https https://localhost/healthz 2>/dev/null)" == ok ]] && return
		sleep 0.5
	done
	fail "/healthz didn't answer over HTTPS"
}

env_file "$image"
up
echo "ok: /healthz over HTTPS"

expect "HTTP redirects to HTTPS" \
	"$(curl --silent --max-time 5 --output /dev/null --write-out '%{http_code} %{redirect_url}' \
		--connect-to "localhost:80:127.0.0.1:$(port 80)" http://localhost/mcp)" \
	"308 https://localhost/mcp"

# No get_indicator: the BCCR is off.
expect "tools/list" \
	"$(https "${mcp_headers[@]}" --data "$list" https://localhost/mcp | jq -r '[.result.tools[].name] | sort | join(" ")')" \
	"convert_currency find_territory get_cabys get_exchange_rate lookup_taxpayer search_cabys validate_id"

expect "only Caddy publishes ports, and only over TCP" \
	"$(docker compose -f "$work/compose.yaml" --env-file "$work/deploy.env" config --format json |
		jq -c '[.services | to_entries[] | {(.key): [.value.ports[]? | "\(.published)/\(.protocol)"]}] | add')" \
	'{"caddy":["80/tcp","443/tcp"],"server":[]}'

# requests writes what burst sends: requests with a different address each in
# X-Forwarded-For.
requests() {
	local https_port
	https_port="$(port 443)"
	for ((i = 1; i <= $1; i++)); do
		((i == 1)) || echo next
		cat <<-CONFIG
			silent
			url = "https://localhost/mcp"
			connect-to = "localhost:443:127.0.0.1:$https_port"
			cacert = "$work/root.crt"
			output = "/dev/null"
			write-out = "%{http_code}\n"
			header = "Content-Type: application/json"
			header = "Accept: application/json, text/event-stream"
			header = "X-Forwarded-For: 203.0.113.$((i % 250 + 1))"
			data = "${list//\"/\\\"}"
		CONFIG
	done >"$work/requests"
}

# burst sends them over one connection, so that they arrive at once, and prints
# the codes.
burst() {
	curl --parallel --parallel-max 50 --max-time 30 --config "$work/requests" || true
}

# The server takes 40 at once from one address and 50 from all. With 48, a
# refusal can only be the address's own limit, so the invented ones didn't
# count.
requests 48
sleep 1.5
codes="$(burst)"
[[ "$codes" == *429* ]] || fail "48 requests at once with invented addresses, and none refused"
echo "ok: an invented X-Forwarded-For gets no new limit"

# While this computer keeps its limit used up, someone else can still call: here,
# the container of Caddy. With no proxies set, they would share the limit.
requests 500
while :; do burst; done >"$work/codes" &
flood=$!
sleep 0.5
expect "a client has a limit of its own" \
	"$(compose exec -T caddy sh -c 'for i in 1 2 3 4 5; do
		wget -q -O /dev/null --no-check-certificate --header "Content-Type: application/json" \
			--header "Accept: application/json, text/event-stream" --post-data "$1" https://localhost/mcp && echo ok
	done' sh "$list" 2>&1 | xargs)" \
	"ok ok ok ok ok"
stop_flood
[[ "$(tail -n 1 "$work/codes")" == 429 ]] || fail "this computer had limit left, so that proves nothing"
[[ "$(compose logs server)" != *"trusted proxies"* ]] || fail "the server says that the number of proxies is wrong"

# Straight to the server, from where Caddy is.
expect "another Host is refused" \
	"$(compose exec -T caddy wget -q -S -O /dev/null --header 'Host: other.example' --header 'Content-Type: application/json' \
		--post-data "$list" http://server:8080/mcp 2>&1 | grep -oE 'HTTP/1.1 [0-9]+' | head -1)" \
	"HTTP/1.1 403"

# What a visitor sends must not reach the log, even when something fails.
compose stop --timeout 30 server 2>/dev/null
expect "with the server stopped, a 502" \
	"$(https --output /dev/null --write-out '%{http_code}' --header 'X-Test: canary' "${mcp_headers[@]}" --data "$list" 'https://localhost/mcp?canary')" \
	"502"
compose start server 2>/dev/null
# A client that announces more than it sends, and leaves.
https --http1.1 --max-time 1 --header 'Content-Length: 500' --header 'X-Test: canary' "${mcp_headers[@]}" --data "$list" \
	'https://localhost/mcp?canary' >/dev/null 2>&1 || true
# Someone who scans for servers that are getting a certificate.
openssl s_client -connect "127.0.0.1:$(port 443)" -servername localhost -alpn acme-tls/1 </dev/null >/dev/null 2>&1 || true
sleep 1
compose logs --no-log-prefix caddy >"$work/caddy.log" 2>&1
[[ -s "$work/caddy.log" ]] || fail "Caddy logged nothing at all, so this proves nothing"
leaked="$(grep -E 'canary|"(request|remote[a-z_]*|client_ip|uri|headers|user_agent)"|([0-9]{1,3}\.){3}[0-9]{1,3}' "$work/caddy.log" | head -3 || true)"
[[ -z "$leaked" ]] || fail "Caddy's log tells about a request: $leaked"
echo "ok: Caddy's log has no address, header or path"

certificate() {
	compose exec -T caddy sha256sum /data/caddy/certificates/local/localhost/localhost.crt | cut -d ' ' -f 1
}
before="$(certificate)"
compose down --timeout 30 2>/dev/null
up
expect "the certificate outlives the containers" "$(certificate)" "$before"

# --- update ---

docker run --detach --name "$registry" --publish 127.0.0.1::5000 "$registry_image" >/dev/null 2>&1
address="$(docker port "$registry" 5000/tcp)"
repository="localhost:${address##*:}/costa-rica-mcp"

# publish pushes an image that says it is a version. The binary is built here,
# where Go has its cache.
architecture="$(docker image inspect --format '{{.Architecture}}' "$image")"
publish() {
	CGO_ENABLED=0 GOOS=linux GOARCH="$architecture" go build -trimpath \
		-ldflags "-X github.com/arielcr/costa-rica-mcp/internal/cli.buildVersion=$2" \
		-o "$work/$1/costa-rica-mcp" ./cmd/costa-rica-mcp
	printf 'FROM %s\nCOPY costa-rica-mcp /costa-rica-mcp\n%s\n' "$image" "${3:-}" >"$work/$1/Dockerfile"
	docker build --quiet --tag "$repository:$1" "$work/$1" >/dev/null
	docker push --quiet "$repository:$1" >/dev/null
	docker image rm "$repository:$1" >/dev/null
}
# The first of them fills Go's cache for the rest. v9.0.2 starts and stops, over
# and over, and v9.0.3 answers, but isn't what it says.
publish v9.0.0 v9.0.0
publishing=()
publish v9.0.1 v9.0.1 & publishing+=($!)
publish v9.0.2 v9.0.2 'CMD ["version"]' & publishing+=($!)
publish v9.0.3 v9.0.0 & publishing+=($!)
for pid in "${publishing[@]}"; do wait "$pid" || fail "can't publish the images to try"; done

# update runs the command as the server would, for as long as given.
update() {
	CURL_CA_BUNDLE="$work/root.crt" "$work/update" "$@" >"$work/update.log" 2>&1
}
running() {
	https "${mcp_headers[@]}" --data '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"check","version":"0"}}}' \
		https://localhost/mcp | jq -r .result.serverInfo.version
}

env_file "$repository"
update v9.0.0 || fail "the first deployment failed: $(cat "$work/update.log")"
expect "the first deployment" "$(running)" "v9.0.0"
grep -qE "^IMAGE=$repository:v9\.0\.0@sha256:[0-9a-f]{64}$" "$work/deploy.env" || fail "deploy.env has no digest: $(cat "$work/deploy.env")"
echo "ok: deploy.env has the digest"
cp "$work/deploy.env" "$work/first.env"

update v9.0.1 || fail "the update failed: $(cat "$work/update.log")"
expect "an update" "$(running)" "v9.0.1"
old="$(sed -n 's/.*@//p' "$work/first.env")" new="$(sed -n 's/^IMAGE=.*@//p' "$work/deploy.env")"
if [[ "$old" == "$new" ]] || ! grep -q "$old" "$work/update.log" || ! grep -q "$new" "$work/update.log"; then
	fail "update doesn't print both digests: $(cat "$work/update.log")"
fi
echo "ok: it prints both digests"

for bad in v9.9.9 9.0.0 latest 'v9.0.0;id' ''; do
	cp "$work/deploy.env" "$work/before.env"
	! update "$bad" || fail "update took '$bad'"
	cmp -s "$work/deploy.env" "$work/before.env" || fail "'$bad' changed deploy.env"
done
expect "a version that doesn't exist, or isn't one, changes nothing" "$(running)" "v9.0.1"

for bad in v9.0.2 v9.0.3; do
	! UPDATE_WAIT=8 update "$bad" || fail "update took $bad, which doesn't work"
	cmp -s "$work/deploy.env" "$work/before.env" || fail "$bad stayed in deploy.env"
	expect "$bad doesn't work, so the version before it is back" "$(running)" "v9.0.1"
done

update v9.0.0 || fail "going back failed: $(cat "$work/update.log")"
expect "going back is the same command" "$(running)" "v9.0.0"
