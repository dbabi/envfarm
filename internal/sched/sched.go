// Package sched runs many jobs on one host without overcommitting it. Each job asks for memory and CPU; the scheduler
// starts jobs in FIFO order while the sum of what running jobs asked for fits the host's capacity, gives each job a
// deadline, and retries jobs whose failure was the infrastructure's (Retryable), not the job's.
package sched

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Need is what one job reserves while it runs.
type Need struct {
	MemoryMiB int
	MilliCPU  int
}

// Capacity is what the host offers. Slots caps the number of jobs running at once; zero means no cap beyond memory
// and CPU.
type Capacity struct {
	MemoryMiB int
	MilliCPU  int
	Slots     int
}

func (c Capacity) fits(used Need, running int, n Need) bool {
	if c.Slots > 0 && running >= c.Slots {
		return false
	}
	return used.MemoryMiB+n.MemoryMiB <= c.MemoryMiB && used.MilliCPU+n.MilliCPU <= c.MilliCPU
}

// Job is one unit of work. Run gets a context that ends at Timeout (if set) and the attempt number, from 1.
type Job struct {
	ID      string
	Need    Need
	Timeout time.Duration
	Run     func(ctx context.Context, attempt int) error
}

// Outcome is what happened to one job.
type Outcome struct {
	ID       string
	Attempts int
	Err      error
	Queued   time.Time
	Started  time.Time // start of the last attempt
	Done     time.Time
}

// ErrTooBig is returned for a job that could never fit the capacity.
var ErrTooBig = errors.New("job needs more than the host capacity")

// Stats are high-water marks over one Run, so tests and reports can check that capacity held.
type Stats struct {
	PeakRunning   int
	PeakMemoryMiB int
	PeakMilliCPU  int
	Retries       int
}

// Scheduler runs jobs within Capacity.
type Scheduler struct {
	Capacity Capacity
	// MaxAttempts is how many times a job may run; values below 1 mean 1.
	MaxAttempts int
	// Retryable says whether an error is worth another attempt. Nil means never retry.
	Retryable func(error) bool
	// OnDone, if set, is called once per job as soon as it finishes (from the job's goroutine).
	OnDone func(Outcome)

	stats Stats
}

type queued struct {
	idx     int
	attempt int
}

// Run runs every job and returns their outcomes in input order. It returns when all jobs have finished; when ctx
// ends, jobs that haven't started get ctx's error and running jobs see their context cancelled.
func (s *Scheduler) Run(ctx context.Context, jobs []Job) []Outcome {
	out := make([]Outcome, len(jobs))
	maxAttempts := max(s.MaxAttempts, 1)
	var (
		mu sync.Mutex
		// wake has room for one pending signal; a send that finds it full is redundant, so no wakeup is lost.
		wake    = make(chan struct{}, 1)
		used    Need
		running int
		queue   []queued
		wg      sync.WaitGroup
	)
	s.stats = Stats{}
	now := time.Now()
	for i, j := range jobs {
		out[i] = Outcome{ID: j.ID, Queued: now}
		if !s.Capacity.fits(Need{}, 0, j.Need) {
			out[i].Err = fmt.Errorf("%s: %w", j.ID, ErrTooBig)
			out[i].Done = now
			s.done(out[i])
			continue
		}
		queue = append(queue, queued{idx: i, attempt: 1})
	}
	notify := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	ctxDone := ctx.Done()

	mu.Lock()
	for len(queue) > 0 || running > 0 {
		if ctx.Err() != nil {
			for _, q := range queue {
				out[q.idx].Err = ctx.Err()
				out[q.idx].Done = time.Now()
				s.done(out[q.idx])
			}
			queue = nil
		}
		if len(queue) > 0 && s.Capacity.fits(used, running, jobs[queue[0].idx].Need) {
			q := queue[0]
			queue = queue[1:]
			j := jobs[q.idx]
			used.MemoryMiB += j.Need.MemoryMiB
			used.MilliCPU += j.Need.MilliCPU
			running++
			s.stats.PeakRunning = max(s.stats.PeakRunning, running)
			s.stats.PeakMemoryMiB = max(s.stats.PeakMemoryMiB, used.MemoryMiB)
			s.stats.PeakMilliCPU = max(s.stats.PeakMilliCPU, used.MilliCPU)
			out[q.idx].Started = time.Now()
			out[q.idx].Attempts = q.attempt
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := runOne(ctx, j, q.attempt)
				mu.Lock()
				used.MemoryMiB -= j.Need.MemoryMiB
				used.MilliCPU -= j.Need.MilliCPU
				running--
				retry := err != nil && q.attempt < maxAttempts && ctx.Err() == nil && s.Retryable != nil && s.Retryable(err)
				if retry {
					s.stats.Retries++
					queue = append(queue, queued{idx: q.idx, attempt: q.attempt + 1})
				} else {
					out[q.idx].Err = err
					out[q.idx].Done = time.Now()
				}
				o := out[q.idx]
				mu.Unlock()
				notify()
				if !retry {
					s.done(o)
				}
			}()
			continue
		}
		mu.Unlock()
		select {
		case <-wake:
		case <-ctxDone:
			ctxDone = nil // seen once; the loop top drains the queue
		}
		mu.Lock()
	}
	mu.Unlock()
	wg.Wait()
	return out
}

func (s *Scheduler) done(o Outcome) {
	if s.OnDone != nil {
		s.OnDone(o)
	}
}

func runOne(ctx context.Context, j Job, attempt int) (err error) {
	if j.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, j.Timeout)
		defer cancel()
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%s: panic: %v", j.ID, r)
		}
	}()
	return j.Run(ctx, attempt)
}

// Stats returns the high-water marks of the last Run.
func (s *Scheduler) Stats() Stats { return s.stats }
