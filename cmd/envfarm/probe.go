package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"envfarm/internal/runtime"
	"envfarm/internal/snapshot"
)

// cmdProbe checks isolation and budgets on a real runtime: two sandboxes from the same snapshot, one holding a secret
// and a running marker process, the other looking for them; then one capped abuse probe per budget.
func cmdProbe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	snapDir := fs.String("snapshot", "/var/lib/envfarm/snapshots/fixtest/rootfs", "snapshot root filesystem")
	rtName := fs.String("runtime", "runc", "runtime")
	base := fs.String("base", "/var/lib/envfarm", "runtime state and sandboxes")
	fs.Parse(args)
	snap, err := snapshot.Open(*snapDir)
	if err != nil {
		return err
	}
	rt, err := runtime.New(*rtName, *base)
	if err != nil {
		return err
	}
	lim := runtime.Limits{MemoryBytes: 64 << 20, MilliCPU: 250, Pids: 32, DiskBytes: 16 << 20}
	report := map[string]any{"runtime": rt.Name(), "limits": lim, "snapshot": snap.ID}
	// Something really listens on the host's loopback during the probe, so a refused connection from the sandbox
	// shows its loopback is not the host's (nothing would answer on 18161 anyway: the model isn't running).
	hostLn, err := net.Listen("tcp", probeAddr)
	if err != nil {
		return fmt.Errorf("probe listener: %w", err)
	}
	defer hostLn.Close()
	go func() {
		for {
			c, err := hostLn.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	py := func(a ...string) []string { return append([]string{"python3", "/opt/envfarm/probe.py"}, a...) }
	proc := func(timeout time.Duration, out *runtime.Capped, a ...string) runtime.Process {
		return runtime.Process{Args: py(a...), Cwd: "/work", UID: 10000, GID: 10000, Env: runtime.Env(), Timeout: timeout, Stdout: out, Stderr: out}
	}

	// Isolation: A holds a secret and runs a marker process while B looks.
	id := fmt.Sprintf("probe%x", time.Now().UnixNano()&0xffff)
	a, err := rt.Fork(ctx, snap, id+"a", lim)
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := rt.Fork(ctx, snap, id+"b", lim)
	if err != nil {
		return err
	}
	defer b.Close()
	if err := os.WriteFile(filepath.Join(a.Root(), "work", "secret"), []byte("A-secret"), 0o644); err != nil {
		return err
	}
	marker := "envfarm-marker-4"
	aDone := make(chan error, 1)
	go func() {
		_, err := a.Exec(ctx, proc(10*time.Second, &runtime.Capped{Max: 4096}, "sleep", marker))
		aDone <- err
	}()
	time.Sleep(time.Second)
	bout := &runtime.Capped{Max: 64 << 10}
	if _, err := b.Exec(ctx, proc(30*time.Second, bout, "isolation", marker)); err != nil {
		return err
	}
	if err := <-aDone; err != nil {
		return err
	}
	report["isolation"] = lastJSON(bout.Bytes())
	if _, err := os.Stat(filepath.Join(snap.RootFS, "work", "secret")); err == nil {
		report["snapshot_modified"] = true
	}

	// Budgets: one fresh sandbox per probe.
	for _, mode := range []string{"forkbomb", "memhog", "spin", "diskfill"} {
		sb, err := rt.Fork(ctx, snap, id+mode, lim)
		if err != nil {
			return err
		}
		out := &runtime.Capped{Max: 64 << 10}
		ex, err := sb.Exec(ctx, proc(20*time.Second, out, mode))
		if err != nil {
			sb.Close()
			return err
		}
		u, _ := sb.Usage()
		report[mode] = map[string]any{"exit": ex.Code, "timed_out": ex.TimedOut, "wall_ms": ex.Wall.Milliseconds(),
			"usage": u, "output": lastJSON(out.Bytes())}
		sb.Close()
	}

	// Timeout: a process that would sleep 60 s gets 1 s.
	sb, err := rt.Fork(ctx, snap, id+"timeout", lim)
	if err != nil {
		return err
	}
	ex, err := sb.Exec(ctx, proc(time.Second, &runtime.Capped{Max: 4096}, "sleep", "x-60"))
	sb.Close()
	if err != nil {
		return err
	}
	report["timeout"] = map[string]any{"exit": ex.Code, "timed_out": ex.TimedOut, "wall_ms": ex.Wall.Milliseconds()}

	// Every probe has run: the snapshot must be exactly what it was.
	after, err := snapshot.Digest(snap.RootFS)
	if err != nil {
		return err
	}
	report["snapshot_after"] = after
	report["snapshot_unchanged"] = after == snap.ID
	j, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(j))
	return nil
}

// probeAddr is the host listener the isolation probe tries to reach: 127.0.0.1, inside envfarm's port range.
const probeAddr = "127.0.0.1:18162"

func lastJSON(b []byte) any {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var v any
		if json.Unmarshal([]byte(lines[i]), &v) == nil {
			return v
		}
	}
	return string(b)
}
