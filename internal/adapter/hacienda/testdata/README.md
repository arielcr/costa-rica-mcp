# Fixtures

Answers of `https://api.hacienda.go.cr`, saved byte for byte by `scripts/capture-fixtures.sh`.
Dates are in Costa Rica.

| File | Status | Path and query | Recorded |
|---|---|---|---|
| `taxpayer.json` | 200 | `/fe/ae?identificacion=4000004017` (the BCCR) | 2026-12-25 |
| `taxpayer-not-found.json` | 404 | `/fe/ae?identificacion=3101999999` (no such taxpayer) | 2026-12-25 |
| `cabys-search.json` | 200 | `/fe/cabys?q=desarrollo%20web&top=25` | 2026-12-25 |
| `cabys-search-empty.json` | 200 | `/fe/cabys?q=zzzqqq&top=25` | 2026-12-25 |
| `cabys-code.json` | 200 | `/fe/cabys?codigo=8314100000200` | 2026-12-25 |
| `cabys-code-unknown.json` | 200 | `/fe/cabys?codigo=9999999999999` | 2026-12-25 |
| `rate-dolar.json` | 200 | `/indicadores/tc/dolar` | 2026-12-25 |

## Synthetic

Written by hand, not recorded. Provoking these answers would mean misusing the API.

| File | Stands for |
|---|---|
| `forbidden.synthetic.html` | The 403 page of Hacienda's firewall |
| `gateway-not-found.synthetic.html` | The 404 page of a gateway in front of the API |
