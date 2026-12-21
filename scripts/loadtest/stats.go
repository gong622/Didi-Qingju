package main

import (
	"sort"
	"strings"
	"time"
)

type stat struct {
	Scenario  string           `json:"scenario"`
	Total     int64            `json:"total"`
	Success   int64            `json:"success"`
	Fail      int64            `json:"fail"`
	Status    map[string]int64 `json:"status"`
	Errors    map[string]int64 `json:"errors"`
	RPS       float64          `json:"rps"`
	MinMS     float64          `json:"min_ms"`
	AvgMS     float64          `json:"avg_ms"`
	P50MS     float64          `json:"p50_ms"`
	P90MS     float64          `json:"p90_ms"`
	P95MS     float64          `json:"p95_ms"`
	P99MS     float64          `json:"p99_ms"`
	MaxMS     float64          `json:"max_ms"`
	Latencies []int64          `json:"-"`
}

type report struct {
	Base        string   `json:"base"`
	Scenarios   []string `json:"scenarios"`
	Concurrency int      `json:"concurrency"`
	Duration    string   `json:"duration"`
	StartedAt   string   `json:"started_at"`
	Overall     *stat    `json:"overall"`
	PerScenario []*stat  `json:"per_scenario"`
}

func newStat(name string) *stat {
	return &stat{Scenario: name, Status: map[string]int64{}, Errors: map[string]int64{}}
}

func percentile(sorted []int64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(float64(len(sorted)-1) * p)
	return float64(sorted[i]) / 1000
}

func finalize(s *stat, elapsed time.Duration) {
	sort.Slice(s.Latencies, func(i, j int) bool { return s.Latencies[i] < s.Latencies[j] })
	var sum int64
	for _, v := range s.Latencies {
		sum += v
	}
	if len(s.Latencies) > 0 {
		s.MinMS = float64(s.Latencies[0]) / 1000
		s.AvgMS = float64(sum) / float64(len(s.Latencies)) / 1000
		s.MaxMS = float64(s.Latencies[len(s.Latencies)-1]) / 1000
	}
	s.P50MS = percentile(s.Latencies, 0.50)
	s.P90MS = percentile(s.Latencies, 0.90)
	s.P95MS = percentile(s.Latencies, 0.95)
	s.P99MS = percentile(s.Latencies, 0.99)
	s.RPS = float64(s.Total) / elapsed.Seconds()
}

func errClass(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "context deadline exceeded"), strings.Contains(msg, "Client.Timeout"):
		return "timeout"
	case strings.Contains(msg, "connection refused"), strings.Contains(msg, "connect:"):
		return "connection"
	default:
		return "network"
	}
}
