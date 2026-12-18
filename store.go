package main

import (
	"cmp"
	"maps"
	"slices"
	"sync"
)

// Store holds the currently firing alerts in memory, keyed by fingerprint.
type Store struct {
	mu     sync.RWMutex
	alerts map[string]Alert
}

func NewStore() *Store {
	return &Store{alerts: make(map[string]Alert)}
}

// Apply applies a validated batch under one lock, in arrival order.
func (s *Store) Apply(changes []Change) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range changes {
		if c.Status == statusResolved {
			delete(s.alerts, c.Alert.Fingerprint)
			continue
		}
		a := c.Alert
		a.Labels = maps.Clone(a.Labels)
		s.alerts[a.Fingerprint] = a
	}
}

// Snapshot returns a copy of the firing alerts, oldest first.
func (s *Store) Snapshot() []Alert {
	s.mu.RLock()
	out := make([]Alert, 0, len(s.alerts))
	for _, a := range s.alerts {
		a.Labels = maps.Clone(a.Labels)
		out = append(out, a)
	}
	s.mu.RUnlock()

	slices.SortFunc(out, func(a, b Alert) int {
		return cmp.Or(a.StartsAt.Compare(b.StartsAt), cmp.Compare(a.Fingerprint, b.Fingerprint))
	})
	return out
}

// Summary describes all firing alerts.
type Summary struct {
	Total         int            `json:"total"`
	BySeverity    map[string]int `json:"bySeverity"`
	LongestFiring *Alert         `json:"longestFiring"`
}

// summarize expects alerts in Snapshot order.
func summarize(alerts []Alert) Summary {
	s := Summary{Total: len(alerts), BySeverity: map[string]int{}}
	for _, a := range alerts {
		s.BySeverity[a.Severity]++
	}
	if len(alerts) > 0 {
		oldest := alerts[0]
		s.LongestFiring = &oldest
	}
	return s
}

// filterBySeverity returns the alerts with exactly this severity; "" means all.
func filterBySeverity(alerts []Alert, severity string) []Alert {
	if severity == "" {
		return alerts
	}
	out := []Alert{}
	for _, a := range alerts {
		if a.Severity == severity {
			out = append(out, a)
		}
	}
	return out
}
