# internal/ratelimit

A per-client request rate limit for the HTTP surface. Installing it limits
nothing: the middleware is built from `config.yml`'s `rate_limit` section by
`middleware.RateLimit`, and you add it to the stack yourself.

## Turn it on

`internal/httpserver/middleware.go` is yours, so weld does not edit it. Append
the limit after `Recover`, so a refused request still gets the CORS headers, a
request ID, a client address and an access-log line, but never reaches a handler:

```go
return append(chain, middleware.RateLimit(cfg))
```

`RateLimit` returns nil when `rate_limit.enabled` is false, so the line is
harmless while the limit is off, and `RATE_LIMIT_ENABLED=false` switches it off
without a code change. The section is validated by `Config.Validate` at startup,
so a bad setting fails the process instead of serving without the limit.

## How it limits

- **Token bucket per client.** A client may send `burst` requests at once and
  earns `requests_per_second` back. A refused request is answered `429` with the
  shared `{code, msg, data}` envelope and a `Retry-After` header in whole
  seconds.
- **The client is the address the chain resolved.** `ClientIP` reads what the
  global `ClientIP` middleware stored, so the limit and the access log always
  agree. An IPv6 client is grouped by its `/64`, so rotating inside one
  allocation does not mint new buckets.
- **Proxies must be named once.** Behind a reverse proxy or load balancer every
  request arrives from the proxy, so the whole site would share one bucket. List
  the proxy in `http.trusted_proxies`; the `ClientIP` middleware then resolves the
  caller from `X-Real-IP` or the last `X-Forwarded-For` item. There is no second
  trust list here, and with an empty list both the limit and the log use the
  transport peer.
- **Memory is bounded.** A bucket idle long enough to be full again is
  forgotten, and at most `max_clients` clients are tracked. A new client
  arriving at the cap is refused rather than admitted unlimited.
- **It is per process.** Each instance of a scaled-out service keeps its own
  buckets, so N instances allow roughly N times the configured rate. A shared
  limit needs a shared store (for example Redis), which this package does not
  provide.

## Other keys and per-route limits

`Middleware(limiter, key)` takes any `KeyFunc`. Key by a user ID from a validated
token, or by an API key, by writing your own; return `""` to exempt a request
(a health check, an internal caller). For a limit on some routes only, build a
`Limiter` with `New` and register `Middleware(limiter, key)` as a named policy in
`internal/di/http_policies.go`. A `KeyFunc` that runs outside the global chain
can resolve the address with `httpx.ResolveClientIP`.

## Configuration

| Setting | Environment | Default |
|---|---|---|
| `rate_limit.enabled` | `RATE_LIMIT_ENABLED` | `true` in the shipped `config.yml` |
| `rate_limit.requests_per_second` | `RATE_LIMIT_REQUESTS_PER_SECOND` | `10` |
| `rate_limit.burst` | `RATE_LIMIT_BURST` | `20` |
| `rate_limit.max_clients` | `RATE_LIMIT_MAX_CLIENTS` | `100000` |

An enabled section with a non-positive rate or a burst or client cap below one
fails `Config.Validate` at startup.
