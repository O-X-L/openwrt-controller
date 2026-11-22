package monitor

import "time"

// NetworkFieldNames is every counter field netLoadFieldIndex tracks, in a
// stable order. SumNetworkCounters and NetworkRate iterate it so the set of
// summed/rated fields can never drift from what the parser extracts.
var NetworkFieldNames = []string{
	"rx_bytes", "rx_packets", "rx_errs", "rx_drop", "rx_fifo", "rx_frame",
	"tx_bytes", "tx_packets", "tx_errs", "tx_drop", "tx_fifo", "tx_carrier",
}

// SumNetworkCounters sums every counter field across exactly the interfaces
// named in nics - a device's configured physical NICs
// (openwrt_models.OpenWRTModel.NICs). VLAN sub-interfaces ("eth0.10"),
// bridges ("br-vlan-*") and Wi-Fi interfaces are not in nics, so they are
// deliberately skipped: summing them with the physical NICs would count the
// same traffic more than once. An interface absent from counters (down, or
// not in this sample) contributes nothing.
func SumNetworkCounters(counters map[string]map[string]int64, nics []string) map[string]int64 {
	sums := map[string]int64{}
	for _, nic := range nics {
		c, ok := counters[nic]
		if !ok {
			continue
		}
		for _, f := range NetworkFieldNames {
			sums[f] += c[f]
		}
	}
	return sums
}

// NetworkRate converts two consecutive summed counter snapshots (prev, cur)
// into a per-second rate for each field, named "<field>_per_sec". A counter
// that went down since the previous sample (the device rebooted, or the
// counter wrapped) contributes its new value as the delta rather than a bogus
// negative number. Rates are rounded to two decimals, matching the other
// parsers (round2). A non-positive elapsed time yields nil - there is no
// meaningful rate for it.
func NetworkRate(prev, cur map[string]int64, elapsed time.Duration) map[string]float64 {
	if elapsed <= 0 {
		return nil
	}
	sec := elapsed.Seconds()
	out := make(map[string]float64, len(NetworkFieldNames))
	for _, f := range NetworkFieldNames {
		delta := cur[f]
		if p, ok := prev[f]; ok && cur[f] >= p {
			delta = cur[f] - p
		}
		out[f+"_per_sec"] = round2(float64(delta) / sec)
	}
	return out
}
