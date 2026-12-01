// Command envfarm runs many isolated, reproducible episodes of an RL-style task.
//
//	envfarm run     -task tasks/fixtest -snapshot DIR -runtime runc -mode record -n 200 -out results/x
//	envfarm compare A/episodes.jsonl B/episodes.jsonl
//	envfarm digest  DIR
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"envfarm/internal/episode"
	"envfarm/internal/fakemodel"
	"envfarm/internal/report"
	"envfarm/internal/runlock"
	"envfarm/internal/runtime"
	"envfarm/internal/sched"
	"envfarm/internal/snapshot"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	// SIGTERM too: on either signal running episodes are cancelled and their sandboxes closed before exit.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal, stop catching: a second one kills envfarm at once (and leaves what SIGKILL leaves).
	context.AfterFunc(ctx, stop)
	var err error
	switch os.Args[1] {
	case "run":
		err = cmdRun(ctx, os.Args[2:])
	case "compare":
		err = cmdCompare(os.Args[2:])
	case "digest":
		err = cmdDigest(os.Args[2:])
	case "probe":
		err = cmdProbe(ctx, os.Args[2:])
	case "trace":
		err = cmdTrace(os.Args[2:])
	case "sweep":
		err = cmdSweep(os.Args[2:])
	case "reach":
		err = cmdReach(os.Args[2:])
	case "table":
		err = cmdTable(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "envfarm:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: envfarm run|compare|digest|probe|sweep|reach|trace|table [flags]")
	os.Exit(2)
}

// modelAddr is the stand-in model's listener. It binds 127.0.0.1 only, inside envfarm's port range (18160-18169).
const modelAddr = "127.0.0.1:18161"

// runsDir holds one lock per live run or probe; sweepSockDir holds each episode's socket directory.
const runsDir = "/run/envfarm/runs"
const sweepSockDir = "/run/envfarm/s"

// sweepThenLock cleans dead runs' leftovers, then takes token's run lock for the rest of the process. The caller
// defers the returned Release.
func sweepThenLock(rt *runtime.OCI, token string) (*runlock.Lock, error) {
	if c, err := rt.Sweep(runsDir, sweepSockDir); err != nil {
		fmt.Fprintf(os.Stderr, "sweep: %v\n", err)
	} else if (c != runtime.SweepCounts{}) {
		fmt.Fprintf(os.Stderr, "swept %+v\n", c)
	}
	lock, err := runlock.Acquire(runsDir, token)
	if err != nil {
		return nil, fmt.Errorf("run lock: %w", err)
	}
	return lock, nil
}

func cmdRun(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	taskDir := fs.String("task", "tasks/fixtest", "task directory")
	snapDir := fs.String("snapshot", "/var/lib/envfarm/snapshots/fixtest/rootfs", "snapshot root filesystem")
	rtName := fs.String("runtime", "runc", "runc, crun, runsc or runsc-kvm")
	mode := fs.String("mode", "replay", "live, record or replay")
	tapes := fs.String("tapes", "", "tape directory (default <task>/tapes)")
	n := fs.Int("n", 200, "episodes")
	seed0 := fs.Int64("seed0", 1, "first seed; episodes use seed0..seed0+n-1")
	slots := fs.Int("slots", 0, "max episodes running at once (0: memory and CPU decide)")
	capMem := fs.Int("capacity-mem", 4096, "MiB the scheduler may hand out")
	capCPU := fs.Int("capacity-cpu", goruntime.NumCPU()*1000, "milli-CPUs the scheduler may hand out (default: every core once)")
	attempts := fs.Int("attempts", 3, "attempts per episode on runtime failure")
	latency := fs.Duration("model-latency", 0, "added latency of the stand-in model")
	base := fs.String("base", "/var/lib/envfarm", "runtime state and sandboxes")
	out := fs.String("out", "", "output directory for episodes.jsonl and summary.{json,md}")
	force := fs.Bool("force", false, "overwrite existing tapes when recording")
	fs.Parse(args)

	task, err := episode.LoadTask(*taskDir)
	if err != nil {
		return err
	}
	t0 := time.Now()
	snap, err := snapshot.Open(*snapDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "snapshot %s (digest %.12s, %.0f ms)\n", snap.RootFS, snap.ID, ms(time.Since(t0)))
	rt, err := runtime.New(*rtName, *base)
	if err != nil {
		return err
	}
	token := runlock.Token("r")
	lock, err := sweepThenLock(rt, token)
	if err != nil {
		return err
	}
	defer lock.Release()
	if *tapes == "" {
		*tapes = filepath.Join(task.Dir, "tapes")
	}
	// Only recording creates the tape directory. Replay reads existing tapes and live keeps none, so neither needs a
	// writable tapes path: the forge task runs live from a read-only checkout, where its tapes directory can't be made.
	if episode.Mode(*mode) == episode.Record {
		if err := os.MkdirAll(*tapes, 0o755); err != nil {
			return err
		}
	}
	rn := &episode.Runner{Runtime: rt, Task: task, Snapshot: snap, Mode: episode.Mode(*mode), TapeDir: *tapes,
		SockDir: sweepSockDir, RunID: token, Force: *force}
	if rn.Mode != episode.Replay {
		model, err := fakemodel.Load(filepath.Join(task.Dir, "model.json"))
		if err != nil {
			return err
		}
		model.Latency = *latency
		ln, err := net.Listen("tcp", modelAddr)
		if err != nil {
			return err
		}
		srv := &http.Server{Handler: model, ReadHeaderTimeout: 5 * time.Second}
		go srv.Serve(ln)
		defer srv.Close()
		// The recorder only forwards origin-form paths, and this transport can only dial the model's address anyway.
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		rn.Upstream = &http.Transport{MaxIdleConnsPerHost: 64, Proxy: nil,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "tcp", modelAddr)
			}}
		rn.Target = "http://" + modelAddr
	}

	var (
		mu      sync.Mutex
		results = make([]*episode.Result, *n)
		errs    = make([]error, *n)
	)
	jobs := make([]sched.Job, *n)
	need := sched.Need{MemoryMiB: task.Limits.MemoryMiB, MilliCPU: task.Limits.MilliCPU}
	for i := range *n {
		seed := *seed0 + int64(i)
		jobs[i] = sched.Job{ID: fmt.Sprint(seed), Need: need,
			// The runner enforces the task's own timeouts; this one only catches a wedged runtime.
			Timeout: 3 * (time.Duration(task.Timeout) + time.Duration(task.GradeTimeout)),
			Run: func(ctx context.Context, attempt int) error {
				r, err := rn.Run(ctx, seed, attempt)
				mu.Lock()
				results[i], errs[i] = r, err
				mu.Unlock()
				return err
			}}
	}
	done := 0
	s := &sched.Scheduler{Capacity: sched.Capacity{MemoryMiB: *capMem, MilliCPU: *capCPU, Slots: *slots}, MaxAttempts: *attempts,
		Retryable: func(err error) bool { return errors.Is(err, runtime.ErrInfra) },
		OnDone: func(o sched.Outcome) {
			mu.Lock()
			done++
			if o.Err != nil {
				fmt.Fprintf(os.Stderr, "seed %s: %v\n", o.ID, o.Err)
			}
			if done%50 == 0 || done == *n {
				fmt.Fprintf(os.Stderr, "%d/%d done\n", done, *n)
			}
			mu.Unlock()
		}}
	start := time.Now()
	s.Run(ctx, jobs)
	wall := time.Since(start).Seconds()

	var ok []*episode.Result
	failed := 0
	for i, r := range results {
		if errs[i] != nil || r == nil {
			failed++
			continue
		}
		ok = append(ok, r)
	}
	sum := report.Summarize(ok, failed, wall)
	sum.Slots, sum.PeakRunning, sum.Retries = *slots, s.Stats().PeakRunning, s.Stats().Retries
	sum.Runtime, sum.Mode = rt.Name(), *mode
	row := report.TableHeader + sum.Row()
	fmt.Print(row)
	if *out != "" {
		if err := writeOut(*out, ok, sum, row); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d episodes failed", failed)
	}
	return nil
}

func writeOut(dir string, rs []*episode.Result, sum report.Summary, row string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(dir, "episodes.jsonl"))
	if err != nil {
		return err
	}
	if err := report.WriteJSONL(f, rs); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(sum, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "summary.json"), b, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "summary.md"), []byte(row), 0o644)
}

func cmdCompare(args []string) error {
	if len(args) != 2 {
		return errors.New("compare A.jsonl B.jsonl")
	}
	a, err := report.ReadJSONL(args[0])
	if err != nil {
		return err
	}
	b, err := report.ReadJSONL(args[1])
	if err != nil {
		return err
	}
	c := report.Compare(a, b)
	j, _ := json.Marshal(c)
	fmt.Println(string(j))
	if len(c.Different) > 0 {
		return fmt.Errorf("%d of %d seeds differ", len(c.Different), c.Common)
	}
	if c.Common == 0 {
		return errors.New("no seeds in common: nothing was compared")
	}
	if c.OnlyA > 0 || c.OnlyB > 0 {
		return fmt.Errorf("the runs cover different seeds: %d only in A, %d only in B", c.OnlyA, c.OnlyB)
	}
	return nil
}

func cmdDigest(args []string) error {
	if len(args) != 1 {
		return errors.New("digest DIR")
	}
	d, err := snapshot.Digest(args[0])
	if err != nil {
		return err
	}
	fmt.Println(d)
	return nil
}

// cmdTable prints the Markdown table for the summary.json files of finished runs, one row per run.
func cmdTable(paths []string) error {
	if len(paths) == 0 {
		return errors.New("usage: table RUN/summary.json [RUN/summary.json ...]")
	}
	out := "| run |" + report.TableHeader[1:]
	out = strings.Replace(out, "\n|---", "\n|---|---", 1)
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var s report.Summary
		if err := json.Unmarshal(b, &s); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		out += "| " + filepath.Base(filepath.Dir(p)) + " " + s.Row()
	}
	fmt.Print(out)
	return nil
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
