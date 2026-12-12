// Package model contains request-local normalized measurements, independent of HTTP and Prometheus.
package model

import "time"

type Sample struct {
	Name   string
	Value  float64
	Labels []string
}

type Result struct {
	Collector     string
	Samples       []Sample
	LegacySamples []Sample
	Duration      time.Duration
	Err           error
	Truncated     bool
	LastSuccess   time.Time
}

type Snapshot struct{ Results []Result }
