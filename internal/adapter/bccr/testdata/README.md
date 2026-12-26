# Fixtures

Answers of `https://apim.bccr.fi.cr`: `/cuadro/1/series`, with buy (indicator 317) and sell (318), and
`/indicadoresEconomicos/{code}/series`, of one indicator. Dates are in Costa Rica.

| File | Origin |
|---|---|
| `cuadro-1-2026-10-07.json` | Recorded in production: a 200 for 2026-09-30 to 2026-10-07. Saturday 3 to Monday 5 October share one rate, which differs from Friday's. |
| `error-500-invalid-token.json` | Recorded on 2026-10-31: the body of the 500 that answers an invalid Bearer token. |
| `cuadro-1-with-tomorrow-and-nulls.json` | Synthetic, with the shape of the recorded one: it has tomorrow's rate, published in the afternoon, and a `null`. |
| `error-estado-false.json` | Synthetic: a 200 that says the request failed, with `estado: false`. |
| `cuadro-1-2026-12-26.json` | Recorded on 2026-12-26 at 12:11, asked for 2025-12-24 to 2026-12-27, cut to the last days, nothing else changed. The year's end, with a weekend and Christmas: 2026-12-25 has its own rate. |
| `indicator-423-2026-12-26.json` | Recorded on 2026-12-26 at 12:11, asked for 2025-12-24 to 2026-12-27, cut to the last days, nothing else changed. Tasa básica pasiva. It has a value for tomorrow. |
| `indicator-3541-2026-12-26.json` | Recorded on 2026-12-26 at 12:11, asked for 2025-12-24 to 2026-12-27, cut to the last days, nothing else changed. Tasa de política monetaria. It has a value for tomorrow. |
| `indicator-23698-2026-12-26.json` | Recorded on 2026-12-26 at 12:11, asked for 2025-12-24 to 2026-12-27, cut to the last days, nothing else changed. Tasa efectiva en dólares. It has a value for tomorrow. |
| `indicator-98407-2026-12-26.json` | Recorded on 2026-12-26 at 12:11, asked for 2025-12-24 to 2026-12-27, cut to the last days, nothing else changed. Inflation, year on year: one value for each month, negative for some. |
| `indicator-89638-2026-12-26.json` | Recorded on 2026-12-26 at 12:11, asked for 2025-12-24 to 2026-12-27, cut to the last days, nothing else changed. The former series of inflation, which stopped in October and still answers. |

A request without a token answers a 401 with an empty body, checked on 2026-10-31, so there is no fixture for it.

## Codes

From the BCCR's catalog (`indicadoresEconomicos/descargar`), read on 2026-12-26.

| `indicator` | Code | Official name | Unit | Frequency |
|---|---|---|---|---|
| `tasa_basica_pasiva` | 423 | Tasa básica pasiva calculada por el BCCR | percent | daily |
| `tasa_politica_monetaria` | 3541 | Tasa política monetaria | percent | daily |
| `tasa_efectiva_dolares` | 23698 | Tasa efectiva en dólares | percent | daily |
| `inflacion_interanual` | 98407 | Índice de Precios al Consumidor (IPC), (Junio 2026 = 100) variación interanual | percent, year on year | monthly |

The metadata of 98407 says: unit "Porcentaje Variación Interanual", monthly, first value 1976-01-31, last
published on 2026-12-08.
