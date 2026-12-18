#!/usr/bin/env bash
# Sends test alerts to the alert receiver.
#   scripts/test-alerts.sh [fire|resolve|invalid] [alertname]
#   URL=http://host:port overrides the default http://localhost:8080
set -euo pipefail

URL=${URL:-http://localhost:8080}

# name | severity | minutes ago | affected-resource label
ALERTS=(
  "TestInstanceDown|critical|5|instance=worker-07:9100"
  "TestHighErrorRate|critical|30|service=checkout-api"
  "TestDiskAlmostFull|warning|120|instance=db-01:9100"
  "TestCertificateExpiring|info|1500|service=gateway"
  "TestNoSeverity||15|job=backup"
)

usage() {
  echo "usage: $0 [fire|resolve|invalid] [alertname]" >&2
  exit 2
}

# RFC 3339 time N minutes ago; works with both GNU and BSD date.
minutes_ago() {
  local epoch=$(($(date +%s) - $1 * 60))
  date -u -d "@$epoch" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -r "$epoch" +%Y-%m-%dT%H:%M:%SZ
}

# alert_json status name severity minutes label=value
alert_json() {
  printf '{"status":"%s","fingerprint":"%s","startsAt":"%s","labels":{"alertname":"%s","severity":"%s","%s":"%s"}}' \
    "$1" "test-$2" "$(minutes_ago "$4")" "$2" "$3" "${5%%=*}" "${5#*=}"
}

# send expected-http-code status alerts-json
# Fails on a transport error or any other status. Errors are checked explicitly
# because "set -e" is ignored when a function is called in a condition.
send() {
  local expected=$1 response code rc=0
  response=$(curl -sS --max-time 10 -w '\n%{http_code}' -H 'Content-Type: application/json' \
    --data-binary "{\"version\":\"4\",\"status\":\"$2\",\"alerts\":[$3]}" "$URL/webhook") || rc=$?
  code=${response##*$'\n'}
  echo "HTTP $code ${response%$'\n'*}"
  if ((rc != 0)); then
    echo "error: request to $URL/webhook failed (curl exit $rc)" >&2
    return 1
  fi
  if [[ $code != "$expected" ]]; then
    echo "error: expected HTTP $expected, got HTTP $code" >&2
    return 1
  fi
}

action=${1:-fire}
only=${2:-}
(($# <= 2)) || usage

case $action in
  fire | resolve)
    status=firing
    [[ $action == resolve ]] && status=resolved
    batch=()
    for entry in "${ALERTS[@]}"; do
      IFS='|' read -r name severity minutes label <<<"$entry"
      [[ -z $only || $only == "$name" ]] || continue
      batch+=("$(alert_json "$status" "$name" "$severity" "$minutes" "$label")")
    done
    if ((${#batch[@]} == 0)); then
      echo "unknown alert: $only; known: $(printf '%s\n' "${ALERTS[@]}" | cut -d'|' -f1 | tr '\n' ' ')" >&2
      exit 2
    fi
    send 200 "$status" "$(IFS=,; echo "${batch[*]}")" || exit 1
    ;;
  invalid)
    # The second alert has no fingerprint, so the whole batch must be rejected.
    ok=$(alert_json firing TestMustNotAppear critical 1 job=test)
    send 400 firing "$ok,{\"status\":\"firing\"}" || exit 1
    ;;
  *) usage ;;
esac
