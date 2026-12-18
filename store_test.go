package main

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)

func change(status, fingerprint, severity string, offset time.Duration) Change {
	return Change{status, Alert{
		Fingerprint: fingerprint, Name: "Test", Severity: severity, StartsAt: t0.Add(offset),
		Labels: map[string]string{"alertname": "Test"},
	}}
}

func TestEmptyStoreAndUnknownResolve(t *testing.T) {
	s := NewStore()
	for range 2 {
		s.Apply([]Change{change(statusResolved, "missing", "info", 0)})
	}
	sum := summarize(s.Snapshot())
	if sum.Total != 0 || sum.LongestFiring != nil || sum.BySeverity == nil || s.Snapshot() == nil {
		t.Fatalf("unexpected empty state: %+v", sum)
	}
}

func TestSummaryOrderingAndTieBreak(t *testing.T) {
	s := NewStore()
	s.Apply([]Change{
		change(statusFiring, "c", "warning", time.Hour),
		change(statusFiring, "b", "critical", 0),
		change(statusFiring, "a", "critical", 0),
	})
	alerts := s.Snapshot()
	if got := alerts[0].Fingerprint + alerts[1].Fingerprint + alerts[2].Fingerprint; got != "abc" {
		t.Fatalf("order = %q, want abc", got)
	}
	sum := summarize(alerts)
	if sum.Total != 3 || sum.BySeverity["critical"] != 2 || sum.BySeverity["warning"] != 1 || sum.LongestFiring.Fingerprint != "a" {
		t.Fatalf("unexpected summary: %+v", sum)
	}
}

func TestStoreDoesNotShareMaps(t *testing.T) {
	s := NewStore()
	c := change(statusFiring, "a", "info", 0)
	s.Apply([]Change{c})
	c.Alert.Labels["alertname"] = "changed by writer"
	s.Snapshot()[0].Labels["alertname"] = "changed by reader"
	if got := s.Snapshot()[0].Labels["alertname"]; got != "Test" {
		t.Fatalf("store was mutated from outside: %q", got)
	}
}

// Meaningful under -race.
func TestConcurrentAccess(t *testing.T) {
	s := NewStore()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			fp := fmt.Sprint(i % 5)
			s.Apply([]Change{change(statusFiring, fp, "info", 0)})
			s.Apply([]Change{change(statusResolved, fp, "info", 0)})
		}()
		go func() {
			defer wg.Done()
			summarize(s.Snapshot())
		}()
	}
	wg.Wait()
}
