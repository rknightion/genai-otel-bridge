# internal/httpx

Shared outbound HTTP client: custom User-Agent (Go's default is WAF-blocked), per-request rate
token, SSRF egress guard, redirect credential guard, TLS >= 1.2.

## Observer & tracing

- `Config.Observer` fires once per request sent upstream (post-guard, post-limiter); `Duration` is
  time to headers; `Target` is host only (low-cardinality).
- `otelhttp` wraps transport for CLIENT spans under the request context (`loop.tick`) with a no-op
  meter provider (`Observer` owns HTTP metrics).

## SSRF & redirect guards

- `Config.AllowHosts` empty = default-allow (opposite of `source.Guard`).
- Always blocked (even with `AllowPrivate`): cloud metadata (`169.254.169.254`, `100.100.100.200`,
  `fd00:ec2::254`), CGNAT `100.64.0.0/10` (`IsPrivate` misses it) and link-local. Loopback, RFC-1918
  and unspecified require `AllowPrivate`.
- Runs both at dialer `Control` (direct dials) and pre-request `checkDest` (proxied path; resolution
  failure fails closed). Proxy DNS-rebinding race is an accepted residual.
- `CheckRedirect` anchors on original host and HTTPS scheme (Go strips only `Authorization`/`Cookie`,
  not custom vendor auth headers like `x-portkey-api-key`), up to 10 hops.
- Callers rendering transport/signed-URL errors must pass them through `RedactURLError` first.
