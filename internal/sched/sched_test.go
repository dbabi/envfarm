package sched

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// tracker records how much is reserved at once, independently of the scheduler's own Stats.
type tracker struct {
	mu               sync.Mutex
	mem, cpu, n      int
	peakMem, peakCPU int
	peakN            int
	order            []string
}

func (tr *tracker) enter(id string, n Need) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.mem += n.MemoryMiB
	tr.cpu += n.MilliCPU
	tr.n++
	tr.peakMem = max(tr.peakMem, tr.mem)
	tr.peakCPU = max(tr.peakCPU, tr.cpu)
	tr.peakN = max(tr.peakN, tr.n)
	tr.order = append(tr.order, id)
}

func (tr *tracker) leave(n Need) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.mem -= n.MemoryMiB
	tr.cpu -= n.MilliCPU
	tr.n--
}

func jobsFor(tr *tracker, count int, need Need, d time.Duration) []Job {
	var jobs []Job
	for i := range count {
		id := fmt.Sprintf("j%03d", i)
		jobs = append(jobs, Job{ID: id, Need: need, Run: func(ctx context.Context, _ int) error {
			tr.enter(id, need)
			defer tr.leave(need)
			select {
			case <-time.After(d):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}})
	}
	return jobs
}

func TestCapacityNeverExceeded(t *testing.T) {
	for _, tc := range []struct {
		name string
		cap  Capacity
		need Need
		want int // expected peak concurrency
	}{
		{"memory-bound", Capacity{MemoryMiB: 256, MilliCPU: 100000}, Need{MemoryMiB: 64, MilliCPU: 100}, 4},
		{"cpu-bound", Capacity{MemoryMiB: 100000, MilliCPU: 1000}, Need{MemoryMiB: 1, MilliCPU: 250}, 4},
		{"slot-bound", Capacity{MemoryMiB: 100000, MilliCPU: 100000, Slots: 3}, Need{MemoryMiB: 1, MilliCPU: 1}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := &tracker{}
			s := &Scheduler{Capacity: tc.cap}
			out := s.Run(context.Background(), jobsFor(tr, 40, tc.need, 2*time.Millisecond))
			for _, o := range out {
				if o.Err != nil || o.Attempts != 1 {
					t.Fatalf("%s: %v attempts=%d", o.ID, o.Err, o.Attempts)
				}
			}
			if tr.peakMem > tc.cap.MemoryMiB || tr.peakCPU > tc.cap.MilliCPU {
				t.Fatalf("overcommitted: mem %d cpu %d", tr.peakMem, tr.peakCPU)
			}
			if tr.peakN != tc.want || s.Stats().PeakRunning != tc.want {
				t.Fatalf("peak running %d (stats %d), want %d", tr.peakN, s.Stats().PeakRunning, tc.want)
			}
		})
	}
}

func TestFIFOOrder(t *testing.T) {
	tr := &tracker{}
	s := &Scheduler{Capacity: Capacity{MemoryMiB: 1, MilliCPU: 1}}
	s.Run(context.Background(), jobsFor(tr, 10, Need{MemoryMiB: 1, MilliCPU: 1}, 0))
	for i, id := range tr.order {
		if id != fmt.Sprintf("j%03d", i) {
			t.Fatalf("order %v", tr.order)
		}
	}
}

func TestBigJobDoesNotBlockQueueForever(t *testing.T) {
	tr := &tracker{}
	jobs := jobsFor(tr, 3, Need{MemoryMiB: 10, MilliCPU: 10}, 0)
	jobs = append([]Job{{ID: "huge", Need: Need{MemoryMiB: 1000}, Run: func(context.Context, int) error {
		t.Fatal("huge job ran")
		return nil
	}}}, jobs...)
	s := &Scheduler{Capacity: Capacity{MemoryMiB: 100, MilliCPU: 100}}
	out := s.Run(context.Background(), jobs)
	if !errors.Is(out[0].Err, ErrTooBig) {
		t.Fatalf("huge: %v", out[0].Err)
	}
	for _, o := range out[1:] {
		if o.Err != nil {
			t.Fatalf("%s: %v", o.ID, o.Err)
		}
	}
}

var errInfra = errors.New("runtime start failed")

func TestRetriesOnlyRetryableErrors(t *testing.T) {
	var flaky, broken atomic.Int32
	jobs := []Job{
		{ID: "flaky", Need: Need{1, 1}, Run: func(_ context.Context, attempt int) error {
			flaky.Add(1)
			if attempt < 3 {
				return errInfra
			}
			return nil
		}},
		{ID: "broken", Need: Need{1, 1}, Run: func(context.Context, int) error {
			broken.Add(1)
			return errors.New("task failed")
		}},
		{ID: "always", Need: Need{1, 1}, Run: func(context.Context, int) error { return errInfra }},
	}
	s := &Scheduler{Capacity: Capacity{MemoryMiB: 10, MilliCPU: 10}, MaxAttempts: 3,
		Retryable: func(err error) bool { return errors.Is(err, errInfra) }}
	out := s.Run(context.Background(), jobs)
	if out[0].Err != nil || out[0].Attempts != 3 || flaky.Load() != 3 {
		t.Fatalf("flaky: %v attempts=%d calls=%d", out[0].Err, out[0].Attempts, flaky.Load())
	}
	if out[1].Err == nil || out[1].Attempts != 1 || broken.Load() != 1 {
		t.Fatalf("broken: %v attempts=%d", out[1].Err, out[1].Attempts)
	}
	if !errors.Is(out[2].Err, errInfra) || out[2].Attempts != 3 {
		t.Fatalf("always: %v attempts=%d", out[2].Err, out[2].Attempts)
	}
	if s.Stats().Retries != 4 {
		t.Fatalf("retries %d", s.Stats().Retries)
	}
}

func TestTimeoutCancelsJob(t *testing.T) {
	jobs := []Job{{ID: "slow", Need: Need{1, 1}, Timeout: 20 * time.Millisecond, Run: func(ctx context.Context, _ int) error {
		<-ctx.Done()
		return ctx.Err()
	}}}
	start := time.Now()
	out := (&Scheduler{Capacity: Capacity{MemoryMiB: 1, MilliCPU: 1}}).Run(context.Background(), jobs)
	if !errors.Is(out[0].Err, context.DeadlineExceeded) {
		t.Fatalf("got %v", out[0].Err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("timeout not enforced")
	}
}

func TestCancelStopsQueuedJobs(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var ran atomic.Int32
	var jobs []Job
	for i := range 20 {
		jobs = append(jobs, Job{ID: fmt.Sprint(i), Need: Need{1, 1}, Run: func(ctx context.Context, _ int) error {
			if ran.Add(1) == 1 {
				cancel()
			}
			<-ctx.Done()
			return ctx.Err()
		}})
	}
	out := (&Scheduler{Capacity: Capacity{MemoryMiB: 2, MilliCPU: 2}}).Run(ctx, jobs)
	if ran.Load() > 2 {
		t.Fatalf("%d jobs started after cancel", ran.Load())
	}
	for _, o := range out {
		if !errors.Is(o.Err, context.Canceled) {
			t.Fatalf("%s: %v", o.ID, o.Err)
		}
	}
}

func TestPanicBecomesError(t *testing.T) {
	out := (&Scheduler{Capacity: Capacity{MemoryMiB: 1, MilliCPU: 1}}).Run(context.Background(),
		[]Job{{ID: "p", Need: Need{1, 1}, Run: func(context.Context, int) error { panic("boom") }}})
	if out[0].Err == nil {
		t.Fatal("panic swallowed")
	}
}

func TestOnDoneCalledOncePerJob(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	s := &Scheduler{Capacity: Capacity{MemoryMiB: 4, MilliCPU: 4}, MaxAttempts: 2,
		Retryable: func(error) bool { return true },
		OnDone: func(o Outcome) {
			mu.Lock()
			seen[o.ID]++
			mu.Unlock()
		}}
	jobs := jobsFor(&tracker{}, 10, Need{1, 1}, 0)
	jobs = append(jobs, Job{ID: "fails", Need: Need{1, 1}, Run: func(context.Context, int) error { return errInfra }},
		Job{ID: "huge", Need: Need{100, 1}})
	s.Run(context.Background(), jobs)
	if len(seen) != 12 {
		t.Fatalf("seen %d jobs", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("%s done %d times", id, n)
		}
	}
}

func TestEmpty(t *testing.T) {
	if out := (&Scheduler{}).Run(context.Background(), nil); len(out) != 0 {
		t.Fatal(out)
	}
}
