# Fixtures

Answers of `/cuadro/1/series` on `https://apim.bccr.fi.cr`, with buy (indicator 317) and sell (318).
Dates are in Costa Rica.

| File | Origin |
|---|---|
| `cuadro-1-2026-10-07.json` | Recorded in production: a 200 for 2026-09-30 to 2026-10-07. Saturday 3 to Monday 5 October share one rate, which differs from Friday's. |
| `error-500-invalid-token.json` | Recorded on 2026-10-31: the body of the 500 that answers an invalid Bearer token. |
| `cuadro-1-with-tomorrow-and-nulls.json` | Synthetic, with the shape of the recorded one: it has tomorrow's rate, published in the afternoon, and a `null`. |
| `error-estado-false.json` | Synthetic: a 200 that says the request failed, with `estado: false`. |

A request without a token answers a 401 with an empty body, checked on 2026-10-31, so there is no fixture for it.
