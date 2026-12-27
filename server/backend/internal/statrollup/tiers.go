// Package statrollup computes Roadmap.md's B9 cascading rollup: raw stats → 5m → 1h → 1d, each
// tier fed by the one below it. This powers a "graph over time", kept in the existing SQL DB
// (no external time-series store) so the stack stays one binary.
package statrollup

import "time"

// Tier is one cascade level. Source is the finer tier's Granularity that feeds it; "" reads raw stats rows.
type Tier struct {
	Granularity string
	Duration    time.Duration
	Source      string
}

// Tiers is the fixed cascade, finest first. Each tier reads the next finer one: 1h reads 5m, 1d reads 1h.
var Tiers = []Tier{
	{Granularity: "5m", Duration: 5 * time.Minute, Source: ""},
	{Granularity: "1h", Duration: time.Hour, Source: "5m"},
	{Granularity: "1d", Duration: 24 * time.Hour, Source: "1h"},
}

// TierIndex returns the index of granularity in Tiers, or -1; used to validate a caller-supplied `?granularity=`.
func TierIndex(granularity string) int {
	for i, t := range Tiers {
		if t.Granularity == granularity {
			return i
		}
	}
	return -1
}
