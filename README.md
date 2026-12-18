# DEVX-2: Alert receiver

Receives Alertmanager v4 webhooks and shows what is firing now. Go standard library only.

## Run

Needs Go 1.26+ or Docker, and curl.

```bash
go run .                 # port 8080, override with PORT=9000
go test -race ./...
docker build -t alert-receiver . && docker run --rm -p 8080:8080 alert-receiver
```

Dashboard: <http://localhost:8080/>. API: `/api/alerts[?severity=X]`, `/api/summary`, `/healthz`.
Demo from a second terminal (or `scripts/test-alerts.sh [fire|resolve|invalid] [alertname]`):

```bash
post() { curl -i -H 'Content-Type: application/json' --data-binary @examples/$1.json localhost:8080/webhook; }
post firing      # 4 alerts
post invalid     # 400 for alerts[1].startsAt; nothing is stored, not even the valid alerts[0]
post resolved    # HighErrorRate disappears
```

Alertmanager: `webhook_configs: [{url: "http://HOST:8080/webhook", send_resolved: true}]`

**Main steps:** validation → in-memory store → API and dashboard → tests → check with a real Alertmanager.

## Assumptions and decisions

- **Identity** is the `fingerprint`; each alert's own `status` counts. Absence from a notification removes nothing.
- **Validation:** `version` "4", envelope `status`, non-empty `alerts`; per alert `status`, `fingerprint`, `startsAt`.
  Missing or blank `alertname` or `severity` is shown as `unknown`. Unknown fields are accepted.
- **One bad alert rejects the batch** (400; 413 above 10 MiB), so nothing is half applied. The cost: Alertmanager
  rejects that group again on every re-send until it is fixed, including its new and resolved alerts.
- **Severity filter** is exact; empty means all. **Longest firing** is the earliest `startsAt`, ignoring the filter.
- **Restart loses all state.** Alerts return only when Alertmanager re-sends them (`repeat_interval`, 4h by default),
  so an empty page right after a restart does not mean all is well.
- **Ordering:** last arrival wins. A lost resolved notification leaves the alert until restart (no `endsAt` expiry).
- Assumes one Alertmanager (or HA cluster) without `max_alerts` truncation, on a **trusted network** (no auth or TLS).

## AI usage

Claude Code (Claude Sonnet 5.5), driven by `DEVX-2_IMPLEMENTATION_PROMPT.md`, wrote the code, tests, examples,
script, Dockerfile and notes, and checked them with `go vet`, `go test -race`, curl, Docker and Alertmanager 0.35.1.
**Changed after my request to check it against the task:** the prompt required `alertname` and suggested a 1 MiB
limit; with a real Alertmanager both blocked whole groups, so I approved relaxing them.

## Next, most valuable first

1. Reconcile with Alertmanager's `GET /api/v2/alerts` (fixes restarts, lost resolves and rejected groups).
2. Handle out-of-order events and show when the last notification arrived.
3. Authentication, TLS and rate limits; metrics, a watchdog for missing notifications, CI.
