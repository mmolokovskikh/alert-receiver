# DEVX-2: Alert receiver

Receives Alertmanager v4 webhooks and shows what is firing now. Go standard library only.

## Run

Needs curl, and Go 1.26+ or Docker.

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
post resolved    # HighErrorRate disappears: 3 alerts left, 1 critical
```

Alertmanager: `webhook_configs: [{url: "http://HOST:8080/webhook", send_resolved: true}]`

**Steps:** validation → store → API and dashboard → tests → real Alertmanager check → review fixes.

## Assumptions and decisions

- **Identity** is the `fingerprint`; each alert's `status` counts. Absence from a notification removes nothing.
- **Validation:** `version` "4", envelope `status`, non-empty `alerts`, `truncatedAlerts` not negative; per alert
  `status`, `fingerprint`, `startsAt` and a non-empty `labels` object of strings (our choice; Alertmanager always sends
  one). Missing or blank `alertname` or `severity` is shown as `unknown`. Unknown fields are accepted.
- **One bad alert rejects the batch** (400; 413 above 10 MiB), so nothing is half applied. The cost: Alertmanager
  rejects that group again on every re-send until it is fixed, including its new and resolved alerts.
- **Severity filter** is exact. **Longest firing** is the earliest `startsAt`, ignoring the filter.
- **Restart loses all state.** Alerts return only when Alertmanager re-sends them (`repeat_interval`, 4h by default),
  so an empty page right after a restart does not mean all is well.
- **Ordering:** last arrival wins. A lost resolve leaves the alert until restart (no `endsAt` expiry).
- Assumes one Alertmanager (or HA cluster) without `max_alerts` truncation, on a **trusted network** (no auth or TLS).

## AI usage

**ChatGPT:** exercise analysis, implementation prompt, static review (found the demo script bug with a mock `curl`),
review-fix prompt. **Claude Code (Sonnet 5.5):** code, tests, script, notes; ran `go vet`, `go test -race`, `curl`,
Docker, Alertmanager 0.35.1. **Changed after my request to check against the task:** I approved dropping the prompt's
required `alertname` and 1 MiB limit, which blocked whole groups with a real Alertmanager.

## Next, most valuable first

1. Reconcile with Alertmanager's `GET /api/v2/alerts` (restarts, lost resolves, rejected groups).
2. Handle out-of-order events and show when the last notification arrived.
3. Authentication, TLS, rate limits, metrics, a watchdog, CI.
