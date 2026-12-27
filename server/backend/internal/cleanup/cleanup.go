// Package cleanup runs periodic, server-side DB maintenance jobs - separate from internal/scheduler
// (which is device-facing). The generic Job/Runner shape means any future housekeeping job is just
// another Job passed to New.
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

// Start launches one ticker goroutine per job. Production never stops (process exit takes the
// goroutines); Stop exists for shorter-lived callers like tests - without it a job keeps ticking
// against a closed DB.
func (r *Runner) Start() {
	for _, job := range r.Jobs {
		r.wg.Add(1)
		go run(job, r.stop, &r.wg)
	}
}

// Stop signals every ticker goroutine to exit and blocks until they have - closing the channel alone
// wouldn't interrupt an in-flight job.Run(), so a caller tearing down the DB right after would race it.
func (r *Runner) Stop() {
	close(r.stop)
	r.wg.Wait()
}

// run executes job immediately (so a fresh stack doesn't wait a full interval), then on each tick
// until stop.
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
