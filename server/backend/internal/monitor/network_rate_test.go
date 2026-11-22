package monitor

import (
	"testing"
	"time"
)

func TestParseNetworkCounters(t *testing.T) {
	output := " lo: 1 1 0 0 0 0 0 0 1 1 0 0 0 0 0 0\n" +
		" eth0: 6000 10 0 0 0 0 0 0 3000 5 0 0 0 0 0 0\n"
	counters, err := ParseNetworkCounters(output)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := counters["lo"]; ok {
		t.Errorf("loopback must be excluded")
	}
	if counters["eth0"]["rx_bytes"] != 6000 || counters["eth0"]["tx_bytes"] != 3000 {
		t.Errorf("unexpected eth0 counters: %+v", counters["eth0"])
	}
}

func TestSumNetworkCountersOnlySumsConfiguredNICs(t *testing.T) {
	counters := map[string]map[string]int64{
		"eth0":       {"rx_bytes": 1000, "tx_bytes": 500},
		"eth1":       {"rx_bytes": 200, "tx_bytes": 100},
		"eth0.10":    {"rx_bytes": 99999, "tx_bytes": 99999}, // a VLAN sub-interface: ignored
		"br-vlan-10": {"rx_bytes": 88888, "tx_bytes": 88888}, // a bridge: ignored
		"phy0-ap0":   {"rx_bytes": 77777, "tx_bytes": 77777}, // Wi-Fi: ignored
	}
	sums := SumNetworkCounters(counters, []string{"eth0", "eth1"})
	if sums["rx_bytes"] != 1200 || sums["tx_bytes"] != 600 {
		t.Errorf("expected only eth0+eth1 summed (1200/600), got %+v", sums)
	}
}

func TestNetworkRate(t *testing.T) {
	prev := map[string]int64{"rx_bytes": 0, "tx_bytes": 0}
	cur := map[string]int64{"rx_bytes": 6000, "tx_bytes": 3000}
	rate := NetworkRate(prev, cur, time.Minute)
	if rate["rx_bytes_per_sec"] != 100 || rate["tx_bytes_per_sec"] != 50 {
		t.Errorf("expected 100/50 B/s, got %+v", rate)
	}

	// a counter that went down (reboot) contributes its new value, not a negative
	reset := NetworkRate(map[string]int64{"rx_bytes": 100000}, map[string]int64{"rx_bytes": 50}, time.Minute)
	if reset["rx_bytes_per_sec"] <= 0 {
		t.Errorf("a reset counter must yield a non-negative rate, got %+v", reset)
	}

	// a non-positive elapsed time yields nothing
	if got := NetworkRate(prev, cur, 0); got != nil {
		t.Errorf("expected nil for zero elapsed time, got %+v", got)
	}
}
