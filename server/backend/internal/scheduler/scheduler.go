// Package scheduler periodically dispatches the backend's monitoring-tasks
// (internal/monitor.Tasks) to every onboarded device - Vision.md's "Gathering
// device-stats": the backend publishes monitoring shell commands to MQTT, and
// generic tasks aren't restricted to broadcasts (each dispatch is still one task
// per device, looped server-side - not a real MQTT broadcast).
//
// Dispatch is per-group (Roadmap.md E13), but every device belongs to exactly one
// group so this still covers all of them, and every task still shares one hardcoded
// interval. Per-group interval variance (the resolvable
// types.EffectiveGeneralSettings.MonitorIntervalSeconds) is deliberately deferred -
// see CHANGELOG.md v0.0.22's "Known gaps" - this package doesn't consume it.
package scheduler

import (
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/mqttservice"
	"controller/internal/types"
	"controller/internal/util"
)

// Scheduler owns one ticker goroutine per monitoring-task type.
type Scheduler struct {
	Store     *db.DataStore
	Publisher mqttservice.Publisher
	Tasks     []monitor.MonitoringTask

	stop chan struct{}
	wg   sync.WaitGroup
}

// New wires a Scheduler using monitor.Tasks' default set/intervals -
// callers wanting different tasks/intervals (e.g. tests) can set Tasks
// directly on the returned value before calling Start.
func New(store *db.DataStore, publisher mqttservice.Publisher) *Scheduler {
	return &Scheduler{Store: store, Publisher: publisher, Tasks: monitor.Tasks, stop: make(chan struct{})}
}

// Start launches one ticker goroutine per configured monitoring-task and returns
// immediately. Each task's first dispatch is staggered by config.GetMonitorStaggerMs()
// per index, so all tasks don't hit every device at once (a CPU/RAM spike on low-end
// devices); later ticks stay offset the same way. Production callers never call Stop -
// the process exit takes the goroutines with it. Stop exists for shorter-lived
// callers (e.g. a test spinning up a fresh Scheduler per subtest); without it, an
// earlier subtest's scheduler keeps ticking against its closed DB connection, logging
// "sql: database is closed" forever.
func (s *Scheduler) Start() {
	stagger := time.Duration(config.GetMonitorStaggerMs()) * time.Millisecond
	for i, task := range s.Tasks {
		s.wg.Add(1)
		go s.run(task, time.Duration(i)*stagger)
	}
}

// Stop signals every ticker goroutine to exit and blocks until they have. Safe to
// call once; a Scheduler is not meant to be restarted.
//
// Blocking (WaitGroup, not just closing stop) matters: a caller that tears down the
// Store's DB right after Stop returns (as a test does) would race a dispatch already
// in flight - closing the channel only stops the next iteration.
func (s *Scheduler) Stop() {
	close(s.stop)
	s.wg.Wait()
}

// run waits out the task's stagger offset, then dispatches once immediately (so a
// fresh stack doesn't leave devices waiting a full interval for their first stats),
// then again on every tick until Stop. A Stop during the stagger returns without
// dispatching.
func (s *Scheduler) run(task monitor.MonitoringTask, offset time.Duration) {
	defer s.wg.Done()
	if offset > 0 {
		select {
		case <-time.After(offset):
		case <-s.stop:
			return
		}
	}
	if task.Refresh > 0 {
		s.runIdentity(task)
		return
	}
	s.dispatchToAllDevices(task)

	ticker := time.NewTicker(task.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.dispatchToAllDevices(task)
		case <-s.stop:
			return
		}
	}
}

// runIdentity drives a task whose values never change (monitor.MonitoringTask.Refresh):
// once at startup to every device, then every Interval only to devices still missing
// the value (so a freshly-onboarded device gets it within one interval), and to every
// device again once per Refresh.
func (s *Scheduler) runIdentity(task monitor.MonitoringTask) {
	s.dispatch(task, false)

	missing := time.NewTicker(task.Interval)
	defer missing.Stop()
	refresh := time.NewTicker(task.Refresh)
	defer refresh.Stop()
	for {
		select {
		case <-missing.C:
			s.dispatch(task, true)
		case <-refresh.C:
			s.dispatch(task, false)
		case <-s.stop:
			return
		}
	}
}

func (s *Scheduler) dispatchToAllDevices(task monitor.MonitoringTask) {
	s.dispatch(task, false)
}

// dispatch sends task to every onboarded device (onlyMissing: only those where
// task.Missing still reports the value absent) as a handle_generic_task message,
// tagging the stored row with task.Type so mqttservice.HandleTaskResponse can parse
// the response into a stats row.
//
// Per-group (Roadmap.md E13): loops each group's direct members only - deliberately
// not the recursive descendant form GroupStore.ListDescendantGroupIDs supports, since
// every device belongs to exactly one group; direct membership summed over groups
// already covers each device once, while the recursive form would double-dispatch to
// any device under a nested group (once per ancestor level).
func (s *Scheduler) dispatch(task monitor.MonitoringTask, onlyMissing bool) {
	groups, err := s.Store.Group.ListGroups()
	if err != nil {
		slog.Error("scheduler: failed to list groups", "monitor_type", task.Type, "error", err)
		return
	}

	for _, g := range groups {
		devices, err := s.Store.Device.ListDevicesByGroups([]int{g.ID})
		if err != nil {
			slog.Error("scheduler: failed to list devices for group", "monitor_type", task.Type, "group_id", g.ID, "error", err)
			continue
		}

		for _, e := range devices {
			// Skip a device that isn't connected: the broker publishes fire-and-forget
			// (QoS 0, no queuing for offline clients, Roadmap.md E17), so a task to one
			// would sit "queued" forever in the WebUI's task history.
			if !s.Publisher.IsDeviceConnected(e.ConnectID) {
				continue
			}
			if onlyMissing && task.Missing != nil && !task.Missing(e) {
				continue
			}
			command := task.Command
			if task.CommandFor != nil {
				if command = task.CommandFor(e); command == "" {
					continue
				}
			}

			taskID := util.GenerateHexID(8)
			payload := types.AgentTaskPayload{ID: taskID, Task: command, Triggers: []string{"end"}}
			payloadJSON, err := json.Marshal(payload)
			if err != nil {
				slog.Error("scheduler: failed to build task payload", "monitor_type", task.Type, "error", err)
				continue
			}

			if _, err := s.Store.Task.AddTask(taskID, e.ID, config.TASK_KIND_GENERIC, string(payloadJSON), task.Type); err != nil {
				slog.Error("scheduler: failed to store monitoring task", "monitor_type", task.Type, "device_id", e.ID, "error", err)
				continue
			}

			if err := s.Publisher.Publish(e.ConnectID, config.TASK_KIND_GENERIC, string(payloadJSON)); err != nil {
				slog.Error("scheduler: failed to publish monitoring task", "monitor_type", task.Type, "device_id", e.ID, "error", err)
			}
		}
	}
}
