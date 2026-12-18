package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	statusFiring   = "firing"
	statusResolved = "resolved"
	unknown        = "unknown"
)

// Alert is a firing alert as stored and returned by the API.
type Alert struct {
	Fingerprint string            `json:"fingerprint"`
	Name        string            `json:"name"`
	Severity    string            `json:"severity"`
	StartsAt    time.Time         `json:"startsAt"`
	Labels      map[string]string `json:"labels"`
}

// Change is one validated per-alert notification.
type Change struct {
	Status string
	Alert  Alert
}

// Notification is a validated webhook request.
type Notification struct {
	Changes   []Change
	Truncated int // alerts Alertmanager dropped because of max_alerts
}

type envelope struct {
	Version         string            `json:"version"`
	Status          string            `json:"status"`
	TruncatedAlerts int               `json:"truncatedAlerts"`
	Alerts          []json.RawMessage `json:"alerts"` // decoded one by one to report the index
}

type wireAlert struct {
	Status      string             `json:"status"`
	Labels      map[string]*string `json:"labels"` // pointers detect null values
	StartsAt    string             `json:"startsAt"`
	EndsAt      string             `json:"endsAt"`
	Fingerprint string             `json:"fingerprint"`
}

// parseNotification decodes and validates a whole request body. It returns
// either every change or an error, so a bad batch is never partially applied.
func parseNotification(body []byte) (Notification, error) {
	var env envelope
	// Unmarshal also rejects data following the first JSON value.
	if err := json.Unmarshal(body, &env); err != nil {
		return Notification{}, describeJSONError("", err)
	}
	if env.Version != "4" {
		return Notification{}, fmt.Errorf("version: must be %q, got %q", "4", env.Version)
	}
	if !validStatus(env.Status) {
		return Notification{}, fmt.Errorf(`status: must be "firing" or "resolved", got %q`, env.Status)
	}
	if env.TruncatedAlerts < 0 {
		return Notification{}, fmt.Errorf("truncatedAlerts: must not be negative, got %d", env.TruncatedAlerts)
	}
	if len(env.Alerts) == 0 {
		return Notification{}, errors.New("alerts: must be a non-empty array")
	}

	n := Notification{Changes: make([]Change, 0, len(env.Alerts)), Truncated: env.TruncatedAlerts}
	for i, raw := range env.Alerts {
		change, err := parseAlert(fmt.Sprintf("alerts[%d]", i), raw)
		if err != nil {
			return Notification{}, err
		}
		n.Changes = append(n.Changes, change)
	}
	return n, nil
}

func parseAlert(path string, raw json.RawMessage) (Change, error) {
	var w wireAlert
	if err := json.Unmarshal(raw, &w); err != nil {
		return Change{}, describeJSONError(path, err)
	}
	if !validStatus(w.Status) {
		return Change{}, fmt.Errorf(`%s.status: must be "firing" or "resolved", got %q`, path, w.Status)
	}
	if strings.TrimSpace(w.Fingerprint) == "" {
		return Change{}, fmt.Errorf("%s.fingerprint: is required", path)
	}

	// Alertmanager never sends an alert without labels: its label sets have at
	// least one pair. Which labels are present is not restricted.
	if len(w.Labels) == 0 {
		return Change{}, fmt.Errorf("%s.labels: must be a non-empty object of strings", path)
	}
	labels := make(map[string]string, len(w.Labels))
	for key, value := range w.Labels {
		if value == nil {
			return Change{}, fmt.Errorf("%s.labels.%s: must be a string, got null", path, key)
		}
		labels[key] = *value
	}
	startsAt, err := time.Parse(time.RFC3339, w.StartsAt)
	if err != nil || startsAt.IsZero() {
		return Change{}, fmt.Errorf("%s.startsAt: must be a non-zero RFC 3339 timestamp, got %q", path, w.StartsAt)
	}
	if w.EndsAt != "" {
		if _, err := time.Parse(time.RFC3339, w.EndsAt); err != nil {
			return Change{}, fmt.Errorf("%s.endsAt: must be an RFC 3339 timestamp, got %q", path, w.EndsAt)
		}
	}

	return Change{
		Status: w.Status,
		Alert: Alert{
			Fingerprint: w.Fingerprint,
			Name:        orUnknown(labels["alertname"]),
			Severity:    orUnknown(labels["severity"]),
			StartsAt:    startsAt.UTC(),
			Labels:      labels,
		},
	}, nil
}

// orUnknown names a missing label. Alertmanager allows alerts without alertname
// or severity, and rejecting one would block its whole group.
func orUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return unknown
	}
	return value
}

func validStatus(s string) bool { return s == statusFiring || s == statusResolved }

// describeJSONError turns decoder errors into messages that name the field.
func describeJSONError(path string, err error) error {
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		field := strings.Trim(path+"."+typeErr.Field, ".")
		if field == "" {
			field = "request body"
		}
		return fmt.Errorf("%s: unexpected JSON %s", field, typeErr.Value)
	}
	return fmt.Errorf("invalid JSON: %w", err)
}
