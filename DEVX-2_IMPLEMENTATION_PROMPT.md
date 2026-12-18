# DEVX-2 — Alert Receiver | Implementation Prompt

## Role and objective

Act as a pragmatic senior Go/DevOps engineer. Build a small, working HTTP service for the 1GLOBAL DEVX-2 technical exercise. It receives Prometheus Alertmanager webhook notifications and helps an on-call engineer understand which alerts are currently firing.

Implement the solution in the current repository, not just a design or pseudocode. Inspect the existing files and Git status first; preserve unrelated work. If the original exercise PDF is available, treat it as the source of truth.

The assignment is designed for approximately one hour, with a maximum of two hours. Prioritize a complete, readable solution over extra features. Make reasonable assumptions and document them. Do not spend time on unnecessary abstractions or infrastructure.

## Mandatory acceptance criteria

- The implementation is written in Go and tracked in Git.
- Accept Alertmanager webhook payloads via HTTP POST.
- Display every currently firing alert with its name, severity, start time and affected-resource labels.
- Support filtering active alerts by severity.
- Stop displaying an alert when a resolved notification for that alert arrives.
- Show a summary containing the count of firing alerts per severity and the longest-firing alert.
- Provide example webhook payloads and commands to try the service without a real Alertmanager.
- Invalid payloads return an appropriate HTTP error status and a useful diagnostic message, without changing any stored alerts.
- Provide a short English README (one page at most) covering running the service, main implementation steps, assumptions and decisions, AI usage, and future improvements ordered by value.
- Prepare an archive of the Git repository **including the .git directory**.

## Technical approach

Prefer the Go standard library: `net/http`, `encoding/json`, `html/template`, `sync`, `time`, `log/slog`, `testing` and `net/http/httptest`. Avoid external dependencies unless there is a clear reason. Use an installed supported Go toolchain and declare the appropriate Go version in go.mod.

Reference: https://prometheus.io/docs/alerting/latest/configuration/#webhook_config

### HTTP interface

| Method | Route | Behavior |
|---|---|---|
| POST | /webhook | Validate and process an Alertmanager webhook |
| GET | /api/alerts | List current firing alerts |
| GET | /api/alerts?severity=critical | List firing alerts matching an exact severity |
| GET | /api/summary | Return total, counts by severity and the longest-firing alert |
| GET | / | Minimal on-call dashboard |
| GET | /healthz | Return a simple health check |

Use port 8080 by default; optionally allow an environment-variable override. Set reasonable HTTP server timeouts, including header read timeouts. Reject unsupported methods with HTTP 405. Return JSON for API responses, helpful JSON error messages for webhook errors, and explicit content types.

Do not add external authentication or TLS infrastructure for this exercise. Document that the webhook is intended for trusted/internal use and would need protection before public exposure.

### Alertmanager payload and validation

Support standard version 4 Alertmanager webhook envelopes. Relevant fields:

- Envelope: `version`, `status`, `alerts`; allow other standard and unknown metadata fields.
- Per alert: `status`, `labels`, `startsAt`, `endsAt`, `fingerprint`; annotations and other fields may be accepted but need not be stored.
- Use `labels.alertname` for the alert's name and `labels.severity` for severity. Treat missing or blank severity as `unknown`; do not restrict severity to a fixed enum.
- Preserve all labels for display. Parse timestamps using Go's time types and reject invalid or missing start times.
- Require a non-empty fingerprint, a non-empty alert name and a valid per-alert status (`firing` or `resolved`).
- Require webhook version `4`, a valid envelope status and a non-empty alerts array. Document that these checks are deliberate assumptions for the supported payload format.

Bound the request body size (e.g. 1 MiB) and return HTTP 413 when exceeded. Reject malformed JSON, incorrectly typed fields, trailing JSON values, unsupported versions and invalid required fields with HTTP 400. Include the failing field or alert index in the error message when possible. Accept unknown fields for compatibility; do not blindly use DisallowUnknownFields.

**Atomic validation:** decode and validate the entire request before mutating storage. If any alert in a batch is invalid, reject the complete request and leave all previously stored data unchanged.

### State and alert lifecycle

Use an in-memory map keyed by Alertmanager fingerprint, protected by sync.RWMutex.

- For each `firing` alert, insert or update its record.
- For each `resolved` alert, remove the corresponding record.
- Follow the status of each individual alert, not merely the envelope status.
- Repeated firing notifications for the same fingerprint must not create duplicates; resolving an unknown fingerprint is a no-op.
- Never clear the store or remove an alert merely because it was absent from a notification. Notifications may cover different groups or truncated batches.
- Use a single lock for each validated batch so readers cannot observe partial updates.
- Return a consistent snapshot for reads; do not expose mutable store internals. Compute summary data and sorting from that snapshot.
- Sort alerts deterministically by startsAt (oldest first), breaking ties by fingerprint.
- Calculate the longest-firing alert using the earliest startsAt. Return null if there are no firing alerts; return empty arrays/maps rather than ambiguous null collections.
- Document the limits of arrival-order processing (late/out-of-order notifications), in-memory state loss after a restart, and the assumption of a single logical Alertmanager source sending resolved notifications (`send_resolved: true`) without truncation. No automatic expiry based on endsAt.

### Dashboard

Use Go html/template and embedded HTML/CSS or another equally small standard-library approach. No React, SPA build pipeline, CDN dependencies or large front-end framework.

The page should contain:
- Total active alerts and a count for each observed severity.
- The oldest active alert, including its name, severity and start time.
- A severity filter with an All option; support arbitrary observed severity values.
- A table showing alert name, severity, start time (UTC), elapsed duration and all labels.
- A meaningful empty state.
- Clear visual distinction between critical, warning, info and other severities.

The summary should describe all active alerts even when the table is filtered. Use HTML escaping for alert content. Keep the UI readable and responsive. A manual refresh or simple periodic refresh is sufficient; do not add WebSockets.

## Suggested repository layout

Keep the implementation small; adapt this layout when appropriate.

```text
alert-receiver/
├── .git/
├── .gitignore
├── go.mod
├── main.go
├── models.go
├── store.go
├── handlers.go
├── store_test.go
├── handlers_test.go
├── templates/
│   └── index.html
├── examples/
│   ├── firing.json
│   ├── resolved.json
│   └── invalid.json
├── README.md
└── DEVX-2_IMPLEMENTATION_PROMPT.md
```

Include the actual AI instruction file in the repository as required by the exercise. If this prompt is used as AGENTS.md or an equivalent instruction file, retain it under that name as well (avoid unnecessary duplicate files).

## Automated tests

Prioritize behavioral coverage with the Go standard library and httptest. Test:

1. Valid firing webhook stores one or multiple alerts.
2. Resolving an alert removes it and updates the summary.
3. Repeated notifications do not create duplicate entries.
4. Alerts with the same alertname but different fingerprints remain distinct.
5. A mixed firing/resolved batch processes individual statuses, even when the envelope status is firing.
6. Missing or malformed required fields and invalid JSON return HTTP 400.
7. A batch with a valid first alert and invalid second alert leaves the entire existing store unchanged.
8. Oversized requests return HTTP 413 without changing state.
9. Filtering by severity, including an unknown severity and no matches, is correct.
10. Summary counts, oldest alert and deterministic tie-breaking are correct.
11. Empty store, resolving unknown fingerprints and repeated resolved notifications work safely.
12. Concurrent reads and writes are race-free; the dashboard renders and escapes untrusted labels.

Use deterministic timestamps and no unnecessary sleeps. Run:

```bash
gofmt -w *.go
go vet ./...
go test -race ./...
go test -cover ./...
go build ./...
```

Fix failures. Do not claim a command passed unless it actually ran successfully. If an environment limitation prevents a check, report the exact limitation.

## Manual demonstration

Provide realistic version 4 Alertmanager JSON examples with stable matching fingerprints and multiple severities. The resolved example should remove one existing firing alert, leaving others intact. The invalid example should contain a mixed-validity batch so atomic validation can be demonstrated.

Ensure the following works after starting the application with `go run .`:

```bash
curl -i -H 'Content-Type: application/json' --data-binary @examples/firing.json http://localhost:8080/webhook
curl -s http://localhost:8080/api/alerts
curl -s 'http://localhost:8080/api/alerts?severity=critical'
curl -s http://localhost:8080/api/summary
curl -i -H 'Content-Type: application/json' --data-binary @examples/invalid.json http://localhost:8080/webhook
curl -i -H 'Content-Type: application/json' --data-binary @examples/resolved.json http://localhost:8080/webhook
curl -s http://localhost:8080/api/summary
curl -i http://localhost:8080/healthz
```

Open http://localhost:8080/ to view the dashboard. Verify the invalid request did not change the stored alerts. Verify the resolved alert disappeared and the summary changed. If possible, perform this smoke test yourself and clean up the server process afterward.

## Optional enhancements (only after the mandatory work passes)

- A minimal multi-stage Dockerfile with a non-root runtime user; use a compatible Go base image.
- A short Makefile with run, test and build targets.
- Graceful shutdown and concise structured request/error logging.

Validate optional enhancements that are actually included. If Docker is unavailable, state that it was not tested. Do not add Kubernetes, Helm, Terraform, a database, Redis, message queues, external observability infrastructure or elaborate service layers.

## README and submission

Write a concise English README, approximately one page maximum. Include:
- Prerequisites, start command, dashboard URL, test command and a short demo sequence.
- Main implementation steps and key design decisions.
- Assumptions and limitations, including what happens on restart.
- Honest AI usage: which tool was used, what it generated or assisted with, what was changed or rejected, and actual verification performed. Do not invent human review; indicate anything the candidate must personally verify before submission.
- Future improvements in value order, such as durable/reconciled state, out-of-order event handling, and security/operational hardening.

Use Git normally: inspect existing history, initialize if necessary, ignore generated binaries and secrets, and make a small number of truthful, meaningful commits. Do not fabricate author identity or commit history; if local Git identity is unavailable, report it and ask the candidate to configure it. Never overwrite unrelated changes or publish/push the repository.

Create a .tar.gz archive outside the repository containing the project directory and its .git directory (not `git archive`). Exclude temporary binaries and unrelated scratch artifacts. Confirm the archive includes .git/HEAD and the committed source, README, test fixtures and prompt/instruction file.

## Definition of done

Deliver a working implementation, readable source, tests, sample payloads, a short README, genuine Git history and a verified repository archive. In your final response, report:
- What was implemented and how to start it.
- Test/build/smoke-check results actually obtained.
- The archive path and Git status.
- Assumptions, limitations and anything still requiring the candidate's review.

Optimize for correctness, clarity and completion. Stop once the assignment is satisfied.
