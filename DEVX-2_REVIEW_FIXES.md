# DEVX-2 — Final review fixes

Act as a pragmatic senior Go/DevOps engineer. Apply the following targeted review fixes to the existing DEVX-2 Alert Receiver repository. The original implementation is already substantially complete. Do not rewrite it, change its architecture, or introduce new dependencies. Keep the overall scope consistent with the original 1GLOBAL exercise (approximately one hour, maximum two hours).

Inspect the repository, original exercise instructions, current Git status and existing tests before editing. If a fix has already been applied, verify it instead of duplicating it. Preserve unrelated work and keep this review instruction file in the submission repository for AI-use transparency.

## 1. Fix demo script error handling (required)

File: `scripts/test-alerts.sh`.

The existing `invalid` action treats any non-200 response as success. Review reproduced the false-positive behavior using a mock curl returning HTTP 404, HTTP 500, and a connection error.

- Refactor the send helper to take an expected HTTP status code.
- For fire and resolve, require HTTP 200.
- For invalid, require exactly HTTP 400.
- Explicitly handle curl's nonzero exit status, including connection failures and timeouts. Do not rely solely on Bash `set -e`, especially inside conditional function calls.
- Preserve the response body and actual HTTP status in diagnostic output; return a nonzero script exit code for unexpected status or transport failure.
- Preserve the existing URL override and optional alert-name argument.

Verify the script with a mock curl or local HTTP server: the invalid action must exit 0 only for HTTP 400, and nonzero for HTTP 200, 404, 500, and connection failures. Verify fire/resolve succeed on HTTP 200 and fail otherwise. Run `bash -n scripts/test-alerts.sh`.

## 2. Harden webhook label validation (required)

File: `models.go`; add regression tests in `handlers_test.go`.

The current parser accepts missing, null, and empty labels. For this service, require a non-empty JSON object of string labels, after checking compatibility with the actual Alertmanager webhook contract. Document this as a deliberate service validation decision; if evidence shows a valid real Alertmanager notification would be rejected, retain compatibility and explain the alternative.

- Reject missing labels, null labels, empty objects, non-object labels and null or non-string label values according to the supported contract.
- Return HTTP 400 with a diagnostic containing the alert index and labels field.
- Do NOT reintroduce a requirement for specific alertname or severity labels; retain the existing fallback to unknown when either is missing or blank, and retain every supplied valid label.
- Preserve the 10 MiB body limit, unknown-field compatibility, fingerprint identity and per-alert status handling.
- Validate the entire batch before applying any changes to the store.
- Add regression cases for each new validation rule and verify that a rejected mixed-validity request leaves all previous state unchanged.

## 3. Validate truncatedAlerts (required)

File: `models.go`.

- Reject a negative truncatedAlerts count with HTTP 400 and a clear field-specific error.
- Keep the existing behavior for zero, omitted, and positive counts.
- Continue logging positive truncation without deleting alerts absent from the incoming group.
- Test negative counts and a valid truncated webhook that does not remove previously stored unrelated alerts.

## 4. Prevent stale API responses (small improvement)

File: `handlers.go`.

Set `Cache-Control: no-store` on successful GET responses from /api/alerts and /api/summary, including severity-filtered reads. Retain the dashboard's existing no-store behavior. Test the headers.

## 5. Verify version consistency and tests

Review go.mod, Dockerfile and README. The reviewed versions were Go 1.26 in go.mod and Go 1.27 in Dockerfile. This is not necessarily a failure; align the build image to the declared Go version if a compatible verified image is available. If retaining a newer build toolchain, briefly document why. Do not raise the minimum supported Go version unnecessarily, invent image tags, or add build dependencies.

Add only valuable missing regression tests:
- Update of an existing fingerprint with a repeated firing notification.
- Positive truncated notification preserving unrelated alerts.
- Concurrent HTTP reads and writes if not already covered sufficiently by the existing store race test.

Keep the existing small repository layout, embedded dashboard, map + RWMutex, atomic validation, deterministic sorting, graceful shutdown, non-root scratch container and all existing endpoints.

## 6. Update README and AI disclosure

Keep README in English and within the exercise's one-page notes limit.

- Describe the new validation rules and the expected demo behavior.
- Accurately distinguish ChatGPT's contribution (exercise analysis, initial implementation prompt, static code review, mock-curl finding, and review-fix prompt) from Claude Code's actual implementation and verification work.
- Preserve the candidate's existing documented decisions and changes, unless the code contradicts them.
- Report only checks actually performed and human review actually confirmed; never invent independent candidate verification or successful test results.
- Keep current limitations and ordered future improvements concise. Do not implement persistence, event reconciliation, authentication, TLS, Kubernetes, Terraform, Grafana or CI/CD as part of this fix.

## 7. Final verification and delivery

Run these commands using the real Go toolchain:

```bash
go version
gofmt -w *.go
go vet ./...
go test -race -count=1 -v ./...
go test -cover ./...
go build ./...
bash -n scripts/test-alerts.sh
git diff --check
```

If Docker is available, build and run the actual image, then verify the health check, dashboard and the full demo sequence: fire -> inspect alerts and summary -> invalid (exact HTTP 400, unchanged state) -> resolve -> inspect updated alerts and summary. Verify severity filtering and oldest firing alert. Clean up any temporary process, container and binary after verification. If the necessary tooling is missing, report exactly what could not be run.

Review the final diff. Avoid unrelated formatting changes or a broad refactor. Use one meaningful Git commit for the review fixes, preserving existing history and author configuration. Do not push. Confirm a clean working tree and create a fresh submission archive outside the repository including the .git directory, committed source, tests, examples, README, and instruction files. Check the archive's integrity and the presence of .git/HEAD. Do not use git archive.

## Final report

Provide a short summary of each fix, actual test/build/smoke-check results (including coverage if measured), any remaining assumptions or unverified checks, the Git commit and submission archive location. Stop once these fixes are complete; the goal is a small, reliable submission, not a production platform.
