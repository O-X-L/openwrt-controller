// Package scheduler periodically dispatches the backend's own
// monitoring-tasks (internal/monitor.Tasks) to every onboarded device, see
// Vision.md's "Gathering device-stats": "Backend should publish
// monitoring-tasks (shell commands) to MQTT" and "the user should be able
// to send generic-tasks ... so they should not be restricted to be
// broad-/multicasts" (each dispatch below is still one task per device,
// just looped server-side - not a real MQTT broadcast).
//
// Dispatch is organized per-group (Roadmap.md's E13) - it loops every group
// and dispatches to that group's own direct member devices - but this is
// still every onboarded device overall (every device belongs to exactly one
// group) and every monitoring-task still uses the same hardcoded interval
// for every device. Per-group interval variance
// (types.EffectiveGeneralSettings.MonitorIntervalSeconds already exists as a
// resolvable per-group setting, see internal/db's GeneralSettingsStore) is a
// separate, deliberately deferred piece of work - see CHANGELOG.md v0.0.22's
// "Known gaps" - this package doesn't consume it.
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

// Start launches one ticker goroutine per configured monitoring-task and
// returns immediately. Each task's first dispatch is staggered by
// config.GetMonitorStaggerMs() per task index, so all tasks don't hit every
// device at the same instant (a CPU/RAM spike on low-end devices); each
// task's ticker starts after its own stagger, so later ticks stay offset the
// same way. In production (cmd/controller) callers never call Stop - the
// process exits and takes these goroutines with it, same as the embedded
// broker/API server. Stop exists for callers with a shorter lifetime than
// the process itself (e.g. a test that spins up a fresh Scheduler per subtest
// against its own throwaway DB) - without it, a scheduler from an earlier
// subtest keeps ticking against that subtest's already-closed DB connection
// for the rest of the test binary's run, logging "sql: database is closed"
// on every tick indefinitely.
func (s *Scheduler) Start() {
	stagger := time.Duration(config.GetMonitorStaggerMs()) * time.Millisecond
	for i, task := range s.Tasks {
		s.wg.Add(1)
		go s.run(task, time.Duration(i)*stagger)
	}
}

// Stop signals every running ticker goroutine to exit and blocks until
// they actually have. Safe to call once; a Scheduler is not meant to be
// restarted after stopping.
//
// Blocking (via the WaitGroup, not just closing stop) matters: a caller
// that immediately tears down the Store's DB connection right after Stop
// returns - as a test does - would otherwise race a dispatch that was
// already in flight when Stop was called (closing the channel only stops
// the *next* iteration; it doesn't cancel a dispatchToAllDevices call
// that's already running).
func (s *Scheduler) Stop() {
	close(s.stop)
	s.wg.Wait()
}

// run waits out the task's stagger offset, then dispatches it once
// immediately (so a freshly-started stack doesn't leave devices waiting a full
// interval for their first stats), then again on every tick thereafter, until
// Stop is called. A Stop arriving during the stagger returns without ever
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

// runIdentity drives a task whose values never change (see
// monitor.MonitoringTask.Refresh): once at startup to every device, then
// every Interval only to devices still missing the value - so a freshly
// onboarded device gets it within one interval - and to every device again
// once per Refresh.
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

// dispatch sends task to every currently-onboarded device (with onlyMissing:
// only those where task.Missing reports the value is still absent) as
// an ordinary handle_generic_task message, tagging the stored task row with
// task.Type (types.Task.MonitorType) so mqttservice.HandleTaskResponse can
// recognize its response and parse it into a stats row.
//
// Organized per-group (Roadmap.md's E13): loops every group and dispatches
// to that group's own *direct* members only - deliberately not the
// recursive descendant-inclusive form GroupStore.ListDescendantGroupIDs also
// supports, since every device belongs to exactly one group; summing direct
// membership over every group already covers every device exactly once.
// Using the recursive form per-group here would double- (or triple-, ...)
// dispatch to any device sitting under a nested group, once per ancestor
// level.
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
			// Skip a device that isn't actually connected right now - the
			// embedded broker publishes fire-and-forget (QoS 0, no queuing
			// for an offline client, Roadmap.md's E17), so dispatching to
			// one anyway would just create a task row that sits "queued"
			// forever with nothing ever going to correct or expire it,
			// cluttering the WebUI's task-history table for a device that
			// was never there to receive it in the first place.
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
