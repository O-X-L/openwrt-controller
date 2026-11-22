package monitor

import "testing"

func TestAccumulateRawValuesComputesSumCountMinMax(t *testing.T) {
	values := []string{
		`{"load1":0.1,"load5":0.2}`,
		`{"load1":0.3,"load5":0.1}`,
		`{"load1":0.2}`,
	}

	accs, err := AccumulateRawValues(values)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	load1 := accs["load1"]
	if load1.Count != 3 || load1.Min != 0.1 || load1.Max != 0.3 {
		t.Errorf("unexpected load1 acc: %+v", load1)
	}
	if got := load1.Avg(); got < 0.199 || got > 0.201 {
		t.Errorf("expected load1 avg ~0.2, got %v", got)
	}

	load5 := accs["load5"]
	if load5.Count != 2 || load5.Min != 0.1 || load5.Max != 0.2 {
		t.Errorf("unexpected load5 acc (should only count the 2 values that had it): %+v", load5)
	}
}

func TestAccumulateRawValuesSkipsNonNumericAndAbsentFields(t *testing.T) {
	values := []string{
		`{"model":"some-model","load1":0.5}`,
		`{"load1":0.5}`,
	}

	accs, err := AccumulateRawValues(values)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := accs["model"]; ok {
		t.Errorf("expected non-numeric field 'model' to be skipped entirely, got %+v", accs)
	}
	if accs["load1"].Count != 2 {
		t.Errorf("expected load1 count 2, got %+v", accs["load1"])
	}
}

func TestAccumulateRawValuesSkipsNestedObjects(t *testing.T) {
	// network-load's shape: top-level keys are interface names, whose
	// values are themselves objects, not numbers.
	values := []string{`{"eth0":{"rx_bytes":100}}`}

	accs, err := AccumulateRawValues(values)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(accs) != 0 {
		t.Errorf("expected no fields accumulated for a nested-object shape, got %+v", accs)
	}
}

func TestAccumulateRawValuesEmptyInput(t *testing.T) {
	accs, err := AccumulateRawValues(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if accs == nil || len(accs) != 0 {
		t.Errorf("expected an empty, non-nil map, got %+v", accs)
	}
}

func TestCombineFieldAccsMatchesAccumulatingAllValuesDirectly(t *testing.T) {
	allValues := []string{
		`{"load1":0.1}`, `{"load1":0.3}`, `{"load1":0.2}`, `{"load1":0.4}`,
	}
	direct, err := AccumulateRawValues(allValues)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Split into two groups, accumulate each separately, then combine -
	// must produce the exact same result as accumulating everything in one
	// pass. This is the correctness property the whole cascading-rollup
	// design rests on.
	group1, err := AccumulateRawValues(allValues[:2])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	group2, err := AccumulateRawValues(allValues[2:])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	combined := CombineFieldAccs([]map[string]FieldAcc{group1, group2})

	if combined["load1"] != direct["load1"] {
		t.Errorf("expected combining sub-groups to match direct accumulation, got combined=%+v direct=%+v", combined["load1"], direct["load1"])
	}
}

func TestCombineFieldAccsSkipsZeroCountEntries(t *testing.T) {
	combined := CombineFieldAccs([]map[string]FieldAcc{
		{"load1": {Count: 0}},
		{"load1": {Sum: 1, Count: 1, Min: 1, Max: 1}},
	})
	if combined["load1"].Count != 1 {
		t.Errorf("expected the zero-count entry to be ignored, got %+v", combined["load1"])
	}
}

func TestMarshalAndParseFieldAccsRoundTrip(t *testing.T) {
	accs := map[string]FieldAcc{"load1": {Sum: 1.5, Count: 3, Min: 0.1, Max: 0.9}}

	valueJSON, err := MarshalFieldAccs(accs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := ParseFieldAccs(valueJSON)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got["load1"] != accs["load1"] {
		t.Errorf("expected round-trip to preserve the value, got %+v", got["load1"])
	}
}

func TestToFieldAggregatesComputesAvg(t *testing.T) {
	aggs := ToFieldAggregates(map[string]FieldAcc{"load1": {Sum: 3, Count: 2, Min: 1, Max: 2}})
	if aggs["load1"].Avg != 1.5 || aggs["load1"].Min != 1 || aggs["load1"].Max != 2 || aggs["load1"].Count != 2 || aggs["load1"].Sum != 3 {
		t.Errorf("unexpected aggregate: %+v", aggs["load1"])
	}
}

func TestSumAcrossDevicesSumsEachDevicesAverage(t *testing.T) {
	accs := []map[string]FieldAcc{
		{"count": {Sum: 40, Count: 10, Min: 4, Max: 4}}, // 4 clients over 10 samples
		{"count": {Sum: 50, Count: 10, Min: 5, Max: 5}}, // 5 clients over 10 samples
	}
	if total := SumAcrossDevices(accs)["count"]; total != 9 {
		t.Errorf("the group total is the sum of the devices' averages (4+5=9), got %v", total)
	}
}

func TestToFieldAggregatesWithTotalSetsSumToTheGroupTotal(t *testing.T) {
	accs := []map[string]FieldAcc{
		{"count": {Sum: 40, Count: 10, Min: 4, Max: 4}},
		{"count": {Sum: 50, Count: 10, Min: 5, Max: 5}},
	}
	f := ToFieldAggregatesWithTotal(accs)["count"]
	if f.Sum != 9 || f.Avg != 4.5 || f.Count != 20 || f.Min != 4 || f.Max != 5 {
		t.Errorf("sum is the group total (9), the rest the combined aggregates, got %+v", f)
	}
}

func TestScaleFieldAccScalesValuesNotTheCount(t *testing.T) {
	got := ScaleFieldAcc(FieldAcc{Sum: 6, Count: 3, Min: 1, Max: 4}, 50)
	want := FieldAcc{Sum: 300, Count: 3, Min: 50, Max: 200}
	if got != want {
		t.Errorf("expected %+v, got %+v", want, got)
	}
	if got.Avg() != 100 {
		t.Errorf("the average scales with the values (2 x 50 = 100), got %v", got.Avg())
	}
}

func TestWithCPUPercentTurnsLoadIntoPercentOfCapacity(t *testing.T) {
	acc := map[string]FieldAcc{
		"load1":  {Sum: 4, Count: 2, Min: 1, Max: 3},
		"load5":  {Sum: 2, Count: 2, Min: 1, Max: 1},
		"load15": {Sum: 1, Count: 2, Min: 0.5, Max: 0.5},
	}
	got := WithCPUPercent(acc, 4)

	// 4 cores: a load of 1.0 is 25%
	if p := got["load1_percent"]; p.Avg() != 50 || p.Min != 25 || p.Max != 75 || p.Count != 2 {
		t.Errorf("load1_percent: expected avg 50 / min 25 / max 75 over 2 samples, got %+v", p)
	}
	if p := got["load5_percent"]; p.Avg() != 25 {
		t.Errorf("load5_percent: expected avg 25, got %+v", p)
	}
	if p := got["load15_percent"]; p.Avg() != 12.5 {
		t.Errorf("load15_percent: expected avg 12.5, got %+v", p)
	}
	if got["load1"] != acc["load1"] {
		t.Errorf("the raw load averages stay as they are")
	}
}

func TestWithCPUPercentWithoutCoresAddsNothing(t *testing.T) {
	acc := map[string]FieldAcc{"load1": {Sum: 1, Count: 1, Min: 1, Max: 1}}
	for _, cores := range []int{0, -1} {
		got := WithCPUPercent(acc, cores)
		if _, ok := got["load1_percent"]; ok || len(got) != 1 {
			t.Errorf("cores=%d: no percentage without a core count, got %+v", cores, got)
		}
	}
}

func TestWithCPUPercentDoesNotModifyItsInputAndSkipsMissingFields(t *testing.T) {
	acc := map[string]FieldAcc{"load1": {Sum: 1, Count: 1, Min: 1, Max: 1}, "load5": {}}
	got := WithCPUPercent(acc, 2)
	if len(acc) != 2 {
		t.Errorf("the input map must not be modified, got %+v", acc)
	}
	if _, ok := got["load5_percent"]; ok {
		t.Errorf("an empty accumulator (no samples) must not produce a percentage, got %+v", got)
	}
	if _, ok := got["load15_percent"]; ok {
		t.Errorf("a field that is not there must not produce a percentage")
	}
	if got["load1_percent"].Avg() != 50 {
		t.Errorf("expected 50%%, got %+v", got["load1_percent"])
	}
}

func TestPercentFieldsCombineAcrossDevicesWithDifferentCoreCounts(t *testing.T) {
	// two devices at a load of 2.0: on 2 cores that is 100%, on 4 cores 50%
	two := WithCPUPercent(map[string]FieldAcc{"load1": {Sum: 2, Count: 1, Min: 2, Max: 2}}, 2)
	four := WithCPUPercent(map[string]FieldAcc{"load1": {Sum: 2, Count: 1, Min: 2, Max: 2}}, 4)
	unknown := WithCPUPercent(map[string]FieldAcc{"load1": {Sum: 2, Count: 1, Min: 2, Max: 2}}, 0)

	combined := CombineFieldAccs([]map[string]FieldAcc{two, four, unknown})
	if p := combined["load1_percent"]; p.Avg() != 75 || p.Min != 50 || p.Max != 100 || p.Count != 2 {
		t.Errorf("percent over the two devices that report cores: avg 75 / min 50 / max 100 / 2 samples, got %+v", p)
	}
	if p := combined["load1"]; p.Count != 3 || p.Avg() != 2 {
		t.Errorf("the raw load still covers all three devices, got %+v", p)
	}
}

func TestWithCPUPercentCapsAtFullyBusy(t *testing.T) {
	// load1 averages 2.0 over one sample, but the device has 1 core -> raw 200%.
	acc := map[string]FieldAcc{"load1": {Sum: 2, Count: 1, Min: 2, Max: 2}}
	got := WithCPUPercent(acc, 1)
	if p := got["load1_percent"]; p.Avg() != 100 || p.Min != 100 || p.Max != 100 {
		t.Errorf("an overloaded load must cap at 100%%, got avg %v / min %v / max %v", p.Avg(), p.Min, p.Max)
	}
	// the raw load average is left alone, so the overload is still visible there
	if got["load1"].Avg() != 2 {
		t.Errorf("the raw load average must not be capped, got %v", got["load1"].Avg())
	}
}
