# Deploying the remote server

costa-rica-mcp gives AI agents official Costa Rican public data: exchange rates, taxpayers, the CABYS catalog, the territorial division and ID formats. It speaks [MCP](https://modelcontextprotocol.io) over HTTP. It is an unofficial project, not affiliated with the BCCR, Hacienda or any government body.

**Nobody signs in.** Anyone who can reach the address can use it.

## Run one instance, always

**Set the maximum number of instances to 1.** Many platforms start more by themselves when traffic grows, unless you set that limit.

The limits towards the sources, their pauses and the cache live in the process's memory. With more than one instance:

- Each sends Hacienda up to 2 requests per second of its own. Five behind one IP reach the 10 per second at which Hacienda blocks it for 10 minutes, for every user.
- A source that asks one instance to stop still gets requests from the others.
- Each asks again what another already has in its cache.

Answers stay correct. Only the protection is lost, and the server can't detect it. A rolling deploy that overlaps the old and the new instance for a moment is safe: that is 4 per second.

## Run it

The server isn't in the v0.1.0 release, so build the image from the source:

```sh
git clone https://github.com/arielcr/costa-rica-mcp.git
cd costa-rica-mcp
docker build -t costa-rica-mcp .
```

It builds for amd64 and arm64. Add `--platform linux/amd64` if your server isn't of the same architecture as the computer that builds.

```sh
docker run -d --name costa-rica-mcp \
  --restart unless-stopped --stop-timeout 30 --memory 256m \
  --read-only --cap-drop ALL \
  -p 127.0.0.1:8080:8080 \
  costa-rica-mcp
```

This publishes the port on this computer only. To open it to others, put a proxy with TLS in front (see [Behind a proxy](#behind-a-proxy)).

- MCP is at `POST /mcp`, without sessions.
- `GET /healthz` answers `ok` while the process is up. It asks no source, and it has no limit and no check of the name. The image has no `HEALTHCHECK`: point your platform's check at this path.
- The image holds the binary and the CA certificates, with no shell. It runs as user 65532 and writes no file.
- A stop (SIGTERM) waits up to 25 seconds for the calls in flight. Give the process 30 seconds before it is killed. Some platforms give 10 by default, as `docker stop` does: use `docker stop -t 30`, or `--stop-timeout 30` as above.

### Settings

Set them as environment variables, with `-e`. Each has a flag too, and the flag wins.

| Flag | Variable | Default | What it does |
|---|---|---|---|
| `--addr` | `COSTA_RICA_MCP_ADDR` | `127.0.0.1:8080` | host:port to listen on. The image passes `--addr :8080`, all interfaces |
| `--public-host` | `COSTA_RICA_MCP_PUBLIC_HOST` | none | Name the server is reached by, the only one accepted besides the loopback ones |
| `--trusted-proxies` | `COSTA_RICA_MCP_TRUSTED_PROXIES` | `0` | Proxies in front, to read the client's address from `X-Forwarded-For` |
| `--hacienda-rps` | `COSTA_RICA_MCP_HACIENDA_RPS` | `2` | Requests per second to Hacienda, 1 or 2 |
| `--bccr` | `COSTA_RICA_MCP_BCCR` | off | Serve the BCCR's data too, with `BCCR_TOKEN`. Needs the authorization of the BCCR |

To pass flags instead, repeat the whole command after the image name: `costa-rica-mcp serve --addr :8080 --hacienda-rps 1`. Without `--addr :8080` the server listens inside the container only, and nothing reaches it. For the same reason, `COSTA_RICA_MCP_ADDR` does nothing in this image.

## Behind a proxy

TLS belongs to the proxy or the platform: the server speaks plain HTTP.

So does a limit on open connections, which the server doesn't have. It ends a request that takes over 5 seconds to arrive and a connection that is idle for 120.

### Count the proxies

The server takes 10 requests per second from each client address (a /64 for IPv6), with bursts of 40, and 50 per second in all. Above that it answers 429. To know the client's address behind a proxy, set `COSTA_RICA_MCP_TRUSTED_PROXIES` to the number of proxies in front that add an address to `X-Forwarded-For`. A load balancer and a reverse proxy behind it, for example, are 2.

- **Too low** (or `0` behind a proxy): everyone behind the proxy shares one limit.
- **Too high:** a client can invent its address, and get a new limit each time.
- **A proxy that adds the address with its port** (`203.0.113.5:4711`): the server can't read it, and everyone shares the proxy's limit, whatever the number.

[Check the number](#check-the-number-of-proxies) after you deploy.

### The public host

Set `COSTA_RICA_MCP_PUBLIC_HOST` to the name that clients use, such as `mcp.example.com`, without scheme, port or path. Requests with another `Host` then get a 403, except the loopback names and `/healthz`. The proxy must pass on the `Host` that the client sent: some replace it with the address of the server behind them.

Without it, this image answers to any `Host`. It is required when the proxy reaches the server over loopback, such as a proxy on the same machine as a binary run directly, or a sidecar that shares the container's network. Without it, those requests get a 403.

For a name of `mcp.example.com` and one proxy, the command is:

```sh
docker run -d --name costa-rica-mcp \
  --restart unless-stopped --stop-timeout 30 --memory 256m \
  --read-only --cap-drop ALL \
  -p 127.0.0.1:8080:8080 \
  -e COSTA_RICA_MCP_PUBLIC_HOST=mcp.example.com \
  -e COSTA_RICA_MCP_TRUSTED_PROXIES=1 \
  costa-rica-mcp
```

If the container from [Run it](#run-it) exists, remove it first with `docker stop -t 30 costa-rica-mcp && docker rm costa-rica-mcp`.

## The way out

The server needs DNS and HTTPS to `api.hacienda.go.cr`. With `--bccr`, also to `apim.bccr.fi.cr`.

**The outbound IP should belong to this server alone.** Hacienda blocks an IP for 10 minutes above 10 requests per second. This server sends at most 2 per second, with bursts of 4, but on a platform that shares outbound addresses, someone else's requests to Hacienda count against the same IP.

## Logs and privacy

The logs go to stderr (`docker logs costa-rica-mcp`). They have the start and the stop, the name, duration and outcome of each tool call, the source of a failure, whether the cache answered, and the failures and pauses of a source. Refused requests aren't logged.

**They never have parameters, results, IDs, names, IP addresses or tokens.** Your proxy or platform may log addresses by itself: check its settings.

Taxpayer data is kept in memory only, for up to 12 hours, and the cache is shared. Whoever asks for a taxpayer that someone else asked for in that time gets the time of the first request, so they learn that someone asked, and when, but not who.

## The BCCR stays off

By default the server serves no data from the Banco Central de Costa Rica's own API, and it ignores `BCCR_TOKEN`, with a warning in the log.

`--bccr` adds that data: a second source of exchange rates, with past dates, and the `get_indicator` tool. **Turn it on only with the BCCR's authorization.** The terms of its website forbid distributing its content without it, and a public server distributes it.

With the authorization, export `BCCR_TOKEN` in your shell and add these to `docker run`. The token has no flag, so that it doesn't show in the list of processes. `docker inspect` does show it.

```sh
  -e COSTA_RICA_MCP_BCCR=true -e BCCR_TOKEN \
```

With `--bccr` and no token, the server doesn't start.

## Check a new deployment

These need `curl` and `jq`, and ask no source. Use your own address:

```sh
URL=http://127.0.0.1:8080   # from outside: https://mcp.example.com
```

```sh
curl -s "$URL/healthz"
```

```text
ok
```

```sh
curl -s "$URL/mcp" \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' | jq -c '[.result.tools[].name]'
```

```text
["convert_currency","find_territory","get_cabys","get_exchange_rate","lookup_taxpayer","search_cabys","validate_id"]
```

With `--bccr` there is also `get_indicator`.

```sh
curl -s "$URL/mcp" \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"validate_id","arguments":{"id":"4-000-042149"}}}' |
  jq -c '.result.structuredContent | {valid, normalized}'
```

```text
{"valid":true,"normalized":"4000042149"}
```

If you set the public host, another name is refused. Run this on the server, past the proxy:

```sh
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: other.example.com' http://127.0.0.1:8080/mcp
```

```text
403
```

These don't show that the way out works. For that, connect a client and ask it for today's exchange rate.

### Check the number of proxies

Run these from outside, through the proxy, with `URL` set to the public address. They send requests that only count against the limit: a 405 is one that passed it, and a 429 one that didn't.

```sh
codes() { curl -s -Z -o /dev/null -w '%{http_code}\n' "$@" | sort | uniq -c; }
codes "$URL/mcp?n=[1-100]"; sleep 1; codes -H 'X-Forwarded-For: 198.51.100.7' "$URL/mcp?n=[1-30]"
```

The first uses up your limit: expect about 40 of 405 and the rest of 429. The second claims to come from another address:

- **Mostly 429:** good, the claim was ignored.
- **All 405:** the number is too high.

If the first shows no 429 at all, more than one instance may be running, or your requests arrive too slowly to reach the limit.

Then check that the number isn't too low. Keep this running on one computer:

```sh
while true; do codes "$URL/mcp?n=[1-100]"; done
```

Meanwhile, on a computer on **another network**, set `URL`, define `codes` as above and run this once:

```sh
codes "$URL/mcp?n=[1-30]"
```

- **All 405:** good, each has its own limit.
- **Mostly 429:** both share one. The number is too low, or a proxy adds the address with its port.

Stop the loop with Ctrl+C.

## Add it to Claude

Claude connects from Anthropic's servers, not from your computer, so the server needs a public HTTPS address on port 443. The URL ends in `/mcp`, such as `https://mcp.example.com/mcp`.

On claude.ai, open [Customize > Connectors](https://claude.ai/customize/connectors), select **Add**, then **Add custom connector**, enter the URL, choose **No sign-in** and select **Add**. On Team and Enterprise plans an Owner adds it, in Organization settings > Connectors. Labels can change: Anthropic's [guide](https://claude.com/docs/connectors/custom/add-unlisted) has the current ones.

In Claude Code:

```sh
claude mcp add --transport http costa-rica https://mcp.example.com/mcp
```

## Memory

**Give it 256 MiB.** With every cache full and 10,000 client addresses, under 50 requests per second, the most it takes, the container used 158 MiB. This was measured on arm64 with `docker stats`, against a stand-in for Hacienda with made-up answers of a realistic size, without `--bccr`. Empty, it uses far less, and the cache fills as people ask.
