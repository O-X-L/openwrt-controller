// Package cleanup runs generic, periodic background maintenance jobs
// against the database - kept separate from internal/scheduler (which
// dispatches monitoring-tasks to devices) since these are a purely
// server-side housekeeping concern, not anything device-facing.
//
// The Job/Runner shape is deliberately generic - stats.go's stats-retention
// job and tasks.go's task-retention job are just two Jobs passed to New,
// and a future maintenance job (e.g. pruning long-expired
// revoked-certificate records) is no different.
package cleanup

import (
	"log/slog"
	"sync"
	"time"
)

// Job is one periodically-run maintenance task.
type Job struct {
	Name     string
	Interval time.Duration
	Run      func() error
}

// Runner owns one ticker goroutine per Job.
type Runner struct {
	Jobs []Job

	stop chan struct{}
	wg   sync.WaitGroup
}

// New wires a Runner from the given jobs.
func New(jobs ...Job) *Runner {
	return &Runner{Jobs: jobs, stop: make(chan struct{})}
}

// Start launches one ticker goroutine per job and returns immediately. In
// production (cmd/controller) callers never call Stop - the process exits
// and takes these goroutines with it, same as internal/scheduler.Scheduler.
// Stop exists for callers with a shorter lifetime than the process itself
// (e.g. a test that spins up a fresh Runner per subtest against its own
// throwaway DB) - without it, a job from an earlier subtest keeps ticking
// against that subtest's already-closed DB connection indefinitely.
func (r *Runner) Start() {
	for _, job := range r.Jobs {
		r.wg.Add(1)
		go run(job, r.stop, &r.wg)
	}
}

// Stop signals every running ticker goroutine to exit and blocks until
// they actually have - see scheduler.Scheduler.Stop's doc comment for why
// this needs to block rather than just close the channel: an already
// in-flight job.Run() call isn't interrupted by that alone, so a caller
// that tears down the DB right after Stop returns would otherwise race it.
func (r *Runner) Stop() {
	close(r.stop)
	r.wg.Wait()
}

// run executes job once immediately (so a freshly-started stack doesn't
// wait a full interval before its first cleanup pass), then again on every
// tick thereafter, until stop fires.
func run(job Job, stop <-chan struct{}, wg *sync.WaitGroup) {
	defer wg.Done()
	execute(job)

	ticker := time.NewTicker(job.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			execute(job)
		case <-stop:
			return
		}
	}
}

func execute(job Job) {
	if err := job.Run(); err != nil {
		slog.Error("cleanup: job failed", "job", job.Name, "error", err)
	}
}
