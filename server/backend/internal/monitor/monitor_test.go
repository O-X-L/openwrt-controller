package monitor

import (
	"testing"
	"time"

	"controller/internal/config"
)

// buildTasks (not the package-level Tasks var, which is fixed at package
// init time from whatever the env held then) is what actually reads
// config.GetMonitorIntervalSeconds - this is what confirms
// OWC_MONITOR_INTERVAL_SEC really does drive every task's interval.
func TestBuildTasksUsesConfiguredInterval(t *testing.T) {
	t.Setenv(config.ENV_MONITOR_INTERVAL_SECONDS, "5")

	tasks := buildTasks()
	if len(tasks) == 0 {
		t.Fatalf("expected at least one task")
	}
	wifiInterval := time.Duration(config.GetMonitorWirelessIntervalSeconds()) * time.Second
	pkgInterval := time.Duration(config.GetInstalledPackagesIntervalSeconds()) * time.Second
	for _, task := range tasks {
		switch task.Type {
		case TypeWifiClients:
			if task.Interval != wifiInterval {
				t.Errorf("wifi-clients must use its own %v interval, got %v", wifiInterval, task.Interval)
			}
		case TypeInstalledPackages:
			if task.Interval != pkgInterval {
				t.Errorf("installed-packages must use its own %v interval, got %v", pkgInterval, task.Interval)
			}
		default:
			if task.Interval != 5*time.Second {
				t.Errorf("expected task %q to use the configured 5s interval, got %v", task.Type, task.Interval)
			}
		}
	}
}

func TestBuildTasksDefaultsTo60Seconds(t *testing.T) {
	tasks := buildTasks()
	wifiInterval := time.Duration(config.GetMonitorWirelessIntervalSeconds()) * time.Second
	pkgInterval := time.Duration(config.GetInstalledPackagesIntervalSeconds()) * time.Second
	for _, task := range tasks {
		switch task.Type {
		case TypeWifiClients:
			if task.Interval != wifiInterval {
				t.Errorf("wifi-clients must default to %v, got %v", wifiInterval, task.Interval)
			}
		case TypeInstalledPackages:
			if task.Interval != pkgInterval {
				t.Errorf("installed-packages must default to %v, got %v", pkgInterval, task.Interval)
			}
		default:
			if task.Interval != 60*time.Second {
				t.Errorf("expected task %q to default to 60s, got %v", task.Type, task.Interval)
			}
		}
	}
}

// OWC_MONITOR_WIRELESS_INTERVAL_SEC drives only the wifi-clients task,
// leaving the shared interval (and every other task) on its own setting.
func TestBuildTasksUsesConfiguredWirelessInterval(t *testing.T) {
	t.Setenv(config.ENV_MONITOR_INTERVAL_SECONDS, "60")
	t.Setenv(config.ENV_MONITOR_WIRELESS_INTERVAL_SECONDS, "7")

	tasks := buildTasks()
	var wifiClients *MonitoringTask
	pkgInterval := time.Duration(config.GetInstalledPackagesIntervalSeconds()) * time.Second
	for i := range tasks {
		switch tasks[i].Type {
		case TypeWifiClients:
			wifiClients = &tasks[i]
		case TypeInstalledPackages:
			if tasks[i].Interval != pkgInterval {
				t.Errorf("expected installed-packages to use its own %v interval, got %v", pkgInterval, tasks[i].Interval)
			}
		default:
			if tasks[i].Interval != 60*time.Second {
				t.Errorf("expected task %q to keep the shared 60s interval, got %v", tasks[i].Type, tasks[i].Interval)
			}
		}
	}
	if wifiClients == nil {
		t.Fatal("no wifi-clients task configured")
	}
	if wifiClients.Interval != 7*time.Second {
		t.Errorf("expected wifi-clients to use the configured 7s interval, got %v", wifiClients.Interval)
	}
}

func TestIsValidTypeCoversStatTypes(t *testing.T) {
	for _, valid := range []string{TypeCPULoad, TypeAgentMemory} {
		if !IsValidType(valid) {
			t.Errorf("expected %q to be a valid stat type", valid)
		}
	}
	for _, invalid := range []string{TypeHardwareModel, TypeMACAddress, TypeCPUCores, TypeIPAddresses, TypeWifiClients, "unknown"} {
		if IsValidType(invalid) {
			t.Errorf("expected %q not to be a valid stat type", invalid)
		}
	}
}

func TestAgentMemoryIsNotAMonitoringTask(t *testing.T) {
	for _, task := range Tasks {
		if task.Type == TypeAgentMemory {
			t.Fatalf("agent-memory comes from the heartbeat and must never be dispatched")
		}
	}
}
