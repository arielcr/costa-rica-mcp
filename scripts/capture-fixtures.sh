#!/usr/bin/env bash
# Records Hacienda's answers for the tests of internal/adapter/hacienda.
#
# It is run by hand. It makes seven requests, one a second, and stops at the
# first unexpected status. A failed request is never repeated, because Hacienda
# blocks an IP that asks too much. Afterwards, update the dates in
# testdata/README.md.
set -euo pipefail

out="$(cd "$(dirname "${BASH_SOURCE[0]}")/../internal/adapter/hacienda/testdata" && pwd)"
base=https://api.hacienda.go.cr
agent='costa-rica-mcp (+https://github.com/arielcr/costa-rica-mcp)'
tmp="$out/.capture"
trap 'rm -f "$tmp"' EXIT

# capture FILE STATUS CURL_ARGS... saves the body to FILE if the status is STATUS.
capture() {
	local file=$1 want=$2 got
	shift 2
	# -q first: a curlrc could add headers or retries.
	got=$(curl -q --silent --show-error --max-time 20 --user-agent "$agent" \
		--output "$tmp" --write-out '%{http_code} %{time_total}s' "$@")
	echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $got $file"
	if [[ ${got%% *} != "$want" ]]; then
		echo "unexpected status, want $want" >&2
		exit 1
	fi
	mv "$tmp" "$out/$file"
	sleep 1
}

capture taxpayer.json 200 "$base/fe/ae?identificacion=4000004017"
capture taxpayer-not-found.json 404 "$base/fe/ae?identificacion=3101999999"
capture cabys-search.json 200 --get --data-urlencode 'q=desarrollo web' --data 'top=25' "$base/fe/cabys"
capture cabys-search-empty.json 200 "$base/fe/cabys?q=zzzqqq&top=25"
capture cabys-code.json 200 "$base/fe/cabys?codigo=8314100000200"
capture cabys-code-unknown.json 200 "$base/fe/cabys?codigo=9999999999999"
capture rate-dolar.json 200 "$base/indicadores/tc/dolar"
# The history has answered 503 every time, which would stop this script. When it
# answers, enable this line, count it above, and use the recording instead of
# rate-history.synthetic.json.
# capture rate-history.json 200 "$base/indicadores/tc/dolar/historico?d=2026-03-14&h=2026-03-18"
