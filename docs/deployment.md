# Deploying the remote server

costa-rica-mcp gives AI agents official Costa Rican public data: exchange rates, taxpayers, the CABYS catalog, the territorial division and ID formats. It speaks [MCP](https://modelcontextprotocol.io) over HTTP. It is an unofficial project, not affiliated with the BCCR, Hacienda or any government body.

**Nobody signs in.** Anyone who can reach the address can use it.

## Run one instance, always

**Set the maximum number of instances to 1.** Many platforms start more by themselves when traffic grows, unless you set that limit.

The limits towards the sources, their pauses and the cache live in the process's memory. With more than one instance:

- Each sends Hacienda up to 2 requests per second of its own. Five behind one IP send up to 10 per second, more with their bursts, and above 10 per second Hacienda blocks the IP for 10 minutes, for every user.
- A source that asks one instance to stop still gets requests from the others.
- Each asks again what another already has in its cache.

Answers stay correct. Only the protection is lost, and the server can't detect it. A rolling deploy that overlaps the old and the new instance for a moment is safe: that is 4 per second.

## A server of your own, step by step

The files in [`deploy/`](../deploy) set up one small server: [Caddy](https://caddyserver.com), which gets the certificate by itself, in front of one instance. To run the image somewhere else, go to [Run it](#run-it).

You need:

- A provider that takes cloud-init and has Ubuntu 24.04, with 1 GB of memory and an IPv4 address that only your server uses.
- A domain whose DNS you manage.
- An SSH key, better one only for this server. The commands below use `~/.ssh/costa_rica_mcp`, which `ssh-keygen -t ed25519 -f ~/.ssh/costa_rica_mcp` creates.

Run the commands from a clone of this repository, on the tag of the version you deploy. `mcp.example.com` and `203.0.113.10` stand for your name and your server's address.

### 1. Create the server

Put your public key in the cloud-init file. This prints the result, and leaves the file as it is:

```sh
sed "s|SSH_PUBLIC_KEY|$(cat ~/.ssh/costa_rica_mcp.pub)|" deploy/cloud-init.yaml
```

Check that the line under `ssh_authorized_keys` has your whole key.

Create the server with Ubuntu 24.04 and paste that as its user data. On DigitalOcean the box is in Additional Options, "Startup scripts". Don't turn on IPv6: Docker can hide the addresses of IPv6 clients, and then they'd all share one limit.

At its first start, the server:

- Creates the user `deploy`, which logs in with your key and can use `sudo` without a password. Nobody logs in as root or with a password.
- Closes every port except 22, 80 and 443.
- Installs Docker.
- Turns on automatic security updates, Docker's included. When one needs it, the server restarts at 3:00 in Costa Rica.

**Keep the key.** If you lose it, nobody can get in, and the way back is a new server. That loses nothing: the server keeps no data.

### 2. Connect

Add the server to `~/.ssh/config`:

```text
Host costa-rica-mcp
  HostName 203.0.113.10
  User deploy
  IdentityFile ~/.ssh/costa_rica_mcp
  IdentitiesOnly yes
```

The first time, SSH shows the fingerprint of the server's key, and you accept it. To know that it is your server and not another one in the way, show the fingerprint on the server's own screen:

```sh
ssh costa-rica-mcp 'ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub | sudo tee /dev/tty1'
```

Then open the server's console on your provider's website, and compare. On DigitalOcean it is in Settings, "Recovery console". You don't need to log in there.

Wait until the first start ends:

```sh
ssh costa-rica-mcp cloud-init status --wait --long
```

It has to say `status: done`, with no errors. With an error, something is missing, and it can be the firewall: create the server again.

The first start also updates Ubuntu, so the server may ask for a restart when you log in. Do it now, before anything runs there:

```sh
ssh costa-rica-mcp sudo reboot
```

**Can it reach Hacienda?** Check now, before the rest. Hacienda may refuse the addresses of some providers or regions:

```sh
ssh costa-rica-mcp curl -sS --max-time 20 https://api.hacienda.go.cr/indicadores/tc/dolar
```

### 3. Point the name to it

Create an A record from `mcp.example.com` to the server's IPv4 address, and no AAAA. On Cloudflare, set it to "DNS only": [In a flood](#in-a-flood) says why. Wait until `dig +short mcp.example.com` shows the address, because Caddy asks for the certificate at its first start.

### 4. Deploy

```sh
scp deploy/compose.yaml deploy/Caddyfile deploy/update costa-rica-mcp:/opt/costa-rica-mcp/
scp deploy/deploy.env.example costa-rica-mcp:/opt/costa-rica-mcp/deploy.env
ssh costa-rica-mcp "sed -i 's|^PUBLIC_HOST=.*|PUBLIC_HOST=mcp.example.com|' /opt/costa-rica-mcp/deploy.env"
ssh costa-rica-mcp sudo /opt/costa-rica-mcp/update v0.2.0
```

Then run the checks in [Check a new deployment](#check-a-new-deployment). The number of proxies is 1 and is set already.

Point an uptime monitor at `https://mcp.example.com/healthz`. It says that the server is up, not that Hacienda is. The public server uses [DigitalOcean Uptime](https://docs.digitalocean.com/products/uptime/), which costs 1 USD a month for each check. It asks over HTTPS from four regions, and sends an email when:

- the server has been down from every region for 5 minutes;
- the certificate has 14 days or less left, so Caddy hasn't renewed it.

To try the first one, stop only the server with `ssh costa-rica-mcp sudo docker stop costa-rica-mcp-server-1`, wait for the email, and start it with `docker start` in the same way. Caddy stays up and answers 502, which counts as down. On 2026-12-28 the server was stopped at 17:57:43 and the email came at 18:06, about 8.5 minutes later.

### Update, and go back

```sh
ssh costa-rica-mcp sudo /opt/costa-rica-mcp/update v0.2.1
```

This downloads that version, writes its digest in `deploy.env` and starts it. If the public address doesn't answer with that version within a minute, it puts the one before it back and ends with an error. The server is gone for about a second. The requests that arrive then wait, but expect a few to fail with a 502: in the first real update, 1 of 53 did. To go back later, run it with the older version.

When a release changes the files in `deploy/`, copy the three of them again before you update. If the `Caddyfile` changed, restart Caddy too: `ssh costa-rica-mcp sudo docker restart costa-rica-mcp-caddy-1`.

### Read the logs

```sh
ssh costa-rica-mcp sudo docker logs --tail 50 costa-rica-mcp-server-1
ssh costa-rica-mcp sudo docker logs --tail 50 costa-rica-mcp-caddy-1
```

Neither says who asked or for what. Caddy keeps no access log, and its messages about failed requests are off, because they'd have the client's address. So when the server doesn't answer, look at the server's log.

### In a flood

With "DNS only", the server's address is public and nothing stands in front of it. The [limits](#count-the-proxies) stop a client that asks too much, not one that fills the connection.

Cloudflare's proxy would stop it, but then Cloudflare reads every request, IDs included, and its protection against bots can stop Claude. It's for an emergency, and it takes three changes together:

1. In `compose.yaml`, 2 trusted proxies instead of 1.
2. In the `Caddyfile`, Cloudflare's [ranges](https://www.cloudflare.com/ips/) in `trusted_proxies`, inside `servers`.
3. In your provider's firewall, ports 80 and 443 open to those ranges only. The server's own firewall can't do it: Docker opens its ports around it.

Cloudflare's free certificate [covers one level](https://developers.cloudflare.com/ssl/edge-certificates/universal-ssl/limitations/) under your domain: `mcp.example.com`, and not `costa-rica.mcp.example.com`. A deeper name needs a paid certificate there, or a shorter name.

## Run it

The published image is for amd64 and arm64. `v0.2.0` below is a version: the [releases page](https://github.com/arielcr/costa-rica-mcp/releases) has the newest one.

```sh
docker run -d --name costa-rica-mcp \
  --restart unless-stopped --stop-timeout 30 --memory 256m \
  --read-only --cap-drop ALL \
  --log-driver json-file --log-opt max-size=10m --log-opt max-file=3 \
  -p 127.0.0.1:8080:8080 \
  ghcr.io/arielcr/costa-rica-mcp:v0.2.0
```

To run your own build, `make image` in a clone makes `costa-rica-mcp:dev`, for the architecture of that computer. Put that name in the last line.

The command publishes the port on this computer only. To open it to others, put a proxy with TLS in front (see [Behind a proxy](#behind-a-proxy)).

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

To pass flags instead, repeat the whole command after the image's name: `ghcr.io/arielcr/costa-rica-mcp:v0.2.0 serve --addr :8080 --hacienda-rps 1`. Without `--addr :8080` the server listens inside the container only, and nothing reaches it. For the same reason, `COSTA_RICA_MCP_ADDR` does nothing in this image.

## Behind a proxy

TLS belongs to the proxy or the platform: the server speaks plain HTTP.

So does a limit on open connections, which the server doesn't have. It ends a request that takes over 5 seconds to arrive and a connection that is idle for 120.

### Count the proxies

The server takes 10 requests per second from each client address (a /64 for IPv6), with bursts of 40, and 50 per second in all. Above that it answers 429. To know the client's address behind a proxy, set `COSTA_RICA_MCP_TRUSTED_PROXIES` to the number of proxies in front that add an address to `X-Forwarded-For`. A load balancer and a reverse proxy behind it, for example, are 2.

**Each proxy after the first must add to `X-Forwarded-For`** the address it got the request from. One that replaces the header there makes every number wrong. Caddy does that by default with the header of a proxy it hasn't been told to trust: see its `trusted_proxies`.

**With a number above 0, nothing but the proxies may reach the server's port.** A client that reaches it directly can invent an address for each request and get a new limit each time, and a check through the proxy can't see that. Publish the port on loopback or on a private network, and on a platform, close any address that goes around the proxy.

- **Too low** (or `0` behind a proxy): everyone behind the proxy shares one limit.
- **Too high:** a client can invent its address and get a new limit each time, while the clients that invent nothing share one.
- **A proxy that adds the address with its port** (`203.0.113.5:4711`): the server can't read it, and everyone shares the proxy's limit, whatever the number.

[Check the number](#check-the-number-of-proxies) after you deploy. The server also warns in its log, once until it restarts, when the header doesn't have an address where the number says:

```sh
docker logs costa-rica-mcp 2>&1 | grep 'trusted proxies'
```

No line doesn't prove the number: one that is too low never warns. A request sent past the proxy logs it too. Remove the container and run it again to clear it.

### The public host

Set `COSTA_RICA_MCP_PUBLIC_HOST` to the name that clients use, such as `mcp.example.com`, without scheme, port or path. Requests with another `Host` then get a 403, except the loopback names and `/healthz`. The proxy must pass on the `Host` that the client sent: some replace it with the address of the server behind them. Then every request gets a 403, or, if that address is a loopback one, every name passes. With nginx, set `proxy_set_header Host $host;`.

Without it, this image answers to any `Host`. It is required when the proxy reaches the server over loopback, such as a proxy on the same machine as a binary run directly, or a sidecar that shares the container's network. Without it, those requests get a 403.

For a name of `mcp.example.com` and one proxy, the command is:

```sh
docker run -d --name costa-rica-mcp \
  --restart unless-stopped --stop-timeout 30 --memory 256m \
  --read-only --cap-drop ALL \
  --log-driver json-file --log-opt max-size=10m --log-opt max-file=3 \
  -p 127.0.0.1:8080:8080 \
  -e COSTA_RICA_MCP_PUBLIC_HOST=mcp.example.com \
  -e COSTA_RICA_MCP_TRUSTED_PROXIES=1 \
  ghcr.io/arielcr/costa-rica-mcp:v0.2.0
```

If the container from [Run it](#run-it) exists, remove it first with `docker stop -t 30 costa-rica-mcp && docker rm costa-rica-mcp`.

## The way out

The server needs DNS and HTTPS to `api.hacienda.go.cr`. With `--bccr`, also to `apim.bccr.fi.cr`.

**The outbound IP should belong to this server alone.** Hacienda blocks an IP for 10 minutes above 10 requests per second. This server sends at most 2 per second, with bursts of 4, but on a platform that shares outbound addresses, someone else's requests to Hacienda count against the same IP.

## Logs and privacy

The logs go to stderr (`docker logs costa-rica-mcp`). They have the start and the stop, the name, duration and outcome of each tool call, the source of a failure, whether the cache answered, the failures and pauses of a source, and [a warning](#count-the-proxies) when the number of proxies looks wrong. Refused requests aren't logged.

Docker's default log driver, `json-file`, has no size limit, so both `docker run` commands above keep 3 files of 10 MB at most. The oldest lines are deleted.

On another platform, set its own limit: the server writes to stderr and never limits how much.

**They never have parameters, results, IDs, names, clients' IP addresses or tokens.** The server does log the address it listens on. Your proxy or platform may log addresses by itself: check its settings.

Taxpayer data is kept in memory only, for up to 12 hours, and the cache is shared. An answer doesn't say when it was fetched, only that it can be up to 12 hours old. Someone who tries can still learn that an ID was looked up in that time, though never by whom: a cached answer comes faster, and it comes while Hacienda fails or is paused.

They can also learn roughly when. Each answer is dropped after a random time: between 6 and 12 hours for a taxpayer, and between 30 and 60 minutes for an ID that Hacienda doesn't have. So whoever keeps asking can place the lookup in a window of 6 hours or of 30 minutes, or less if they started soon after it. One case is more exact: whoever fills the cache with 5,000 other lookups, in about 40 minutes, leaves in it only what was asked for since they began.

## The BCCR stays off

By default the server serves no data from the Banco Central de Costa Rica's own API, and it ignores `BCCR_TOKEN`, with a warning in the log.

`--bccr` adds that data: a second source of exchange rates, with past dates, and the `get_indicator` tool. **Turn it on only with the BCCR's authorization.** The terms of its website forbid distributing its content without it, and a public server distributes it.

With the authorization, export `BCCR_TOKEN` in your shell. Remove the container that runs, with `docker stop -t 30 costa-rica-mcp && docker rm costa-rica-mcp`, and run your `docker run` command again with this line just above the last one, which is the image's name:

```sh
  -e COSTA_RICA_MCP_BCCR=true -e BCCR_TOKEN \
```

The token has no flag, so that it doesn't show in the list of processes. `docker inspect` does show it. With `--bccr` and no token, the server doesn't start.

## Check a new deployment

These need `curl` and `jq`, and ask no source. Set `URL` to your server: its public address, such as `https://mcp.example.com`, or `http://127.0.0.1:8080` while it has no proxy.

```sh
URL=http://127.0.0.1:8080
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

If you set the public host, another name is refused. Run this on the server, straight to the port:

```sh
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: other.example.com' http://127.0.0.1:8080/mcp
```

```text
403
```

With the files in `deploy/`, that port isn't open on the server. Ask from Caddy's container, and look for the same 403:

```sh
sudo docker exec costa-rica-mcp-caddy-1 wget -S -O /dev/null --header 'Host: other.example.com' http://server:8080/mcp
```

These don't show that the way out works. For that, connect a client and ask it for today's exchange rate.

### Check the number of proxies

Run these from outside, through the proxy, with `URL` set to the public address. They send requests that only count against the limit: a 405 is one that passed it, and a 429 one that didn't.

```sh
codes() { curl -s -Z -o /dev/null -w '%{http_code}\n' "$@" | sort | uniq -c; }
codes "$URL/mcp?n=[1-100]"; sleep 1; codes -H 'X-Forwarded-For: 192.0.2.1, 192.0.2.2, 192.0.2.3, 192.0.2.4, 192.0.2.5, 192.0.2.6' "$URL/mcp?n=[1-30]"
```

The first uses up your limit: expect about 40 of 405 and the rest of 429. The second claims to come through other addresses:

- **Some 429:** the claim was ignored. Go on with the next check. Some 405 are normal, because the limit lets 10 more through each second.
- **All 405:** the number is too high.

Other codes mean that the requests don't arrive. A 403 is the server refusing the name: the one in `URL` isn't the public host, or the proxy replaces `Host`. A 502 is the proxy not reaching the server. If the first shows no 429 at all, more than one instance may be running, or your requests arrive too slowly to reach the limit.

Then check that others don't share your limit. Keep this running on one computer:

```sh
while true; do codes "$URL/mcp?n=[1-100]"; done
```

Meanwhile, on a computer on **another network**, set `URL`, define `codes` as above and run this once:

```sh
codes "$URL/mcp?n=[1-30]"
```

- **All 405:** good, each has its own limit.
- **Mostly 429:** both share one. The number is too low or too high, or a proxy adds the address with its port or replaces the header.

Stop the loop with Ctrl+C. Then look for [the warning](#count-the-proxies) in the log.

## Add it to Claude

Claude connects from Anthropic's servers, not from your computer, so the server needs a public HTTPS address on port 443. The URL ends in `/mcp`, such as `https://mcp.example.com/mcp`.

On claude.ai, open **Plugins**, then **Connectors**, select **Add**, then **Add custom connector**, paste the URL, and select **Continue** and **Add**. The name and the sign-in method are detected automatically. Anthropic's [guide](https://claude.com/docs/connectors/custom/add-unlisted) has the current steps.

In Claude Code:

```sh
claude mcp add --transport http costa-rica https://mcp.example.com/mcp
```

To test it from end to end, make this connector the only source of the conversation. Turn off web search and every other connector, or ask in the question not to use the web. With web search on, Claude can answer from other sites when the server gives an error, and then the answer says nothing about the server.

## Memory

**Give it 256 MiB.** With every cache full and 10,000 client addresses, under 50 requests per second, the most it takes, the container used 158 MiB. This was measured on arm64 with `docker stats`, against a stand-in for Hacienda with made-up answers of a realistic size, without `--bccr`. Empty, it uses far less, and the cache fills as people ask.
