package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func testHandler() http.Handler {
	return newHandler(NewStore(), func() time.Time { return t0.Add(90 * time.Minute) })
}

func do(h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, target, strings.NewReader(body)))
	return w
}

func get[T any](t *testing.T, h http.Handler, target string) T {
	t.Helper()
	w := do(h, http.MethodGet, target, "")
	var v T
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("GET %s: %d %s", target, w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func post(t *testing.T, h http.Handler, body string) {
	t.Helper()
	if w := do(h, http.MethodPost, "/webhook", body); w.Code != http.StatusOK {
		t.Fatalf("POST /webhook: %d %s", w.Code, w.Body)
	}
}

const validAlert = `{"status":"firing","labels":{"alertname":"CPU","severity":"critical"},"startsAt":"2026-01-02T03:00:00Z","endsAt":"0001-01-01T00:00:00Z","fingerprint":"f1"}`

func payload(alerts ...string) string {
	return `{"version":"4","status":"firing","extra":{"ignored":true},"alerts":[` + strings.Join(alerts, ",") + `]}`
}

// with returns validAlert with one fragment replaced.
func with(old, new string) string {
	if !strings.Contains(validAlert, old) {
		panic("fragment not found: " + old)
	}
	return strings.Replace(validAlert, old, new, 1)
}

func TestFireRepeatDistinctAndResolve(t *testing.T) {
	h := testHandler()
	second := with(`"f1"`, `"f2"`) // same alertname, different fingerprint
	post(t, h, payload(validAlert, second))
	post(t, h, payload(validAlert))
	if got := get[[]Alert](t, h, "/api/alerts"); len(got) != 2 {
		t.Fatalf("got %d alerts, want 2", len(got))
	}

	// Mixed batch under a "firing" envelope: individual statuses win.
	resolved := with(`"status":"firing"`, `"status":"resolved"`)
	third := with(`"f1"`, `"f3"`)
	post(t, h, payload(resolved, third))
	alerts := get[[]Alert](t, h, "/api/alerts")
	if len(alerts) != 2 || alerts[0].Fingerprint != "f2" || alerts[1].Fingerprint != "f3" {
		t.Fatalf("unexpected alerts: %+v", alerts)
	}
	if sum := get[Summary](t, h, "/api/summary"); sum.Total != 2 || sum.BySeverity["critical"] != 2 || sum.LongestFiring.Fingerprint != "f2" {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	post(t, h, payload(resolved))
	post(t, h, payload(resolved))
	if got := get[[]Alert](t, h, "/api/alerts"); len(got) != 2 {
		t.Fatalf("repeated resolve changed state: %+v", got)
	}
}

// Valid for Alertmanager, so it must not block the rest of its group.
func TestAlertWithoutName(t *testing.T) {
	h := testHandler()
	post(t, h, payload(
		validAlert,
		strings.Replace(with(`"alertname":"CPU",`, ``), `"f1"`, `"f2"`, 1),
		strings.Replace(with(`"CPU"`, `" "`), `"f1"`, `"f3"`, 1),
	))
	alerts := get[[]Alert](t, h, "/api/alerts")
	if len(alerts) != 3 || alerts[0].Name != "CPU" || alerts[1].Name != "unknown" || alerts[2].Name != "unknown" {
		t.Fatalf("unexpected alerts: %+v", alerts)
	}
}

func TestRepeatedFiringUpdatesAlert(t *testing.T) {
	h := testHandler()
	post(t, h, payload(validAlert))
	post(t, h, payload(with(`"critical"`, `"warning","pod":"api-1"`)))
	alerts := get[[]Alert](t, h, "/api/alerts")
	if len(alerts) != 1 || alerts[0].Severity != "warning" || alerts[0].Labels["pod"] != "api-1" {
		t.Fatalf("alert not updated: %+v", alerts)
	}
}

func TestTruncatedNotificationKeepsOtherAlerts(t *testing.T) {
	h := testHandler()
	post(t, h, payload(validAlert))
	for i, count := range []string{"0", "7"} {
		next := strings.Replace(with(`"f1"`, `"f1`+count+`"`), `"CPU"`, `"Disk"`, 1)
		post(t, h, strings.Replace(payload(next), `"version"`, `"truncatedAlerts":`+count+`,"version"`, 1))
		if got := get[[]Alert](t, h, "/api/alerts"); len(got) != i+2 {
			t.Fatalf("truncatedAlerts=%s: got %+v", count, got)
		}
	}
}

func TestNoStoreHeader(t *testing.T) {
	h := testHandler()
	for _, target := range []string{"/", "/api/alerts", "/api/alerts?severity=critical", "/api/summary"} {
		if got := do(h, http.MethodGet, target, "").Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control = %q", target, got)
		}
	}
}

// Meaningful under -race.
func TestConcurrentRequests(t *testing.T) {
	h := testHandler()
	resolved := with(`"status":"firing"`, `"status":"resolved"`)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			body := payload(validAlert)
			if i%2 == 1 {
				body = payload(resolved)
			}
			if w := do(h, http.MethodPost, "/webhook", body); w.Code != http.StatusOK {
				t.Errorf("POST: %d %s", w.Code, w.Body)
			}
		})
		wg.Go(func() {
			for _, target := range []string{"/", "/api/alerts", "/api/summary"} {
				if w := do(h, http.MethodGet, target, ""); w.Code != http.StatusOK {
					t.Errorf("GET %s: %d", target, w.Code)
				}
			}
		})
	}
	wg.Wait()
}

func TestSeverityFilter(t *testing.T) {
	h := testHandler()
	post(t, h, payload(
		validAlert,
		strings.Replace(with(`,"severity":"critical"`, ``), `"f1"`, `"f2"`, 1),
		strings.Replace(with(`"critical"`, `"  "`), `"f1"`, `"f3"`, 1),
	))
	for query, want := range map[string]int{"": 3, "?severity=": 3, "?severity=critical": 1, "?severity=unknown": 2, "?severity=Critical": 0} {
		got := get[[]Alert](t, h, "/api/alerts"+query)
		if got == nil || len(got) != want {
			t.Errorf("%q: got %v, want %d alerts", query, got, want)
		}
	}
}

func TestEmptyJSON(t *testing.T) {
	h := testHandler()
	for target, want := range map[string]string{
		"/api/alerts":  `[]`,
		"/api/summary": `{"total":0,"bySeverity":{},"longestFiring":null}`,
		"/healthz":     `{"status":"ok"}`,
	} {
		if got := strings.TrimSpace(do(h, http.MethodGet, target, "").Body.String()); got != want {
			t.Errorf("%s = %s, want %s", target, got, want)
		}
	}
}

func TestRejectedRequestsLeaveStateUnchanged(t *testing.T) {
	h := testHandler()
	post(t, h, payload(validAlert))
	before := do(h, http.MethodGet, "/api/alerts", "").Body.String()

	other := with(`"f1"`, `"new"`)
	resolveExisting := with(`"status":"firing"`, `"status":"resolved"`)
	// A batch that would change the store, followed by one broken alert.
	batchWith := func(old, new string) string {
		return payload(resolveExisting, other, strings.Replace(with(old, new), `"f1"`, `"bad"`, 1))
	}
	tests := []struct {
		name, body string
		code       int
		message    string
	}{
		{"empty body", ``, 400, "invalid JSON"},
		{"malformed", `{"version":`, 400, "invalid JSON"},
		{"trailing value", payload(other) + `{}`, 400, "invalid JSON"},
		{"top-level array", `[]`, 400, "request body"},
		{"null", `null`, 400, "version"},
		{"version", strings.Replace(payload(other), `"4"`, `"3"`, 1), 400, "version"},
		{"version type", strings.Replace(payload(other), `"4"`, `4`, 1), 400, "version"},
		{"envelope status", strings.Replace(payload(other), `"firing"`, `"x"`, 1), 400, "status"},
		{"no alerts", payload(), 400, "alerts"},
		{"alerts type", `{"version":"4","status":"firing","alerts":{}}`, 400, "alerts"},
		{"null alert", payload(other, `null`), 400, "alerts[1].status"},
		{"alert status", payload(with(`"firing"`, `"pending"`)), 400, "alerts[0].status"},
		{"fingerprint", payload(with(`"f1"`, `""`)), 400, "alerts[0].fingerprint"},
		{"labels type", payload(with(`{"alertname":"CPU","severity":"critical"}`, `[]`)), 400, "alerts[0].labels"},
		{"label value type", payload(with(`"critical"`, `5`)), 400, "alerts[0].labels"},
		{"null label", payload(with(`"critical"`, `null`)), 400, "alerts[0].labels.severity"},
		{"missing startsAt", payload(with(`"startsAt":"2026-01-02T03:00:00Z",`, ``)), 400, "alerts[0].startsAt"},
		{"zero startsAt", payload(with(`2026-01-02T03:00:00Z`, `0001-01-01T00:00:00Z`)), 400, "alerts[0].startsAt"},
		{"bad startsAt", payload(with(`2026-01-02T03:00:00Z`, `yesterday`)), 400, "alerts[0].startsAt"},
		{"bad endsAt", payload(with(`0001-01-01T00:00:00Z`, `later`)), 400, "alerts[0].endsAt"},
		{"second alert invalid", payload(resolveExisting, other, with(`"f1"`, `""`)), 400, "alerts[2].fingerprint"},
		{"missing labels", batchWith(`"labels":{"alertname":"CPU","severity":"critical"},`, ``), 400, "alerts[2].labels:"},
		{"null labels", batchWith(`{"alertname":"CPU","severity":"critical"}`, `null`), 400, "alerts[2].labels:"},
		{"empty labels", batchWith(`{"alertname":"CPU","severity":"critical"}`, `{}`), 400, "alerts[2].labels:"},
		{"string labels", batchWith(`{"alertname":"CPU","severity":"critical"}`, `"CPU"`), 400, "alerts[2].labels"},
		{"object label value", batchWith(`"critical"`, `{}`), 400, "alerts[2].labels"},
		{"bool label value", batchWith(`"critical"`, `true`), 400, "alerts[2].labels"},
		{"null alertname", batchWith(`"CPU"`, `null`), 400, "alerts[2].labels.alertname"},
		{"negative truncated", strings.Replace(payload(resolveExisting, other), `"version"`, `"truncatedAlerts":-1,"version"`, 1), 400, "truncatedAlerts"},
		{"truncated type", strings.Replace(payload(resolveExisting, other), `"version"`, `"truncatedAlerts":"1","version"`, 1), 400, "truncatedAlerts"},
		{"too large", payload(other) + strings.Repeat(" ", maxBodyBytes), 413, "exceeds"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(h, http.MethodPost, "/webhook", tt.body)
			var res struct{ Error string }
			if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			if w.Code != tt.code || !strings.Contains(res.Error, tt.message) {
				t.Errorf("got %d %q, want %d containing %q", w.Code, res.Error, tt.code, tt.message)
			}
			if after := do(h, http.MethodGet, "/api/alerts", "").Body.String(); after != before {
				t.Errorf("state changed: %s", after)
			}
		})
	}
}

func TestRouting(t *testing.T) {
	h := testHandler()
	for _, tt := range []struct {
		method, target string
		code           int
	}{
		{"GET", "/webhook", 405},
		{"POST", "/api/alerts", 405},
		{"DELETE", "/api/summary", 405},
		{"POST", "/", 405},
		{"HEAD", "/healthz", 200},
		{"GET", "/nope", 404},
	} {
		if w := do(h, tt.method, tt.target, ""); w.Code != tt.code {
			t.Errorf("%s %s = %d, want %d", tt.method, tt.target, w.Code, tt.code)
		}
	}
}

func TestDashboard(t *testing.T) {
	h := testHandler()
	if body := do(h, "GET", "/", "").Body.String(); !strings.Contains(body, "No alerts are firing") {
		t.Fatal("missing empty state")
	}

	hostile := strings.Replace(with(`"CPU","severity":"critical"`, `"<script>alert(1)</script>","severity":"\"><img src=x>","pod":"<b>"`), `"f1"`, `"f2"`, 1)
	post(t, h, payload(validAlert, hostile))

	w := do(h, "GET", "/?severity=critical", "")
	body := w.Body.String()
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	for _, want := range []string{"Firing alerts: 2", "critical: 1", "1h 30m", "2026-01-02 03:00:00 UTC", "alertname=CPU"} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard lacks %q", want)
		}
	}
	if strings.Contains(body, "pod=") {
		t.Error("filtered table shows an alert of another severity")
	}
	all := do(h, "GET", "/", "").Body.String()
	if strings.Contains(all, "<script>") || strings.Contains(all, "<img") || strings.Contains(all, "<b>") || !strings.Contains(all, "&lt;script&gt;") {
		t.Errorf("labels not escaped:\n%s", all)
	}
}

// The README demo must keep working.
func TestExamples(t *testing.T) {
	h := testHandler()
	send := func(name string, want int) {
		t.Helper()
		body, err := os.ReadFile("examples/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if w := do(h, "POST", "/webhook", string(body)); w.Code != want {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	send("firing.json", 200)
	send("invalid.json", 400)
	if got := get[Summary](t, h, "/api/summary"); got.Total != 4 || got.BySeverity["critical"] != 2 {
		t.Fatalf("after firing and invalid: %+v", got)
	}
	send("resolved.json", 200)
	if got := get[Summary](t, h, "/api/summary"); got.Total != 3 || got.BySeverity["critical"] != 1 {
		t.Fatalf("after resolved: %+v", got)
	}
}
