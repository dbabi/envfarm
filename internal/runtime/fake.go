package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"envfarm/internal/snapshot"
)

// Program is a process the Fake runtime can run: it gets the sandbox's root directory instead of a chroot.
type Program func(ctx context.Context, root string, p Process) (code int, err error)

// Fake is an in-process runtime for tests: Fork copies the snapshot into a temporary directory and Exec calls the
// Program registered under Args[0]. It isolates nothing.
type Fake struct {
	Programs map[string]Program
	// Dir holds the sandboxes; empty means os.TempDir.
	Dir string
	// FailForks makes the first FailForks forks fail with an infrastructure error.
	FailForks atomic.Int32

	mu    sync.Mutex
	alive map[string]bool
}

// Name implements Runtime.
func (f *Fake) Name() string { return "fake" }

// Alive returns how many sandboxes are open.
func (f *Fake) Alive() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.alive)
}

// Fork implements Runtime.
func (f *Fake) Fork(_ context.Context, snap snapshot.Snapshot, id string, _ Limits) (Sandbox, error) {
	if f.FailForks.Add(-1) >= 0 {
		return nil, infra(errors.New("fake fork failure"))
	}
	dir, err := os.MkdirTemp(f.Dir, "envfarm-fake-"+id+"-")
	if err != nil {
		return nil, infra(err)
	}
	if err := copyTree(snap.RootFS, dir); err != nil {
		os.RemoveAll(dir)
		return nil, infra(err)
	}
	f.mu.Lock()
	if f.alive == nil {
		f.alive = map[string]bool{}
	}
	f.alive[dir] = true
	f.mu.Unlock()
	return &fakeSandbox{f: f, root: dir}, nil
}

type fakeSandbox struct {
	f    *Fake
	root string
	cpu  atomic.Int64
}

func (s *fakeSandbox) Root() string { return s.root }

// ForkSpans: the fake does no real fork work, so it reports none.
func (s *fakeSandbox) ForkSpans() []Span { return nil }

func (s *fakeSandbox) Exec(ctx context.Context, p Process) (Exit, error) {
	if len(p.Args) == 0 {
		return Exit{}, errors.New("no args")
	}
	if err := checkIDs(p); err != nil {
		return Exit{}, err
	}
	parent := ctx
	if err := parent.Err(); err != nil {
		return Exit{}, err
	}
	prog, ok := s.f.Programs[p.Args[0]]
	if !ok {
		return Exit{Code: 127}, nil
	}
	if p.Stdout == nil {
		p.Stdout = io.Discard
	}
	if p.Stderr == nil {
		p.Stderr = io.Discard
	}
	if p.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.Timeout)
		defer cancel()
	}
	// The fake has no cgroup: wall time stands in for CPU time.
	cpuCtx := ctx
	if p.CPULimit > 0 {
		var cancel context.CancelFunc
		cpuCtx, cancel = context.WithTimeout(ctx, p.CPULimit)
		defer cancel()
	}
	start := time.Now()
	code, err := prog(cpuCtx, s.root, p)
	end := time.Now()
	wall := end.Sub(start)
	s.cpu.Add(int64(wall))
	if parent.Err() != nil {
		return Exit{}, context.Cause(parent)
	}
	if ctx.Err() != nil {
		return Exit{Code: 137, TimedOut: true, Wall: wall}, nil
	}
	if cpuCtx.Err() != nil {
		return Exit{Code: 137, CPUExceeded: true, Wall: wall}, nil
	}
	if err != nil {
		return Exit{}, infra(err)
	}
	// One run span and a first byte at the start, enough for the trace and the span-coverage test.
	return Exit{Code: code, Wall: wall, FirstByte: start, Spans: []Span{{Name: "exec:run", Start: start, End: end}}}, nil
}

func (s *fakeSandbox) Usage() (Usage, error) {
	return Usage{CPU: time.Duration(s.cpu.Load()), PeakMemory: 1 << 20, PeakPids: 1}, nil
}

func (s *fakeSandbox) Close() error {
	s.f.mu.Lock()
	delete(s.f.alive, s.root)
	s.f.mu.Unlock()
	return os.RemoveAll(s.root)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		fi, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, fi.Mode().Perm())
		case d.Type()&fs.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(l, target)
		case d.Type().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(target, b, fi.Mode().Perm())
		default:
			return fmt.Errorf("copyTree: %s: unsupported file type", p)
		}
	})
}
