package episode

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"syscall"
	"time"

	"envfarm/internal/runtime"
	"envfarm/internal/snapshot"
	"envfarm/internal/tape"
)

// Mode says where the episode's network calls go.
type Mode string

const (
	// Live sends calls to the upstream and keeps nothing.
	Live Mode = "live"
	// Record sends calls to the upstream and saves the tape.
	Record Mode = "record"
	// Replay answers calls from a saved tape; the upstream is never contacted.
	Replay Mode = "replay"
)

// Outcomes.
const (
	OK          = "ok"
	Timeout     = "timeout"
	CPUBudget   = "cpu-budget"
	OOM         = "oom"
	TapeMiss    = "tape-miss"
	TapeFull    = "tape-full"
	GraderError = "grader-error"
	PolicyError = "policy-error"
)

// Runner runs episodes of one task.
type Runner struct {
	Runtime  runtime.Runtime
	Task     *Task
	Snapshot snapshot.Snapshot
	Mode     Mode
	// TapeDir holds one tape per seed.
	TapeDir string
	// Upstream is where Live and Record send calls (Target is its base URL).
	Upstream http.RoundTripper
	Target   string
	// SockDir holds the per-episode socket directories. Unix socket paths are capped at 108 bytes, so keep it short.
	SockDir string
	// RunID keeps sandbox names unique across runs.
	RunID string
	// MaxOutput caps the policy's captured stdout.
	MaxOutput int
	// TapeLimits caps each episode's traffic; zero means tape.DefaultLimits.
	TapeLimits tape.Limits
	// Force lets a record run overwrite an existing tape; without it, recording a seed that already has a tape is an
	// error, so a rerun can't silently replace the record the other results were measured against.
	Force bool
}

// Usage is what an episode consumed.
type Usage struct {
	CPUMillis    int64 `json:"cpu_ms"`
	PeakMemBytes int64 `json:"peak_mem_bytes"`
	PeakPids     int   `json:"peak_pids"`
	DiskBytes    int64 `json:"disk_bytes"`
	OOMKills     int   `json:"oom_kills"`
}

// Phases are wall-clock milliseconds per stage.
type Phases struct {
	Fork   float64 `json:"fork_ms"`
	Policy float64 `json:"policy_ms"`
	Grade  float64 `json:"grade_ms"`
	Close  float64 `json:"close_ms"`
	Total  float64 `json:"total_ms"`
}

// TraceSpan is one step of an episode, as microsecond offsets from the episode's start, for `envfarm trace`. Not in
// the result digest.
type TraceSpan struct {
	Name  string `json:"name"`
	TsUS  int64  `json:"ts_us"`
	DurUS int64  `json:"dur_us"`
}

// Result is one scored episode. The fields above Digest are deterministic for a given (task, snapshot, seed, tape);
// the ones below describe this particular run.
type Result struct {
	Task             string  `json:"task"`
	Snapshot         string  `json:"snapshot"`
	Seed             int64   `json:"seed"`
	Outcome          string  `json:"outcome"`
	PolicyExit       int     `json:"policy_exit"`
	Score            float64 `json:"score"`
	Passed           int     `json:"passed"`
	Total            int     `json:"total"`
	Steps            int     `json:"steps"`
	TrajectoryDigest string  `json:"trajectory_digest"`
	WorkspaceDigest  string  `json:"workspace_digest"`
	TapeDigest       string  `json:"tape_digest"`
	Digest           string  `json:"digest"`

	Runtime        string      `json:"runtime"`
	Mode           Mode        `json:"mode"`
	Attempt        int         `json:"attempt"`
	TapeHits       int         `json:"tape_hits"`
	TapeMisses     int         `json:"tape_misses"`
	Usage          Usage       `json:"usage"`
	Phases         Phases      `json:"phases"`
	FirstLineMs    float64     `json:"first_line_ms"`    // policy spawn to its first trajectory byte
	RuntimeStartMs float64     `json:"runtime_start_ms"` // policy exec: runtime spawn to the container running
	Spans          []TraceSpan `json:"spans,omitempty"`
	Trajectory     string      `json:"trajectory,omitempty"`
	Error          string      `json:"error,omitempty"`
}

// budgetOutcome reports whether an outcome means a budget stopped the episode. Where the kill lands varies with the
// host, so these results are scored 0 and their digest leaves out everything after the kill.
func budgetOutcome(o string) bool {
	return o == Timeout || o == CPUBudget || o == OOM || o == TapeFull
}

// ComputeDigest hashes the deterministic fields. For a budget outcome that is the task, snapshot, seed and outcome:
// the trajectory, workspace and tape depend on when the kill landed.
func (r *Result) ComputeDigest() string {
	fields := []any{r.Task, r.Snapshot, r.Seed, r.Outcome}
	if !budgetOutcome(r.Outcome) {
		fields = append(fields, r.PolicyExit, r.Score, r.Passed, r.Total, r.Steps, r.TrajectoryDigest, r.WorkspaceDigest, r.TapeDigest)
	}
	b, _ := json.Marshal(fields)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// TapePath is where the tape for seed lives.
func (rn *Runner) TapePath(seed int64) string {
	return filepath.Join(rn.TapeDir, fmt.Sprintf("seed-%d.json", seed))
}

// Run runs the episode for seed. Errors wrap runtime.ErrInfra when the runtime failed and a retry may help. If ctx
// ends (the run was interrupted), Run returns ctx's error and no result, and saves no tape.
func (rn *Runner) Run(ctx context.Context, seed int64, attempt int) (*Result, error) {
	start := time.Now()
	res := &Result{Task: rn.Task.Name, Snapshot: rn.Snapshot.ID, Seed: seed, Runtime: rn.Runtime.Name(), Mode: rn.Mode, Attempt: attempt}
	id := fmt.Sprintf("%s-%d-%d", rn.RunID, seed, attempt)

	var (
		handler  http.Handler
		recorder *tape.Recorder
		replayer *tape.Replayer
		replayed *tape.Tape
	)
	switch rn.Mode {
	case Replay:
		t, err := tape.LoadLimited(rn.TapePath(seed), maxTapeBytes(rn.TapeLimits))
		if err != nil {
			return nil, fmt.Errorf("replay seed %d: %w", seed, err)
		}
		replayed = t
		replayer = tape.NewReplayer(t)
		replayer.Limits = rn.TapeLimits
		handler = replayer
	case Record, Live:
		// Fail before running a whole episode if recording would overwrite a tape the caller didn't force.
		if rn.Mode == Record && !rn.Force {
			if _, err := os.Stat(rn.TapePath(seed)); err == nil {
				return nil, fmt.Errorf("tape %s exists; pass -force to overwrite", rn.TapePath(seed))
			} else if !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		recorder = &tape.Recorder{Upstream: rn.Upstream, Target: rn.Target, Limits: rn.TapeLimits}
		handler = recorder
	default:
		return nil, fmt.Errorf("mode %q", rn.Mode)
	}
	sockDir, err := rn.socketDir(id)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(sockDir)
	sockPath := filepath.Join(sockDir, "model.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("%w: listen %s: %v", runtime.ErrInfra, sockPath, err)
	}
	// Only the sandbox's uid may connect: the socket is its, 0600, in a directory it can enter but not write.
	if err := rn.ownBySandbox(sockPath, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	// The server is the episode's whole network. MaxHeaderBytes bounds what one connection makes the host hold
	// before the tape's own limits apply, and the general OPTIONS * handler would answer with the host's Date. No
	// read-header or idle timeout: any wall-clock deadline is a host clock the policy could see fire in one run and
	// not the next. A stuck connection instead holds one of the handler's 16 in-flight slots until the policy Exec
	// ends, when srv.Close() tears every connection down; MaxHeaderBytes bounds what it can buffer meanwhile.
	srv := &http.Server{Handler: handler, MaxHeaderBytes: 8 << 10, DisableGeneralOptionsHandler: true}
	go srv.Serve(ln)
	defer srv.Close()

	var rspans []runtime.Span // absolute; converted to offsets at the end
	t0 := time.Now()
	sb, err := rn.Runtime.Fork(ctx, rn.Snapshot, id, rn.Task.RuntimeLimits())
	if err != nil {
		return nil, err
	}
	forkEnd := time.Now()
	res.Phases.Fork = ms(forkEnd.Sub(t0))
	rspans = append(rspans, runtime.Span{Name: "setup", Start: start, End: t0})
	rspans = append(rspans, runtime.Span{Name: "fork", Start: t0, End: forkEnd})
	rspans = append(rspans, sb.ForkSpans()...)
	closed := false
	closeSB := func() error {
		if closed {
			return nil
		}
		closed = true
		t := time.Now()
		err := sb.Close()
		res.Phases.Close = ms(time.Since(t))
		rspans = append(rspans, runtime.Span{Name: "close", Start: t, End: time.Now()})
		return err
	}
	defer closeSB()

	maxOut := rn.MaxOutput
	if maxOut == 0 {
		maxOut = 256 << 10
	}
	out := &runtime.Capped{Max: maxOut}
	t1 := time.Now()
	pexit, err := sb.Exec(ctx, runtime.Process{
		Args: rn.Task.Policy, Cwd: "/work", UID: rn.Task.UID, GID: rn.Task.UID,
		Env: runtime.Env("EF_SEED="+strconv.FormatInt(seed, 10), "EF_MAX_STEPS="+strconv.Itoa(rn.Task.MaxSteps),
			"EF_MODEL_SOCK=/run/envfarm/model.sock"),
		// The task brings its own policy, bind-mounted read-only at /opt/envfarm, so a task needs no snapshot of its
		// own; fixtest's mounted policy is byte for byte the copy baked into the snapshot there.
		Mounts: []runtime.Mount{
			{Source: sockDir, Target: "/run/envfarm", ReadOnly: true},
			{Source: filepath.Join(rn.Task.Dir, "policy"), Target: "/opt/envfarm", ReadOnly: true},
		},
		Timeout:  time.Duration(rn.Task.Timeout),
		CPULimit: time.Duration(rn.Task.CPUBudget),
		Stdout:   out,
	})
	if err := interrupted(ctx, err); err != nil {
		return nil, err
	}
	policyEnd := time.Now()
	res.Phases.Policy = ms(policyEnd.Sub(t1))
	rspans = append(rspans, runtime.Span{Name: "exec:policy", Start: t1, End: policyEnd})
	rspans = appendExecSpans(rspans, "policy", pexit.Spans)
	if !pexit.FirstByte.IsZero() {
		res.FirstLineMs = ms(pexit.FirstByte.Sub(t1))
	}
	res.RuntimeStartMs = spanMs(pexit.Spans, "exec:spawn")
	res.PolicyExit = pexit.Code
	traj := out.Bytes()
	res.Trajectory = string(traj)
	res.TrajectoryDigest = sum(traj)
	res.Steps = countSteps(traj)
	srv.Close()

	pu, err := sb.Usage()
	if err != nil {
		return nil, fmt.Errorf("%w: usage: %v", runtime.ErrInfra, err)
	}
	full := (recorder != nil && recorder.Full()) || (replayer != nil && replayer.Full())
	switch {
	case pexit.TimedOut:
		res.Outcome = Timeout
	case pexit.CPUExceeded:
		res.Outcome = CPUBudget
	case pu.OOMKills > 0:
		res.Outcome = OOM
	case full:
		res.Outcome = TapeFull
	}

	graderFailed := false
	if !budgetOutcome(res.Outcome) {
		td := time.Now()
		res.WorkspaceDigest, err = workspaceDigest(filepath.Join(sb.Root(), "work", "repo"), rn.Task.RuntimeLimits().DiskBytes)
		if err != nil {
			return nil, err
		}
		rspans = append(rspans, runtime.Span{Name: "digest", Start: td, End: time.Now()})
		t2 := time.Now()
		gout := &runtime.Tail{Max: 64 << 10}
		gexit, err := sb.Exec(ctx, runtime.Process{
			Args: rn.Task.Grader, Cwd: "/work", UID: rn.Task.UID, GID: rn.Task.UID,
			// HOME outside the policy's /work and no user site: the policy must not be able to plant code that the
			// grader's interpreter loads (a .pth file, a usercustomize module).
			Env:      runtime.Env("HOME=/tmp", "PYTHONNOUSERSITE=1"),
			Mounts:   []runtime.Mount{{Source: filepath.Join(rn.Task.Dir, "grader"), Target: "/grader", ReadOnly: true}},
			Timeout:  time.Duration(rn.Task.GradeTimeout),
			CPULimit: time.Duration(rn.Task.GradeCPUBudget),
			Stdout:   gout,
		})
		if err := interrupted(ctx, err); err != nil {
			return nil, err
		}
		gradeEnd := time.Now()
		res.Phases.Grade = ms(gradeEnd.Sub(t2))
		rspans = append(rspans, runtime.Span{Name: "exec:grade", Start: t2, End: gradeEnd})
		rspans = appendExecSpans(rspans, "grade", gexit.Spans)
		if g, err := parseGrade(gout.Bytes()); err == nil && !gexit.TimedOut && !gexit.CPUExceeded {
			res.Passed, res.Total = g.Passed, g.Total
			if g.Total > 0 {
				res.Score = float64(g.Passed) / float64(g.Total)
			}
		} else {
			graderFailed = true
			res.Error = fmt.Sprintf("grader: exit %d timed_out=%v cpu_exceeded=%v: %v", gexit.Code, gexit.TimedOut, gexit.CPUExceeded, err)
		}
	}

	u, err := sb.Usage()
	if err != nil {
		return nil, fmt.Errorf("%w: usage: %v", runtime.ErrInfra, err)
	}
	res.Usage = Usage{CPUMillis: u.CPU.Milliseconds(), PeakMemBytes: u.PeakMemory, PeakPids: u.PeakPids, DiskBytes: u.DiskBytes, OOMKills: u.OOMKills}

	switch {
	case recorder != nil:
		t := recorder.Tape()
		res.TapeDigest = t.Digest()
		res.TapeHits = len(t.Interactions)
		// An interrupted run must not overwrite a seed's tape with a partial one.
		if err := ctx.Err(); err != nil {
			return nil, context.Cause(ctx)
		}
		if rn.Mode == Record {
			if err := t.Save(rn.TapePath(seed)); err != nil {
				return nil, fmt.Errorf("save tape: %w", err)
			}
		}
	case replayer != nil:
		res.TapeDigest = replayed.Digest()
		res.TapeHits, res.TapeMisses = replayer.Stats()
	}

	if res.Outcome == "" {
		res.Outcome = outcome(pexit, u, res.TapeMisses, graderFailed)
	}
	if budgetOutcome(res.Outcome) {
		res.Score, res.Passed = 0, 0
	}
	if err := closeSB(); err != nil {
		return nil, fmt.Errorf("%w: close: %v", runtime.ErrInfra, err)
	}
	res.Phases.Total = ms(time.Since(start))
	res.Spans = toTraceSpans(start, rspans)
	res.Digest = res.ComputeDigest()
	return res, nil
}

// appendExecSpans adds an exec's internal spans under a prefix (policy / grade).
func appendExecSpans(dst []runtime.Span, prefix string, spans []runtime.Span) []runtime.Span {
	for _, s := range spans {
		dst = append(dst, runtime.Span{Name: prefix + ":" + s.Name, Start: s.Start, End: s.End})
	}
	return dst
}

// spanMs returns the duration in ms of the first span named name, or 0.
func spanMs(spans []runtime.Span, name string) float64 {
	for _, s := range spans {
		if s.Name == name {
			return ms(s.End.Sub(s.Start))
		}
	}
	return 0
}

// toTraceSpans converts absolute spans to microsecond offsets from start, sorted by start, dropping zero-time ones.
func toTraceSpans(start time.Time, spans []runtime.Span) []TraceSpan {
	var out []TraceSpan
	for _, s := range spans {
		if s.Start.IsZero() || s.End.IsZero() || s.End.Before(s.Start) {
			continue
		}
		out = append(out, TraceSpan{Name: s.Name, TsUS: s.Start.Sub(start).Microseconds(), DurUS: s.End.Sub(s.Start).Microseconds()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TsUS < out[j].TsUS })
	return out
}

// interrupted turns an Exec error into Run's error, preferring the run's own cancellation when ctx has ended.
func interrupted(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// socketDir makes the episode's socket directory under a parent only root can enter. The parent is 0700 root-owned,
// so a host process running as a sandbox's uid can reach no episode's socket. The directory itself stays root's: mode
// 0710 with the sandbox's gid as its group, so the sandbox can reach the socket (the directory is bind-mounted into
// it) but can't create files on the host's /run (outside its disk cap) or swap the socket for a symlink before root
// sets its owner.
func (rn *Runner) socketDir(id string) (string, error) {
	if err := os.MkdirAll(rn.SockDir, 0o700); err != nil {
		return "", fmt.Errorf("%w: %v", runtime.ErrInfra, err)
	}
	if os.Geteuid() == 0 {
		if err := os.Lchown(rn.SockDir, 0, 0); err != nil {
			return "", fmt.Errorf("%w: %v", runtime.ErrInfra, err)
		}
	}
	// Tighten a parent left looser by an older run, and undo MkdirAll's umask.
	if err := os.Chmod(rn.SockDir, 0o700); err != nil {
		return "", fmt.Errorf("%w: %v", runtime.ErrInfra, err)
	}
	dir := filepath.Join(rn.SockDir, id)
	if err := os.Mkdir(dir, 0o710); err != nil {
		return "", fmt.Errorf("%w: %v", runtime.ErrInfra, err)
	}
	if os.Geteuid() == 0 {
		if err := os.Lchown(dir, 0, rn.Task.UID); err != nil {
			os.RemoveAll(dir)
			return "", fmt.Errorf("%w: %v", runtime.ErrInfra, err)
		}
	}
	if err := os.Chmod(dir, 0o710); err != nil {
		os.RemoveAll(dir)
		return "", fmt.Errorf("%w: %v", runtime.ErrInfra, err)
	}
	return dir, nil
}

// ownBySandbox gives path (which only root can have created: its directory isn't the sandbox's to write) to the
// task's uid with mode. Unprivileged (tests with the fake runtime) it only sets mode: there the sandbox runs as the
// caller anyway.
func (rn *Runner) ownBySandbox(path string, mode os.FileMode) error {
	if os.Geteuid() == 0 {
		if err := os.Lchown(path, rn.Task.UID, rn.Task.UID); err != nil {
			return fmt.Errorf("%w: %v", runtime.ErrInfra, err)
		}
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("%w: %v", runtime.ErrInfra, err)
	}
	return nil
}

// maxWorkspaceDepth bounds the directory nesting the workspace digest walks, independent of the file count (which
// the tmpfs inode cap already bounds). Past it the digest is a result, not a failure.
const maxWorkspaceDepth = 64

// maxTapeBytes is how large a tape LoadLimited accepts for these limits: the metered body bytes, times three for
// base64 and JSON overhead, plus per-interaction slack, so the recorder never writes a tape its own replay refuses.
func maxTapeBytes(lim tape.Limits) int64 {
	if lim == (tape.Limits{}) {
		lim = tape.DefaultLimits
	}
	return 3*lim.Bytes + int64(lim.Interactions)*1024 + 1<<20
}

// workspacePaths bounds how many paths the workspace digest walks. It stays above the tmpfs inode cap
// (DiskBytes/512 in the runtime), so an in-budget workspace never digests as unreadable: DiskBytes/256 is twice the
// inode allotment, with a floor for a sandbox that set no disk cap.
func workspacePaths(diskBytes int64) int {
	if n := diskBytes/256 + 4096; n > 50000 {
		return int(n)
	}
	return 50000
}

// workspaceDigest digests the workspace. A workspace the policy made undigestible (removed, nested past PATH_MAX,
// a symlink loop at the root, or more paths or depth than the caps) is part of the episode's result, not a runtime
// failure: retrying would replay it.
func workspaceDigest(dir string, diskBytes int64) (string, error) {
	d, err := snapshot.DigestLimited(dir, workspacePaths(diskBytes), maxWorkspaceDepth)
	if err == nil {
		return d, nil
	}
	if errors.Is(err, snapshot.ErrTooManyPaths) {
		return "unreadable: too many paths", nil
	}
	for _, e := range []syscall.Errno{syscall.ENOENT, syscall.ENAMETOOLONG, syscall.ELOOP, syscall.ENOTDIR} {
		if errors.Is(err, e) {
			return "unreadable:" + e.Error(), nil
		}
	}
	return "", fmt.Errorf("%w: workspace digest: %v", runtime.ErrInfra, err)
}

func outcome(p runtime.Exit, u runtime.Usage, misses int, graderFailed bool) string {
	switch {
	case p.TimedOut:
		return Timeout
	case p.CPUExceeded:
		return CPUBudget
	case u.OOMKills > 0:
		return OOM
	case misses > 0:
		return TapeMiss
	case graderFailed:
		return GraderError
	case p.Code != 0:
		return PolicyError
	default:
		return OK
	}
}

type grade struct {
	Passed      int  `json:"passed"`
	Total       int  `json:"total"`
	GraderError bool `json:"grader_error"`
}

// parseGrade reads the grader's last JSON line.
func parseGrade(b []byte) (grade, error) {
	lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	var g grade
	if len(lines) == 0 || len(lines[len(lines)-1]) == 0 {
		return g, errors.New("no grade output")
	}
	if err := json.Unmarshal(lines[len(lines)-1], &g); err != nil {
		return g, err
	}
	if g.Total < 0 || g.Passed < 0 || g.Passed > g.Total {
		return grade{}, fmt.Errorf("grade %+v out of range", g)
	}
	if g.GraderError {
		return grade{}, fmt.Errorf("the grader reports a fault in its own files: %s", lines[len(lines)-1])
	}
	return g, nil
}

// countSteps counts "patch" events in a trajectory.
func countSteps(traj []byte) int {
	n := 0
	for _, line := range bytes.Split(traj, []byte("\n")) {
		var ev struct {
			Event string `json:"event"`
		}
		if json.Unmarshal(line, &ev) == nil && ev.Event == "patch" {
			n++
		}
	}
	return n
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
