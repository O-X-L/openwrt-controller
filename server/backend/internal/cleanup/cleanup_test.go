package cleanup

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunnerRunsJobImmediately(t *testing.T) {
	var calls int32
	job := Job{
		Name:     "test-job",
		Interval: time.Hour,
		Run: func() error {
			atomic.AddInt32(&calls, 1)
			return nil
		},
	}

	runner := New(job)
	t.Cleanup(runner.Stop)
	runner.Start()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&calls) >= 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected the job to run immediately on Start, got %d calls", atomic.LoadInt32(&calls))
}

func TestRunnerRunsMultipleJobsIndependently(t *testing.T) {
	var callsA, callsB int32
	jobA := Job{Name: "a", Interval: time.Hour, Run: func() error { atomic.AddInt32(&callsA, 1); return nil }}
	jobB := Job{Name: "b", Interval: time.Hour, Run: func() error { atomic.AddInt32(&callsB, 1); return nil }}

	runner := New(jobA, jobB)
	t.Cleanup(runner.Stop)
	runner.Start()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&callsA) >= 1 && atomic.LoadInt32(&callsB) >= 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected both jobs to run, got a=%d b=%d", atomic.LoadInt32(&callsA), atomic.LoadInt32(&callsB))
}

func TestRunnerRetriesOnTicker(t *testing.T) {
	var calls int32
	job := Job{
		Name:     "ticking-job",
		Interval: 10 * time.Millisecond,
		Run: func() error {
			atomic.AddInt32(&calls, 1)
			return nil
		},
	}

	runner := New(job)
	t.Cleanup(runner.Stop)
	runner.Start()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&calls) >= 3 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected the job to run repeatedly on its interval, got %d calls", atomic.LoadInt32(&calls))
}

func TestRunnerSurvivesJobError(t *testing.T) {
	var calls int32
	job := Job{
		Name:     "failing-job",
		Interval: 10 * time.Millisecond,
		Run: func() error {
			atomic.AddInt32(&calls, 1)
			return errors.New("boom")
		},
	}

	runner := New(job)
	t.Cleanup(runner.Stop)
	runner.Start()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&calls) >= 3 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected the runner to keep ticking despite a failing job, got %d calls", atomic.LoadInt32(&calls))
}
