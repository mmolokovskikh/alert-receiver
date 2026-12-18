# DEVX-2: Alert receiver

Receives Alertmanager v4 webhooks and shows what is firing now. Go standard library only.

## Run

Needs Go 1.26+ and curl.

```bash
go run .                      # port 8080, override with PORT=9000
go test -race ./...
docker build -t alert-receiver . && docker run --rm -p 8080:8080 alert-receiver   # without local Go
```

Dashboard: <http://localhost:8080/>. API: `GET /api/alerts[?severity=X]`, `/api/summary`, `/healthz`.

Demo, from a second terminal:

```bash
post() { curl -i -H 'Content-Type: application/json' --data-binary @examples/$1.json http://localhost:8080/webhook; }
post firing      # 4 alerts
post invalid     # 400 alerts[1].labels.alertname: is required; nothing changes, not even the valid alerts[0]
post resolved    # HighErrorRate disappears
curl -s 'http://localhost:8080/api/alerts?severity=critical'; curl -s http://localhost:8080/api/summary
```

Or use the script, which sends alerts timed relative to now: `scripts/test-alerts.sh [fire|resolve|invalid] [alertname]`
(set `URL=` for another address).

Real Alertmanager receiver: `webhook_configs: [{url: "http://HOST:8080/webhook", send_resolved: true}]`

## Main steps

Read the exercise → parsing and validation → in-memory store → HTTP API and HTML dashboard → tests
(including the examples above) → race tests, smoke test, Docker build.

## Assumptions and decisions

- **Identity** is the Alertmanager `fingerprint`. Each alert's own `status` counts, not the envelope's. Absence from a
  notification never removes an alert, since notifications cover single groups and may be truncated.
- **Validation:** required are `version` "4", envelope `status`, non-empty `alerts`, and per alert `status`, `fingerprint`,
  `labels.alertname`, `startsAt`. Unknown fields are accepted. One bad alert rejects the whole batch (400; 413 above 1 MiB),
  so a sender bug is visible rather than half applied. The cost: Alertmanager does not retry a 4xx, so that batch is lost.
- **Severity** is free text; missing or blank is `unknown`. The filter is exact and case-sensitive; empty means all.
- **Longest firing** is the earliest `startsAt` (ties: lowest fingerprint). The summary ignores the table filter.
- **Restart loses all state.** Alerts reappear only when Alertmanager notifies again (up to `repeat_interval`, 4h by
  default), so right after a restart an empty page does not mean all is well.
- **Ordering:** last arrival wins, so a late retry can bring back a resolved alert or remove a re-fired one.
- **One Alertmanager source** (or HA cluster) with `send_resolved: true` and no `max_alerts` truncation. A lost resolved
  notification leaves the alert listed until restart; `endsAt` is not used for expiry.
- **Trusted network only:** no authentication or TLS. Do not expose publicly without adding them.

## AI usage

Claude Code (Claude Sonnet 5.5), driven by `DEVX-2_IMPLEMENTATION_PROMPT.md`, generated the code, tests, examples,
Dockerfile, test script and these notes. Checks it ran: `gofmt`, `go vet`, `go test -race`, `go test -cover` (81.7%), `go build`
(Go 1.27.5), the demo with curl against `go run .`, a Docker build with health check, and a dashboard screenshot.
No real Alertmanager was used.

**Candidate review (changes made or output rejected):** pending.

## Next improvements, most valuable first

1. Reconcile with Alertmanager's `GET /api/v2/alerts` on startup and periodically (fixes restarts and lost resolves).
2. Handle out-of-order events (remember resolved fingerprint + `startsAt` for a while); show last-received time.
3. Authentication and TLS (or an authenticating proxy), rate and label-size limits.
4. Self-monitoring: metrics, and an alert when no notifications arrive (watchdog).
5. Dashboard search and grouping by label; CI running the checks above.
