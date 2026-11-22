//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"controller/internal/monitor"
	"controller/internal/scheduler"
)

// TestEndToEndDeviceStatsFeedTheCharts checks, against the real API, exactly
// what the device page's charts read: the raw samples (cpu/memory/disk values
// and the network throughput rate gauge) and the per-device rollup timeseries
// for the longer ranges.
func TestEndToEndDeviceStatsFeedTheCharts(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, publisher, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-router-charts")
			otherID, _, _ := createDevice(t, apiURL, "it-router-charts-other")
			// network-load is now a per-NIC rate gauge, which needs a linked
			// model to know which interfaces to sum (see recordNetworkLoad).
			if err := store.Device.UpdateDeviceModel(deviceID, "OWRT-Controller Test AP (DSA, 1 NIC)"); err != nil {
				t.Fatalf("failed to link the model: %v", err)
			}
			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToMonitoringTasks(connectID)
			time.Sleep(300 * time.Millisecond) // let the subscription settle

			sched := scheduler.New(store, publisher)
			sched.Tasks = []monitor.MonitoringTask{
				{Type: monitor.TypeCPULoad, Command: "cat /proc/loadavg", Interval: 20 * time.Millisecond},
				{Type: monitor.TypeRAMUsage, Command: "cat /proc/meminfo | head -n 5", Interval: 20 * time.Millisecond},
				{Type: monitor.TypeNetworkLoad, Command: "cat /proc/net/dev", Interval: 20 * time.Millisecond},
			}
			sched.Start()
			defer sched.Stop()

			// raw samples: what the 1 h / 6 h charts plot
			cpu := pollUntilStatsRecorded(t, apiURL, monitor.TypeCPULoad, deviceID)
			var cpuValue map[string]float64
			if err := json.Unmarshal([]byte(cpu[0].ValueJSON), &cpuValue); err != nil || cpuValue["load1"] != 0.15 || cpuValue["load15"] != 0.05 {
				t.Errorf("cpu-load sample must carry load1/load5/load15 as numbers, got %s (%v)", cpu[0].ValueJSON, err)
			}
			ram := pollUntilStatsRecorded(t, apiURL, monitor.TypeRAMUsage, deviceID)
			var ramValue map[string]float64
			if err := json.Unmarshal([]byte(ram[0].ValueJSON), &ramValue); err != nil || ramValue["used_percent"] <= 0 {
				t.Errorf("ram-usage sample must carry used_percent, got %s (%v)", ram[0].ValueJSON, err)
			}
			net := pollUntilStatsRecorded(t, apiURL, monitor.TypeNetworkLoad, deviceID)
			var netValue map[string]float64
			if err := json.Unmarshal([]byte(net[0].ValueJSON), &netValue); err != nil {
				t.Errorf("network-load sample must be a flat rate gauge, got %s (%v)", net[0].ValueJSON, err)
			}
			if _, ok := netValue["rx_bytes_per_sec"]; !ok {
				t.Errorf("network-load sample must carry rx_bytes_per_sec, got %s", net[0].ValueJSON)
			}
			if _, ok := netValue["tx_bytes_per_sec"]; !ok {
				t.Errorf("network-load sample must carry tx_bytes_per_sec, got %s", net[0].ValueJSON)
			}

			// rollups: what the 24 h / 7 d / 30 d charts plot - the open bucket is
			// built from raw samples, flagged partial, and holds averages per field
			resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/stats_device/%d/timeseries/%s?granularity=5m", apiURL, deviceID, monitor.TypeCPULoad), nil)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200 from the device timeseries, got %d", resp.StatusCode)
			}
			var series struct {
				MonitorType string `json:"monitor_type"`
				DeviceID    int    `json:"device_id"`
				Granularity string `json:"granularity"`
				Points      []struct {
					BucketStart time.Time `json:"bucket_start"`
					Partial     bool      `json:"partial"`
					Fields      map[string]struct {
						Avg   float64 `json:"avg"`
						Count int     `json:"count"`
					} `json:"fields"`
				} `json:"points"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&series); err != nil {
				t.Fatalf("failed to decode the timeseries: %v", err)
			}
			if series.DeviceID != deviceID || series.MonitorType != monitor.TypeCPULoad || series.Granularity != "5m" {
				t.Errorf("unexpected timeseries header: %+v", series)
			}
			if len(series.Points) == 0 {
				t.Fatalf("expected at least the open (partial) bucket, got no points")
			}
			last := series.Points[len(series.Points)-1]
			if avg := last.Fields["load1"].Avg; !last.Partial || avg < 0.1499 || avg > 0.1501 || last.Fields["load1"].Count < 1 {
				t.Errorf("expected a partial point with load1 avg 0.15, got %+v", last)
			}

			// another device's samples never leak into this device's series
			other := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/stats_device/%d/timeseries/%s?granularity=5m", apiURL, otherID, monitor.TypeCPULoad), nil)
			defer other.Body.Close()
			var otherSeries struct {
				DeviceID int           `json:"device_id"`
				Points   []interface{} `json:"points"`
			}
			if err := json.NewDecoder(other.Body).Decode(&otherSeries); err != nil || otherSeries.DeviceID != otherID || len(otherSeries.Points) != 0 {
				t.Errorf("a device without samples must get an empty series of its own, got %+v (%v)", otherSeries, err)
			}

			// unknown device
			missing := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/stats_device/999999/timeseries/%s?granularity=5m", apiURL, monitor.TypeCPULoad), nil)
			missing.Body.Close()
			if missing.StatusCode != http.StatusNotFound {
				t.Errorf("expected 404 for an unknown device, got %d", missing.StatusCode)
			}
		})
	}
}

// TestEndToEndGroupStatsCarryCPUPercent runs the group endpoints against the
// real DB: a device with 4 cores at a load of 0.15 is at 3.75% of its capacity,
// in both the rolled-up timeseries (the open bucket) and the live aggregate.
func TestEndToEndGroupStatsCarryCPUPercent(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, publisher, cleanup := setupStack(t, driver)
			defer cleanup()

			_, groupID := globalAndDefaultGroupIDs(t, apiURL)
			_, connectID, connectKey := createDevice(t, apiURL, "it-router-group-cpu") // lands in the default group
			if err := store.Device.UpdateDeviceCPUCores(connectID, 4); err != nil {
				t.Fatalf("failed to set the core count: %v", err)
			}
			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToMonitoringTasks(connectID)
			time.Sleep(300 * time.Millisecond) // let the subscription settle

			sched := scheduler.New(store, publisher)
			sched.Tasks = []monitor.MonitoringTask{{Type: monitor.TypeCPULoad, Command: "cat /proc/loadavg", Interval: 20 * time.Millisecond}}
			sched.Start()
			defer sched.Stop()

			type field struct {
				Avg   float64 `json:"avg"`
				Count int     `json:"count"`
			}
			var timeseries struct {
				Points []struct {
					Partial bool             `json:"partial"`
					Fields  map[string]field `json:"fields"`
				} `json:"points"`
			}
			deadline := time.Now().Add(10 * time.Second)
			for {
				resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/stats_group/%d/timeseries/%s?granularity=5m", apiURL, groupID, monitor.TypeCPULoad), nil)
				timeseries.Points = nil
				err := json.NewDecoder(resp.Body).Decode(&timeseries)
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK && err == nil && len(timeseries.Points) > 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("no group timeseries points in time (status %d, err %v)", resp.StatusCode, err)
				}
				time.Sleep(50 * time.Millisecond)
			}
			last := timeseries.Points[len(timeseries.Points)-1]
			if p := last.Fields["load1_percent"]; p.Avg < 3.74 || p.Avg > 3.76 || p.Count < 1 {
				t.Errorf("load 0.15 on 4 cores is 3.75%%, got %+v", p)
			}
			if p := last.Fields["load1"]; p.Avg < 0.1499 || p.Avg > 0.1501 {
				t.Errorf("the raw load1 stays 0.15, got %+v", p)
			}

			resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/stats_group/%d/aggregate/%s", apiURL, groupID, monitor.TypeCPULoad), nil)
			defer resp.Body.Close()
			var aggregate struct {
				DeviceCount int              `json:"device_count"`
				Fields      map[string]field `json:"fields"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&aggregate); err != nil {
				t.Fatalf("failed to decode the aggregate: %v", err)
			}
			if p := aggregate.Fields["load1_percent"]; aggregate.DeviceCount != 1 || p.Avg < 3.74 || p.Avg > 3.76 {
				t.Errorf("live aggregate: expected 3.75%% for the one device, got %+v (devices: %d)", p, aggregate.DeviceCount)
			}
		})
	}
}

// TestEndToEndGroupDevicesOverview checks the per-device overview of a group
// against the real DB: every member including those of sub-groups appears with
// its latest values, and a sub-group's own overview holds only its devices.
func TestEndToEndGroupDevicesOverview(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, publisher, cleanup := setupStack(t, driver)
			defer cleanup()

			_, defaultGroupID := globalAndDefaultGroupIDs(t, apiURL)
			child := createGroupExpectStatus(t, apiURL, defaultGroupID, "Overview child", http.StatusCreated)
			_, parentConnect, parentKey := createDevice(t, apiURL, "it-overview-parent")
			_, childConnect, childKey := createDeviceInGroup(t, apiURL, "it-overview-child", child.ID)

			for _, d := range []struct{ connect, key string }{{parentConnect, parentKey}, {childConnect, childKey}} {
				agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, d.connect, d.key)
				defer agent.disconnect()
				agent.respondToMonitoringTasks(d.connect)
			}
			time.Sleep(300 * time.Millisecond) // let the subscriptions settle

			sched := scheduler.New(store, publisher)
			sched.Tasks = []monitor.MonitoringTask{
				{Type: monitor.TypeCPULoad, Command: "cat /proc/loadavg", Interval: 20 * time.Millisecond},
				{Type: monitor.TypeRAMUsage, Command: "cat /proc/meminfo | head -n 5", Interval: 20 * time.Millisecond},
			}
			sched.Start()
			defer sched.Stop()

			type overview struct {
				GroupID int `json:"group_id"`
				Devices []struct {
					Name    string `json:"name"`
					GroupID int    `json:"group_id"`
					Stats   map[string]struct {
						Value map[string]float64 `json:"value"`
					} `json:"stats"`
				} `json:"devices"`
			}
			fetch := func(groupID int) overview {
				resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/stats_group/%d/devices", apiURL, groupID), nil)
				defer resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("expected 200 for group %d, got %d", groupID, resp.StatusCode)
				}
				var o overview
				if err := json.NewDecoder(resp.Body).Decode(&o); err != nil {
					t.Fatalf("failed to decode: %v", err)
				}
				return o
			}
			reported := func(o overview) bool {
				if len(o.Devices) == 0 {
					return false
				}
				for _, d := range o.Devices {
					if _, ok := d.Stats[monitor.TypeCPULoad]; !ok {
						return false
					}
					if _, ok := d.Stats[monitor.TypeRAMUsage]; !ok {
						return false
					}
				}
				return true
			}

			var parent overview
			deadline := time.Now().Add(10 * time.Second)
			for {
				parent = fetch(defaultGroupID)
				if len(parent.Devices) == 2 && reported(parent) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the default group never showed both devices with their stats: %+v", parent)
				}
				time.Sleep(50 * time.Millisecond)
			}
			if parent.Devices[0].Name != "it-overview-child" || parent.Devices[1].Name != "it-overview-parent" {
				t.Errorf("both members, the sub-group's included, sorted by name, got %+v", parent.Devices)
			}
			if v := parent.Devices[0].Stats[monitor.TypeCPULoad].Value; v["load5"] != 0.10 {
				t.Errorf("the latest cpu-load values are passed on, got %+v", v)
			}
			if v := parent.Devices[1].Stats[monitor.TypeRAMUsage].Value; v["used_percent"] <= 0 {
				t.Errorf("the latest ram-usage values are passed on, got %+v", v)
			}

			only := fetch(child.ID)
			if len(only.Devices) != 1 || only.Devices[0].Name != "it-overview-child" || only.Devices[0].GroupID != child.ID {
				t.Errorf("a sub-group's overview holds only its own devices, got %+v", only.Devices)
			}

			missing := apiRequest(t, http.MethodGet, apiURL+"/api/stats_group/999999/devices", nil)
			missing.Body.Close()
			if missing.StatusCode != http.StatusNotFound {
				t.Errorf("expected 404 for an unknown group, got %d", missing.StatusCode)
			}
		})
	}
}
