package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"envfarm/internal/cgroup"
	"envfarm/internal/snapshot"
)

// cpuPoll is how often Exec checks CPULimit; a process can overshoot its limit by about this much CPU per core.
const cpuPoll = 20 * time.Millisecond

type ociSandbox struct {
	o      *OCI
	lim    Limits
	id     string
	dir    string
	merged string
	cgPath string // absolute
	cgRel  string

	mu    sync.Mutex
	execs int
}

// Fork implements Runtime: an overlay of the snapshot and a cgroup with the limits.
func (o *OCI) Fork(ctx context.Context, snap snapshot.Snapshot, id string, lim Limits) (Sandbox, error) {
	if strings.ContainsAny(id, "/ \x00") || id == "" || id == "." || id == ".." {
		return nil, fmt.Errorf("sandbox id %q", id)
	}
	dir := filepath.Join(o.WorkDir, id)
	sb := &ociSandbox{o: o, lim: lim, id: id, dir: dir, merged: filepath.Join(dir, "merged"), cgRel: o.CgroupParent + "/" + id}
	layer := filepath.Join(dir, "layer")
	for _, d := range []string{"layer", "merged", "bundles"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return nil, infra(err)
		}
	}
	// The writable layer is a tmpfs of DiskBytes: writes past the cap fail with ENOSPC, and the pages are charged
	// to the memory cgroup of the process that wrote them, so disk counts against the memory budget too.
	if lim.DiskBytes > 0 {
		if err := syscall.Mount("tmpfs", layer, "tmpfs", syscall.MS_NODEV|syscall.MS_NOSUID, fmt.Sprintf("size=%d,mode=0755", lim.DiskBytes)); err != nil {
			os.RemoveAll(dir)
			return nil, infra(fmt.Errorf("layer tmpfs: %w", err))
		}
	}
	for _, d := range []string{"upper", "work"} {
		if err := os.Mkdir(filepath.Join(layer, d), 0o755); err != nil {
			sb.Close()
			return nil, infra(err)
		}
	}
	opts := fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s", snap.RootFS, filepath.Join(layer, "upper"), filepath.Join(layer, "work"))
	if err := syscall.Mount("overlay", sb.merged, "overlay", syscall.MS_NODEV, opts); err != nil {
		sb.Close()
		return nil, infra(fmt.Errorf("overlay mount: %w", err))
	}
	var err error
	cl := cgroupLimits(lim)
	if o.GuestPids && cl.Pids > 0 {
		cl.Pids += SentryThreads
	}
	// Set the path first, so Close removes a group that Create made but failed to configure.
	if sb.cgPath, err = o.Cgroups.Path(sb.cgRel); err != nil {
		sb.Close()
		return nil, err
	}
	if _, err := o.Cgroups.Create(sb.cgRel, cl); err != nil {
		sb.Close()
		return nil, infra(err)
	}
	return sb, nil
}

func cgroupLimits(l Limits) cgroup.Limits {
	return cgroup.Limits{MemoryBytes: l.MemoryBytes, MilliCPU: l.MilliCPU, Pids: l.Pids}
}

func (sb *ociSandbox) Root() string { return sb.merged }

func (sb *ociSandbox) Exec(ctx context.Context, p Process) (Exit, error) {
	if err := checkIDs(p); err != nil {
		return Exit{}, err
	}
	sb.mu.Lock()
	sb.execs++
	n := sb.execs
	sb.mu.Unlock()
	cid := fmt.Sprintf("%s-%d", sb.id, n)
	if sb.o.GuestPids {
		p.NprocLimit = sb.lim.Pids
	}
	bundle := filepath.Join(sb.dir, "bundles", fmt.Sprint(n))
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		return Exit{}, infra(err)
	}
	cg := "/" + sb.cgRel + "/" + fmt.Sprint(n)
	b, err := json.Marshal(specFor(p, sb.merged, cg))
	if err != nil {
		return Exit{}, infra(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "config.json"), b, 0o644); err != nil {
		return Exit{}, infra(err)
	}
	pidFile := filepath.Join(bundle, "pid")
	args := append(append([]string{}, sb.o.Flags...), "--root", sb.o.StateDir, "run", "--bundle", bundle, "--pid-file", pidFile, cid)
	cmd := exec.Command(sb.o.Binary, args...)
	cmd.Dir = bundle
	cmd.Stdout = p.Stdout
	var rtErr bytes.Buffer
	cmd.Stderr = &tee{a: p.Stderr, b: &capped{buf: &rtErr, max: 8 << 10}}
	// The pid namespace dies with its init, so nothing should hold the pipes after the runtime exits; WaitDelay
	// bounds the wait if something does.
	cmd.WaitDelay = 2 * time.Second
	// Keep the caller's context apart from the Exec's own deadline: a cancelled run is not the episode's timeout.
	parent := ctx
	if err := parent.Err(); err != nil {
		return Exit{}, err
	}
	if p.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(parent, p.Timeout)
		defer cancel()
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return Exit{}, infra(err)
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	var (
		werr   error
		reason string // why envfarm killed it: "timeout", "cpu", "cancel"; empty if it ended by itself
	)
	var tick <-chan time.Time
	if p.CPULimit > 0 {
		t := time.NewTicker(cpuPoll)
		defer t.Stop()
		tick = t.C
	}
	cgAbs, _ := sb.o.Cgroups.Path(cg)
wait:
	for {
		select {
		case werr = <-waited:
			break wait
		case <-ctx.Done():
			reason = "timeout"
			if parent.Err() != nil {
				reason = "cancel"
			}
			werr = sb.stop(cid, cgAbs, cmd, waited)
			break wait
		case <-tick:
			// The exec's cgroup appears once the runtime has created it; until then nothing has run.
			if u, err := cgroup.ReadUsage(cgAbs); err == nil && u.CPU > p.CPULimit {
				reason = "cpu"
				werr = sb.stop(cid, cgAbs, cmd, waited)
				break wait
			}
		}
	}
	wall := time.Since(start)
	// runc run deletes the container itself; this cleans up after a kill or a runtime crash.
	sb.runtimeCmd(runtimeCmdTimeout, "delete", "--force", cid)
	if reason == "cancel" {
		return Exit{}, context.Cause(parent)
	}
	if _, err := os.Stat(pidFile); err != nil && reason == "" {
		return Exit{}, infra(fmt.Errorf("%s run %s: container never started: %v: %s", sb.o.Binary, cid, werr, strings.TrimSpace(rtErr.String())))
	}
	code := 0
	var ee *exec.ExitError
	switch {
	case werr == nil:
	case errors.As(werr, &ee):
		code = ee.ExitCode()
		if code < 0 {
			sig := ee.Sys().(syscall.WaitStatus).Signal()
			// The runtimes exit 128+n themselves when the container dies of signal n. A signal on the runtime
			// process itself (the host's OOM killer, an admin) is the host's failure, not the episode's.
			if reason == "" {
				return Exit{}, infra(fmt.Errorf("%s run %s: runtime process killed by %v", sb.o.Binary, cid, sig))
			}
			code = 128 + int(sig)
		}
	default:
		if reason == "" {
			return Exit{}, infra(werr)
		}
	}
	return Exit{Code: code, TimedOut: reason == "timeout", CPUExceeded: reason == "cpu", Wall: wall}, nil
}

// runtimeCmdTimeout bounds every runtime subcommand envfarm runs besides `run`: a wedged runtime must not wedge Exec.
const runtimeCmdTimeout = 5 * time.Second

func (sb *ociSandbox) runtimeCmd(timeout time.Duration, args ...string) error {
	return sb.o.runtimeCmd(timeout, args...)
}

// runtimeCmd runs one `<binary> --root <state> <args...>` with a timeout. Used by Exec's kill/delete and by Sweep.
func (o *OCI) runtimeCmd(timeout time.Duration, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return exec.CommandContext(ctx, o.Binary, append(append([]string{}, o.Flags...), append([]string{"--root", o.StateDir}, args...)...)...).Run()
}

// stop kills a running Exec and waits for it, with every step bounded. The cgroup goes first because it works even
// when the runtime is wedged; it is retried because the exec's cgroup may not exist yet when stop starts. If the
// runtime process still hasn't exited after stopGrace, it is killed too.
func (sb *ociSandbox) stop(cid, cgAbs string, cmd *exec.Cmd, waited <-chan error) error {
	cgroup.Kill(cgAbs, 0)
	sb.runtimeCmd(runtimeCmdTimeout, "kill", "--all", cid, "KILL")
	deadline := time.Now().Add(stopGrace)
	for {
		select {
		case err := <-waited:
			return err
		case <-time.After(250 * time.Millisecond):
			cgroup.Kill(cgAbs, 0)
			if time.Now().After(deadline) {
				cmd.Process.Kill()
			}
		}
	}
}

// stopGrace is how long stop waits for the runtime to exit on its own after the kill.
const stopGrace = 10 * time.Second

func (sb *ociSandbox) Usage() (Usage, error) {
	u, err := cgroup.ReadUsage(sb.cgPath)
	if err != nil {
		return Usage{}, err
	}
	var disk int64
	filepath.WalkDir(filepath.Join(sb.dir, "layer", "upper"), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				disk += fi.Size()
			}
		}
		return nil
	})
	return Usage{CPU: u.CPU, PeakMemory: u.PeakMemory, OOMKills: u.OOMKills, PeakPids: u.PeakPids, DiskBytes: disk}, nil
}

func (sb *ociSandbox) Close() error {
	var errs []error
	if sb.cgPath != "" {
		if err := cgroup.Kill(sb.cgPath, 5*time.Second); err != nil {
			errs = append(errs, err)
		}
	}
	for _, m := range []string{sb.merged, filepath.Join(sb.dir, "layer")} {
		if err := syscall.Unmount(m, syscall.MNT_DETACH); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOENT) {
			errs = append(errs, fmt.Errorf("unmount %s: %w", m, err))
		}
	}
	if err := os.RemoveAll(sb.dir); err != nil {
		errs = append(errs, err)
	}
	if sb.cgPath != "" {
		if err := cgroup.Remove(sb.cgPath); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type capped struct {
	buf *bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// tee writes to both a and b; a may be nil.
type tee struct{ a, b io.Writer }

func (t *tee) Write(p []byte) (int, error) {
	if t.a != nil {
		t.a.Write(p)
	}
	return t.b.Write(p)
}
