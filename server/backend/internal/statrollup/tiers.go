// Package statrollup computes and serves Roadmap.md's B9 multi-tier
// cascading rollup: raw device-stats roll up into 5-minute buckets, which
// roll up into hourly buckets, which roll up into daily buckets - each
// tier fed by the tier directly below it, never raw data more than once
// removed. This is what a "graph over time" (as opposed to a live
// snapshot) is built on, kept entirely inside the existing SQL DB (no
// external time-series store) so the whole stack stays one binary.
package statrollup

import "time"

// Tier is one level of the cascade. Source is the immediately-finer tier's
// Granularity that feeds it - "" for the finest tier, which reads raw
// internal/db stats rows directly instead of another rollup tier.
type Tier struct {
	Granularity string
	Duration    time.Duration
	Source      string
}

// Tiers is the fixed cascade, finest first. Never more than one tier away
// from its own source: 1h reads 5m rollups (not raw stats again), 1d reads
// 1h rollups (not 5m or raw).
var Tiers = []Tier{
	{Granularity: "5m", Duration: 5 * time.Minute, Source: ""},
	{Granularity: "1h", Duration: time.Hour, Source: "5m"},
	{Granularity: "1d", Duration: 24 * time.Hour, Source: "1h"},
}

// TierIndex returns the index into Tiers for the given granularity, or -1
// if it isn't one of the three valid values - callers (the timeseries
// handler) use this to validate a caller-supplied `?granularity=`.
func TierIndex(granularity string) int {
	for i, t := range Tiers {
		if t.Granularity == granularity {
			return i
		}
	}
	return -1
}
