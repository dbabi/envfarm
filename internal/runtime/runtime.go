// Package runtime is the boundary between envfarm and whatever isolates an episode. A Runtime forks a Sandbox from a
// snapshot; the sandbox runs processes (Exec) against its own copy-on-write filesystem within one resource budget, and
// Close throws it away. Containers (runc, crun, gVisor's runsc) implement it in this package; a microVM backend would
// implement the same three calls with a restored VM, a CoW disk and an exec agent.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"envfarm/internal/snapshot"
)

// Limits is the budget for one sandbox: every process it runs shares it.
type Limits struct {
	MemoryBytes int64
	MilliCPU    int
	Pids        int
	// DiskBytes caps what the sandbox may write on top of its snapshot. Zero means no cap.
	DiskBytes int64
}

// Mount binds a host path into the sandbox.
type Mount struct {
	Source   string
	Target   string
	ReadOnly bool
}

// Process is one command to run in a sandbox.
type Process struct {
	Args    []string
	Env     []string
	Cwd     string
	UID     int
	GID     int
	Mounts  []Mount
	Timeout time.Duration
	// CPULimit kills the process once its cgroup has used this much CPU time. It stretches far less than wall time
	// when other sandboxes share the CPUs, but on a busy host vCPU steal still inflates it, so set it well above
	// what the process needs (DECISIONS.md 9).
	CPULimit time.Duration
	// NprocLimit, if set, becomes RLIMIT_NPROC. Only gVisor sets it, because under runc the limit would count every
	// process of the uid across all sandboxes on the host. Measured: the sentry doesn't refuse forks at it, and
	// memory.max is what stops a fork bomb there (DECISIONS.md 11).
	NprocLimit int
	// Stdout and Stderr receive the process's output; nil discards it.
	Stdout io.Writer
	Stderr io.Writer
}

// Span is one timed step, for tracing. Start and End are absolute; the episode turns them into offsets.
type Span struct {
	Name       string
	Start, End time.Time
}

// Exit is how a process ended. A timeout or an OOM kill is an Exit, not an error: it is the episode's result.
type Exit struct {
	Code     int
	TimedOut bool
	// CPUExceeded means the process was killed for going over CPULimit.
	CPUExceeded bool
	Wall        time.Duration
	// Spans breaks the exec into steps (spawn, run, delete). FirstByte is when the process first wrote stdout, zero
	// if it wrote nothing. Both are for tracing, not the result digest.
	Spans     []Span
	FirstByte time.Time
}

// Usage is what a sandbox consumed over its life so far.
type Usage struct {
	CPU        time.Duration
	PeakMemory int64
	OOMKills   int
	PeakPids   int
	// DiskBytes is what the sandbox wrote on top of its snapshot.
	DiskBytes int64
}

// Sandbox is one forked environment.
type Sandbox interface {
	// Exec runs p and waits for it. Errors mean the runtime failed (worth a retry); the process's own failure is in
	// Exit. When Exec returns, no process started by it is left running.
	Exec(ctx context.Context, p Process) (Exit, error)
	// Root is the host path of the sandbox's filesystem, for reading results and placing files between Execs.
	Root() string
	// ForkSpans returns the steps Fork took (tmpfs, overlay, cgroup), for tracing.
	ForkSpans() []Span
	// Usage reads the sandbox's counters.
	Usage() (Usage, error)
	// Close kills anything left and removes the sandbox.
	Close() error
}

// Runtime forks sandboxes.
type Runtime interface {
	Name() string
	Fork(ctx context.Context, snap snapshot.Snapshot, id string, lim Limits) (Sandbox, error)
}

// maxID is the largest uid or gid a Process may use: the OCI spec holds them as uint32, and 2^32-1 is "no id".
const maxID = 1<<32 - 2

// checkIDs refuses ids that would wrap when converted to the spec's uint32, and uid 0: no episode runs as root.
func checkIDs(p Process) error {
	if p.UID <= 0 || p.UID > maxID || p.GID < 0 || p.GID > maxID {
		return fmt.Errorf("process uid %d gid %d: uid must be 1..%d and gid 0..%d", p.UID, p.GID, maxID, maxID)
	}
	return nil
}

// ErrInfra marks failures of the runtime rather than of the episode; the scheduler retries them.
var ErrInfra = errors.New("runtime failure")

type infraError struct{ err error }

func (e infraError) Error() string   { return e.err.Error() }
func (e infraError) Unwrap() []error { return []error{ErrInfra, e.err} }
func infra(err error) error {
	if err == nil {
		return nil
	}
	return infraError{err}
}
