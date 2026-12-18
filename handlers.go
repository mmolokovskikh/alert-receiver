package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"
)

// Alertmanager sends a whole group in one request and drops it on a 4xx, so the
// limit has to fit a large incident.
const maxBodyBytes = 10 << 20 // 10 MiB

//go:embed templates/index.html
var indexHTML string

var indexTemplate = template.Must(template.New("index").Parse(indexHTML))

type server struct {
	store *Store
	now   func() time.Time
}

func newHandler(store *Store, now func() time.Time) http.Handler {
	s := &server{store: store, now: now}
	mux := http.NewServeMux()
	handle(mux, http.MethodPost, "/webhook", s.webhook)
	handle(mux, http.MethodGet, "/api/alerts", s.alerts)
	handle(mux, http.MethodGet, "/api/summary", s.summary)
	handle(mux, http.MethodGet, "/healthz", s.health)
	handle(mux, http.MethodGet, "/{$}", s.dashboard)
	return mux
}

// handle restricts a route to one method (GET also allows HEAD) and answers
// anything else with a JSON 405.
func handle(mux *http.ServeMux, method, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method && !(method == http.MethodGet && r.Method == http.MethodHead) {
			w.Header().Set("Allow", method)
			writeError(w, http.StatusMethodNotAllowed, "method not allowed, use "+method)
			return
		}
		h(w, r)
	})
}

func (s *server) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			reject(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("request body exceeds %d bytes", tooLarge.Limit))
			return
		}
		reject(w, http.StatusBadRequest, "cannot read request body: "+err.Error())
		return
	}
	n, err := parseNotification(body)
	if err != nil {
		reject(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.Apply(n.Changes)
	slog.Info("webhook accepted", "alerts", len(n.Changes))
	if n.Truncated > 0 {
		slog.Warn("notification was truncated by Alertmanager", "truncatedAlerts", n.Truncated)
	}
	writeJSON(w, http.StatusOK, map[string]int{"processed": len(n.Changes)})
}

func (s *server) alerts(w http.ResponseWriter, r *http.Request) {
	severity := r.URL.Query().Get("severity")
	noStore(w)
	writeJSON(w, http.StatusOK, filterBySeverity(s.store.Snapshot(), severity))
}

func (s *server) summary(w http.ResponseWriter, _ *http.Request) {
	noStore(w)
	writeJSON(w, http.StatusOK, summarize(s.store.Snapshot()))
}

func (s *server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type severityCount struct {
	Name, Class string
	Count       int
}

type row struct {
	Alert
	Class, Since, Elapsed string
}

type page struct {
	Total    int
	Counts   []severityCount
	Oldest   *row
	Selected string
	Rows     []row
}

func (s *server) dashboard(w http.ResponseWriter, r *http.Request) {
	all := s.store.Snapshot() // one snapshot, so summary and table agree
	sum := summarize(all)
	now := s.now()

	toRow := func(a Alert) row {
		return row{
			Alert:   a,
			Class:   severityClass(a.Severity),
			Since:   a.StartsAt.Format("2006-01-02 15:04:05 UTC"),
			Elapsed: formatElapsed(now.Sub(a.StartsAt)),
		}
	}

	p := page{Total: sum.Total, Selected: r.URL.Query().Get("severity")}
	names := slices.SortedFunc(maps.Keys(sum.BySeverity), func(a, b string) int {
		return cmp.Or(cmp.Compare(severityRank(a), severityRank(b)), cmp.Compare(a, b))
	})
	for _, name := range names {
		p.Counts = append(p.Counts, severityCount{name, severityClass(name), sum.BySeverity[name]})
	}
	if sum.LongestFiring != nil {
		oldest := toRow(*sum.LongestFiring)
		p.Oldest = &oldest
	}
	for _, a := range filterBySeverity(all, p.Selected) {
		p.Rows = append(p.Rows, toRow(a))
	}

	var buf bytes.Buffer
	if err := indexTemplate.Execute(&buf, p); err != nil {
		slog.Error("render dashboard", "error", err)
		writeError(w, http.StatusInternalServerError, "cannot render dashboard")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	noStore(w)
	_, _ = w.Write(buf.Bytes())
}

// noStore keeps browsers and proxies from showing a stale list of alerts.
func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
}

func severityRank(severity string) int {
	switch severity {
	case "critical":
		return 0
	case "warning":
		return 1
	case "info":
		return 2
	}
	return 3
}

// severityClass maps arbitrary severities onto a fixed set of CSS classes.
func severityClass(severity string) string {
	return [...]string{"critical", "warning", "info", "other"}[severityRank(severity)]
}

func formatElapsed(d time.Duration) string {
	d = max(d, 0) // clock skew can put startsAt slightly in the future
	days, hours, minutes := int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm", minutes)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

func reject(w http.ResponseWriter, status int, message string) {
	slog.Warn("webhook rejected", "status", status, "error", message)
	writeError(w, status, message)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write response", "error", err)
	}
}
