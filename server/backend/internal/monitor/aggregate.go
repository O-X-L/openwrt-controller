package monitor

import "encoding/json"

// FieldAcc accumulates one numeric field across multiple values. Sum/Count/Min/Max
// combine correctly no matter how often, or at what level, they're merged (raw
// values into a bucket, one rollup tier into the next, devices' rows at query time)
// - Avg is only ever derived from Sum/Count at the very end, never stored or combined.
type FieldAcc struct {
	Sum   float64 `json:"sum"`
	Count int     `json:"count"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
}

// Avg returns Sum/Count, or 0 for a zero-value (Count == 0) accumulator.
func (a FieldAcc) Avg() float64 {
	if a.Count == 0 {
		return 0
	}
	return a.Sum / float64(a.Count)
}

// AccumulateRawValues parses raw Parse()-produced JSON object strings (a device's
// stored stats.value_json) and accumulates each top-level numeric field across all
// of them. A field absent from a value, or non-numeric (e.g. network-load's nested
// per-interface objects), is skipped for that value - not an error, never a zero.
func AccumulateRawValues(values []string) (map[string]FieldAcc, error) {
	accs := map[string]FieldAcc{}
	for _, v := range values {
		var obj map[string]any
		if err := json.Unmarshal([]byte(v), &obj); err != nil {
			return nil, err
		}
		for k, raw := range obj {
			f, ok := raw.(float64)
			if !ok {
				continue
			}
			a, exists := accs[k]
			if !exists {
				a = FieldAcc{Min: f, Max: f}
			}
			a.Sum += f
			a.Count++
			if f < a.Min {
				a.Min = f
			}
			if f > a.Max {
				a.Max = f
			}
			accs[k] = a
		}
	}
	return accs, nil
}

// CombineFieldAccs merges already-computed accumulator maps - rolling a finer
// rollup tier up into a coarser one, or combining multiple devices' same-bucket
// rows at query time. Correct however often its inputs were already combined
// (sum/count/min/max are associative).
func CombineFieldAccs(maps []map[string]FieldAcc) map[string]FieldAcc {
	result := map[string]FieldAcc{}
	for _, m := range maps {
		for k, a := range m {
			if a.Count == 0 {
				continue
			}
			r, exists := result[k]
			if !exists {
				r = FieldAcc{Min: a.Min, Max: a.Max}
			}
			r.Sum += a.Sum
			r.Count += a.Count
			if a.Min < r.Min {
				r.Min = a.Min
			}
			if a.Max > r.Max {
				r.Max = a.Max
			}
			result[k] = r
		}
	}
	return result
}

// ScaleFieldAcc multiplies an accumulator's values by f > 0 (a unit change:
// sum, min and max scale, the count of samples does not).
func ScaleFieldAcc(a FieldAcc, f float64) FieldAcc {
	return FieldAcc{Sum: a.Sum * f, Count: a.Count, Min: a.Min * f, Max: a.Max * f}
}

// CPULoadFields are cpu-load's load averages; each gets a "_percent" twin from
// WithCPUPercent.
var CPULoadFields = []string{"load1", "load5", "load15"}

// CPUPercentField names the derived field of a load average: "load5_percent".
func CPUPercentField(field string) string { return field + "_percent" }

// WithCPUPercent returns acc (one device's cpu-load accumulators) plus each load
// average as a percentage of that device's capacity - load/cores×100 - under its
// "_percent" name. Load averages only become comparable between devices once
// divided by core counts, so this happens per device, before devices are combined
// into a group aggregate. No core count (<=0): acc comes back unchanged.
//
// The percentage is capped at 100 (fully busy): a load above the core count is
// "overloaded", not ">100%", so nothing downstream (chart/CSV/aggregate) shows
// more. Raw load averages stay untouched, keeping the overload signal.
func WithCPUPercent(acc map[string]FieldAcc, cores int) map[string]FieldAcc {
	if cores <= 0 {
		return acc
	}
	out := make(map[string]FieldAcc, len(acc)+len(CPULoadFields))
	for k, v := range acc {
		out[k] = v
	}
	for _, f := range CPULoadFields {
		if a, ok := acc[f]; ok && a.Count > 0 {
			out[CPUPercentField(f)] = capCPUPercent(ScaleFieldAcc(a, 100/float64(cores)))
		}
	}
	return out
}

// maxCPUPercent is the ceiling for a load percentage.
const maxCPUPercent = 100.0

// capCPUPercent clamps a percentage accumulator at 100: min, max and the
// derived average (sum/count) never exceed "fully busy".
func capCPUPercent(a FieldAcc) FieldAcc {
	if a.Min > maxCPUPercent {
		a.Min = maxCPUPercent
	}
	if a.Max > maxCPUPercent {
		a.Max = maxCPUPercent
	}
	if capSum := float64(a.Count) * maxCPUPercent; a.Sum > capSum {
		a.Sum = capSum
	}
	return a
}

// MarshalFieldAccs serializes an accumulator map for storage as a StatRollup's
// ValueJSON - the write-side counterpart to ParseFieldAccs.
func MarshalFieldAccs(accs map[string]FieldAcc) (string, error) {
	b, err := json.Marshal(accs)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ParseFieldAccs deserializes a StatRollup's ValueJSON back into an accumulator
// map - the read-side counterpart to MarshalFieldAccs, used when a coarser tier or
// a query-time combine reads an already-computed rollup row rather than raw stats.
func ParseFieldAccs(valueJSON string) (map[string]FieldAcc, error) {
	var accs map[string]FieldAcc
	if err := json.Unmarshal([]byte(valueJSON), &accs); err != nil {
		return nil, err
	}
	return accs, nil
}

// FieldAggregate is the API-response shape for one field. Unlike FieldAcc
// (Sum/Count/Min/Max, kept combinable at every internal stage) it is produced
// only once, at the response boundary, with Avg derived from Sum/Count. Sum is
// the field's total across devices (a per-device gauge summed over APs), not
// over every sample in time - see SumAcrossDevices.
type FieldAggregate struct {
	Avg   float64 `json:"avg"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Sum   float64 `json:"sum"`
	Count int     `json:"count"`
}

// ToFieldAggregates converts a map of internal accumulators into the public
// response shape - the one place Avg is ever computed. Sum is copied from
// FieldAcc.Sum, correct only when each sample is one device's single value (the
// aggregate endpoint's live snapshot); the timeseries endpoint uses
// ToFieldAggregatesWithTotal instead.
func ToFieldAggregates(accs map[string]FieldAcc) map[string]FieldAggregate {
	result := make(map[string]FieldAggregate, len(accs))
	for k, a := range accs {
		result[k] = FieldAggregate{Avg: a.Avg(), Min: a.Min, Max: a.Max, Sum: a.Sum, Count: a.Count}
	}
	return result
}

// SumAcrossDevices sums, per field, each device's own average (Σ a.Avg()). For a
// per-device gauge like wifi-clients' client count this is the group total
// (clients across all APs); FieldAcc.Sum is instead the sum over every sample in
// time, not a meaningful "total" for a gauge. Only call while per-device
// accumulators are still separate (before CombineFieldAccs).
func SumAcrossDevices(accs []map[string]FieldAcc) map[string]float64 {
	out := map[string]float64{}
	for _, acc := range accs {
		for k, a := range acc {
			if a.Count == 0 {
				continue
			}
			out[k] += a.Avg()
		}
	}
	return out
}

// ToFieldAggregatesWithTotal is ToFieldAggregates over per-device accumulators,
// with Sum set to the group total across devices (SumAcrossDevices) rather than
// FieldAcc.Sum - the correct "sum" for a per-device gauge once each device has
// contributed more than one sample.
func ToFieldAggregatesWithTotal(accs []map[string]FieldAcc) map[string]FieldAggregate {
	fields := ToFieldAggregates(CombineFieldAccs(accs))
	for k, s := range SumAcrossDevices(accs) {
		if fa, ok := fields[k]; ok {
			fa.Sum = s
			fields[k] = fa
		}
	}
	return fields
}
