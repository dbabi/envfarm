package episode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"envfarm/internal/fakemodel"
	"envfarm/internal/runtime"
	"envfarm/internal/snapshot"
	"envfarm/internal/tape"
)

func env(p runtime.Process, key string) string {
	for _, e := range p.Env {
		if v, ok := strings.CutPrefix(e, key+"="); ok {
			return v
		}
	}
	return ""
}

// fakePolicy mimics tasks/fixtest/policy/policy.py: ask the model for a patch through the socket, apply it, log.
func fakePolicy(ctx context.Context, root string, p runtime.Process) (int, error) {
	switch env(p, "EF_SEED") {
	case "666":
		<-ctx.Done() // a policy that never finishes
		return 0, nil
	case "667":
		// A policy that removes its workspace: the digest can't be taken, and that is the episode's result.
		return 0, os.RemoveAll(filepath.Join(root, "work", "repo"))
	case "668":
		fmt.Fprintln(p.Stdout, "BREAK-GRADER")
	}
	sock := filepath.Join(p.Mounts[0].Source, "model.sock")
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	src, err := os.ReadFile(filepath.Join(root, "work", "repo", "stats.py"))
	if err != nil {
		return 0, err
	}
	steps := 2
	if env(p, "EF_SEED") == "669" {
		steps = 50 // more requests than the tape limit allows
	}
	for step := range steps {
		body := fmt.Sprintf(`{"seed":%s,"step":%d,"source":%q}`, env(p, "EF_SEED"), step, src)
		resp, err := client.Post("http://model/v1/complete", "application/json", strings.NewReader(body))
		if err != nil {
			return 1, nil
		}
		var r fakemodel.Response
		json.NewDecoder(resp.Body).Decode(&r)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			fmt.Fprintf(p.Stdout, `{"event":"model-error","status":%d}`+"\n", resp.StatusCode)
			return 2, nil
		}
		src = bytes.Replace(src, []byte(r.Patch.Find), []byte(r.Patch.Replace), 1)
		fmt.Fprintf(p.Stdout, `{"event":"patch","id":%q,"created":%d}`+"\n", r.ID, r.Created)
	}
	return 0, os.WriteFile(filepath.Join(root, "work", "repo", "stats.py"), src, 0o644)
}

func fakeGrader(_ context.Context, root string, p runtime.Process) (int, error) {
	if p.Mounts[0].Target != "/grader" || !p.Mounts[0].ReadOnly {
		return 1, errors.New("grader not mounted read-only")
	}
	if env(p, "HOME") != "/tmp" || env(p, "PYTHONNOUSERSITE") != "1" {
		return 1, errors.New("grader environment can be steered from /work")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "work", "repo", "stats.py")); bytes.Contains(b, []byte("BREAK")) {
		return 0, nil
	}
	src, _ := os.ReadFile(filepath.Join(root, "work", "repo", "stats.py"))
	passed := 0
	if bytes.Contains(src, []byte("good")) {
		passed = 2
	}
	fmt.Fprintf(p.Stdout, "noise\n{\"passed\":%d,\"total\":2}\n", passed)
	return 0, nil
}

type fixture struct {
	rt    *runtime.Fake
	model *fakemodel.Model
	srv   *httptest.Server
	snap  snapshot.Snapshot
	task  *Task
	tapes string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "work", "repo"), 0o755)
	os.WriteFile(filepath.Join(root, "work", "repo", "stats.py"), []byte("bug\n"), 0o644)
	snap, err := snapshot.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	model := &fakemodel.Model{Candidates: []fakemodel.Patch{
		{ID: "good", Find: "bug", Replace: "good"}, {ID: "bad", Find: "bug", Replace: "worse"}}}
	srv := httptest.NewServer(model)
	t.Cleanup(srv.Close)
	task := &Task{Name: "fake", Policy: []string{"policy"}, Grader: []string{"grader"}, MaxSteps: 2,
		Timeout: Duration(5 * time.Second), GradeTimeout: Duration(5 * time.Second), CPUBudget: Duration(time.Second),
		GradeCPUBudget: Duration(time.Second), UID: 10000, Dir: t.TempDir()}
	task.Limits.MemoryMiB, task.Limits.MilliCPU, task.Limits.Pids, task.Limits.DiskMiB = 64, 250, 32, 16
	return &fixture{
		rt:    &runtime.Fake{Dir: t.TempDir(), Programs: map[string]runtime.Program{"policy": fakePolicy, "grader": fakeGrader}},
		model: model, srv: srv, snap: snap, task: task, tapes: t.TempDir(),
	}
}

func (f *fixture) runner(t *testing.T, mode Mode) *Runner {
	sock, err := os.MkdirTemp("", "efs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sock) })
	return &Runner{Runtime: f.rt, Task: f.task, Snapshot: f.snap, Mode: mode, TapeDir: f.tapes,
		Upstream: http.DefaultTransport, Target: f.srv.URL, SockDir: sock, RunID: "t"}
}

func run(t *testing.T, rn *Runner, seed int64) *Result {
	t.Helper()
	r, err := rn.Run(context.Background(), seed, 1)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRecordThenReplayIsDeterministic(t *testing.T) {
	f := newFixture(t)
	for seed := range int64(8) {
		rec := run(t, f.runner(t, Record), seed)
		if rec.Outcome != OK || rec.TapeHits != 2 || rec.Total != 2 {
			t.Fatalf("record seed %d: %+v", seed, rec)
		}
		calls := f.model.Calls()
		for range 3 {
			rep := run(t, f.runner(t, Replay), seed)
			if rep.Digest != rec.Digest {
				t.Fatalf("seed %d: replay %s != record %s\n%s\n%s", seed, rep.Digest, rec.Digest, rep.Trajectory, rec.Trajectory)
			}
			if rep.TapeMisses != 0 || rep.TapeHits != 2 || rep.Score != rec.Score {
				t.Fatalf("seed %d: %+v", seed, rep)
			}
		}
		if f.model.Calls() != calls {
			t.Fatal("replay contacted the model")
		}
	}
	if f.rt.Alive() != 0 {
		t.Fatalf("%d sandboxes leaked", f.rt.Alive())
	}
}

func TestLiveRunsDiffer(t *testing.T) {
	f := newFixture(t)
	f.model.Rand = rand.New(rand.NewPCG(9, 9))
	a := run(t, f.runner(t, Live), 1)
	for range 10 {
		if b := run(t, f.runner(t, Live), 1); b.Digest != a.Digest {
			return
		}
	}
	t.Fatal("same seed, live model: expected the results to differ at least once")
}

func TestScoresComeFromGrader(t *testing.T) {
	f := newFixture(t)
	f.model.Candidates = f.model.Candidates[:1] // only the good patch
	if r := run(t, f.runner(t, Live), 3); r.Score != 1 || r.Passed != 2 || r.Steps != 2 {
		t.Fatalf("%+v", r)
	}
	f.model.Candidates = []fakemodel.Patch{{ID: "bad", Find: "bug", Replace: "worse"}}
	if r := run(t, f.runner(t, Live), 3); r.Score != 0 || r.Total != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestTamperedTapeIsAMiss(t *testing.T) {
	f := newFixture(t)
	run(t, f.runner(t, Record), 5)
	rn := f.runner(t, Replay)
	tp, _ := tape.Load(rn.TapePath(5))
	tp.Interactions = tp.Interactions[:1]
	tp.Save(rn.TapePath(5))
	r := run(t, rn, 5)
	if r.Outcome != TapeMiss || r.TapeMisses != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestReplayWithoutTapeFails(t *testing.T) {
	f := newFixture(t)
	if _, err := f.runner(t, Replay).Run(context.Background(), 77, 1); err == nil || errors.Is(err, runtime.ErrInfra) {
		t.Fatalf("got %v", err)
	}
}

func TestBudgetsAreOutcomes(t *testing.T) {
	f := newFixture(t)
	f.task.CPUBudget = Duration(30 * time.Millisecond)
	if r := run(t, f.runner(t, Live), 666); r.Outcome != CPUBudget {
		t.Fatalf("cpu: %+v", r)
	}
	f.task.CPUBudget, f.task.Timeout = Duration(time.Second), Duration(30*time.Millisecond)
	if r := run(t, f.runner(t, Live), 666); r.Outcome != Timeout {
		t.Fatalf("wall: %+v", r)
	}
}

func TestForkFailureIsInfra(t *testing.T) {
	f := newFixture(t)
	f.rt.FailForks.Store(1)
	if _, err := f.runner(t, Live).Run(context.Background(), 1, 1); !errors.Is(err, runtime.ErrInfra) {
		t.Fatalf("got %v", err)
	}
	if r := run(t, f.runner(t, Live), 1); r.Outcome != OK {
		t.Fatalf("second attempt %+v", r)
	}
}

func TestBudgetOutcomesScoreZeroWithAFixedDigest(t *testing.T) {
	a := Result{Task: "t", Seed: 1, Outcome: CPUBudget, TrajectoryDigest: "a", WorkspaceDigest: "a", Steps: 1}
	b := Result{Task: "t", Seed: 1, Outcome: CPUBudget, TrajectoryDigest: "b", WorkspaceDigest: "b", Steps: 3}
	if a.ComputeDigest() != b.ComputeDigest() {
		t.Fatal("where the kill landed changed a budget outcome's digest")
	}
	b.Outcome = Timeout
	if a.ComputeDigest() == b.ComputeDigest() {
		t.Fatal("outcome not in the digest")
	}
	f := newFixture(t)
	f.task.CPUBudget = Duration(30 * time.Millisecond)
	r := run(t, f.runner(t, Live), 666)
	if r.Outcome != CPUBudget || r.Score != 0 || r.Phases.Grade != 0 {
		t.Fatalf("budget-killed episode graded: %+v", r)
	}
}

func TestUndigestibleWorkspaceIsAResult(t *testing.T) {
	f := newFixture(t)
	r, err := f.runner(t, Live).Run(context.Background(), 667, 1)
	if err != nil {
		t.Fatalf("policy-made state became a runtime error: %v", err)
	}
	if !strings.HasPrefix(r.WorkspaceDigest, "unreadable:") {
		t.Fatalf("%+v", r)
	}
}

func TestBrokenGraderIsAnOutcome(t *testing.T) {
	f := newFixture(t)
	f.model.Candidates = []fakemodel.Patch{{ID: "break", Find: "bug", Replace: "BREAK"}}
	if r := run(t, f.runner(t, Live), 3); r.Outcome != GraderError || r.Error == "" {
		t.Fatalf("%+v", r)
	}
}

func TestTapeFullIsABudgetOutcomeOnBothSides(t *testing.T) {
	f := newFixture(t)
	lim := tape.Limits{Interactions: 5, Bytes: 1 << 20}
	rn := f.runner(t, Record)
	rn.TapeLimits = lim
	rec := run(t, rn, 669)
	rp := f.runner(t, Replay)
	rp.TapeLimits = lim
	rep := run(t, rp, 669)
	if rec.Outcome != TapeFull || rep.Outcome != TapeFull || rec.Digest != rep.Digest {
		t.Fatalf("record %s replay %s", rec.Outcome, rep.Outcome)
	}
}

func TestInterruptedRunLeavesNoResultOrTape(t *testing.T) {
	f := newFixture(t)
	rn := f.runner(t, Record)
	ctx, cancel := context.WithCancelCause(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel(errors.New("SIGTERM")) }()
	r, err := rn.Run(ctx, 666, 1)
	if err == nil || r != nil || errors.Is(err, runtime.ErrInfra) {
		t.Fatalf("got %+v %v", r, err)
	}
	if _, err := os.Stat(rn.TapePath(666)); !os.IsNotExist(err) {
		t.Fatal("interrupted run saved a tape")
	}
	if f.rt.Alive() != 0 {
		t.Fatal("sandbox left open")
	}
}

func TestSocketIsPrivateToTheSandbox(t *testing.T) {
	f := newFixture(t)
	rn := f.runner(t, Live)
	dir, err := rn.socketDir("x")
	if err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(dir)
	pi, _ := os.Stat(rn.SockDir)
	if fi.Mode().Perm() != 0o710 || pi.Mode().Perm()&0o044 != 0 {
		t.Fatalf("socket dir %v, parent %v", fi.Mode(), pi.Mode())
	}
	sock := filepath.Join(dir, "model.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if err := rn.ownBySandbox(sock, 0o600); err != nil {
		t.Fatal(err)
	}
	if si, _ := os.Lstat(sock); si.Mode().Perm() != 0o600 {
		t.Fatalf("socket %v", si.Mode())
	}
}

func TestDigestCoversDeterministicFieldsOnly(t *testing.T) {
	r := Result{Task: "t", Seed: 1, Score: 0.5}
	d := r.ComputeDigest()
	r.Attempt, r.Runtime, r.Phases.Total, r.Usage.CPUMillis = 3, "runsc", 99, 7
	if r.ComputeDigest() != d {
		t.Fatal("run details changed the digest")
	}
	for _, mutate := range []func(*Result){
		func(r *Result) { r.Seed = 2 },
		func(r *Result) { r.Steps = 9 },
		func(r *Result) { r.PolicyExit = 1 },
		func(r *Result) { r.Score = 1 },
		func(r *Result) { r.Snapshot = "x" },
		func(r *Result) { r.TrajectoryDigest = "x" },
		func(r *Result) { r.WorkspaceDigest = "x" },
		func(r *Result) { r.TapeDigest = "x" },
		func(r *Result) { r.Outcome = PolicyError },
	} {
		c := r
		mutate(&c)
		if c.ComputeDigest() == d {
			t.Fatal("deterministic field not in digest")
		}
	}
}

func TestParseGrade(t *testing.T) {
	for in, ok := range map[string]bool{
		"x\n{\"passed\":1,\"total\":2}\n":                      true,
		"{\"passed\":0,\"total\":9,\"error\":\"SyntaxError\"}": true,
		"{\"passed\":0,\"total\":9,\"grader_error\":true}":     false,
		"":                            false,
		"{\"passed\":3,\"total\":2}":  false,
		"{\"passed\":-1,\"total\":2}": false,
		"garbage":                     false,
	} {
		if _, err := parseGrade([]byte(in)); (err == nil) != ok {
			t.Errorf("%q: %v", in, err)
		}
	}
}

func TestOutcomeOrder(t *testing.T) {
	if outcome(runtime.Exit{TimedOut: true, Code: 137}, runtime.Usage{OOMKills: 1}, 1, true) != Timeout {
		t.Fatal("timeout first")
	}
	if outcome(runtime.Exit{CPUExceeded: true, Code: 137}, runtime.Usage{}, 0, false) != CPUBudget {
		t.Fatal("cpu budget")
	}
	if outcome(runtime.Exit{Code: 137}, runtime.Usage{OOMKills: 1}, 0, false) != OOM {
		t.Fatal("oom")
	}
	if outcome(runtime.Exit{}, runtime.Usage{}, 1, true) != TapeMiss || outcome(runtime.Exit{Code: 1}, runtime.Usage{}, 0, true) != GraderError {
		t.Fatal("miss, grader")
	}
	if outcome(runtime.Exit{Code: 1}, runtime.Usage{}, 0, false) != PolicyError || outcome(runtime.Exit{}, runtime.Usage{}, 0, false) != OK {
		t.Fatal("exit")
	}
}

func TestLoadTask(t *testing.T) {
	task, err := LoadTask("../../tasks/fixtest")
	if err != nil {
		t.Fatal(err)
	}
	if task.Name != "fixtest" || time.Duration(task.CPUBudget) != 30*time.Second || task.RuntimeLimits().MemoryBytes != 64<<20 || task.RuntimeLimits().DiskBytes != 16<<20 {
		t.Fatalf("%+v", task)
	}
	bad := &Task{Name: "x", Policy: []string{"p"}, Grader: []string{"g"}, Timeout: 1, GradeTimeout: 1, CPUBudget: 1, GradeCPUBudget: 1}
	if err := bad.Validate(); err == nil {
		t.Fatal("task without limits or uid accepted")
	}
	good := *task
	for _, mutate := range []func(*Task){
		func(t *Task) { t.UID = 0 },
		func(t *Task) { t.UID = -1 },
		func(t *Task) { t.UID = 1 << 32 },
		func(t *Task) { t.Limits.MilliCPU = 5 },
	} {
		c := good
		mutate(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%+v accepted", c.Limits)
		}
	}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
}

// topLevelSpans are the phase spans (not the exec-internal ones prefixed policy:/grade:).
var topLevelSpans = map[string]bool{"setup": true, "fork": true, "exec:policy": true, "digest": true, "exec:grade": true, "close": true}

func TestSpansCoverEpisode(t *testing.T) {
	f := newFixture(t)
	f.model.Candidates = f.model.Candidates[:1] // the good patch, so the episode runs all phases
	r := run(t, f.runner(t, Live), 3)
	if len(r.Spans) == 0 {
		t.Fatal("no spans")
	}
	var covered float64
	last := int64(-1)
	for _, s := range r.Spans {
		if s.TsUS < last {
			t.Fatalf("spans not sorted by start: %+v", r.Spans)
		}
		last = s.TsUS
		if topLevelSpans[s.Name] {
			covered += float64(s.DurUS)
		}
	}
	// The top-level spans (setup..close) are contiguous, so they cover almost all of the episode's total. With the
	// fake runtime an episode is only microseconds, so fixed bookkeeping (usage reads, tape, outcome) is a variable
	// 5-10% and the threshold is loose; against the VM's millisecond execs it is under 1% and coverage is >=99%
	// (results/startup/, results/trace/).
	total := r.Phases.Total * 1000 // µs
	if covered < 0.8*total {
		t.Fatalf("top-level spans cover %.0f of %.0f us (%.1f%%)", covered, total, 100*covered/total)
	}
	if r.FirstLineMs <= 0 {
		t.Fatalf("no first-line time: %v", r.FirstLineMs)
	}
}

func TestRecordRefusesToOverwriteWithoutForce(t *testing.T) {
	f := newFixture(t)
	run(t, f.runner(t, Record), 5) // writes the tape for seed 5
	if _, err := f.runner(t, Record).Run(context.Background(), 5, 1); err == nil {
		t.Fatal("record overwrote an existing tape without -force")
	}
	rn := f.runner(t, Record)
	rn.Force = true
	if _, err := rn.Run(context.Background(), 5, 1); err != nil {
		t.Fatalf("record with -force: %v", err)
	}
}

func TestForgeTaskLoads(t *testing.T) {
	task, err := LoadTask("../../tasks/forge")
	if err != nil {
		t.Fatal(err)
	}
	if err := task.Validate(); err != nil {
		t.Fatal(err)
	}
	if task.Name != "forge" {
		t.Fatalf("name %q", task.Name)
	}
}
