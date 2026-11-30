package runtime

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"envfarm/internal/snapshot"
)

// These run against a real OCI runtime: as root in the VM, with ENVFARM_SNAPSHOT pointing at a snapshot rootfs
// (make vm-test). Elsewhere they skip.
func realRuntimes(t *testing.T) (snapshot.Snapshot, []*OCI) {
	t.Helper()
	dir := os.Getenv("ENVFARM_SNAPSHOT")
	if dir == "" || os.Geteuid() != 0 {
		t.Skip("needs root and ENVFARM_SNAPSHOT")
	}
	snap, err := snapshot.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Not a TempDir: runsc keeps a bind-mounted null-netns in its --root for as long as the host runs, so the state
	// directory can't be deleted after the test. One fixed directory keeps that to a single mount.
	base := "/var/lib/envfarm-test"
	var rts []*OCI
	for _, n := range strings.Fields(envOr("ENVFARM_RUNTIMES", "runc crun runsc")) {
		o, err := New(n, base)
		if err != nil {
			t.Fatal(err)
		}
		o.CgroupParent = "envfarm-test"
		rts = append(rts, o)
	}
	return snap, rts
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func sh(script string, out *bytes.Buffer) Process {
	return Process{Args: []string{"/bin/sh", "-c", script}, UID: 10000, GID: 10000, Env: Env(), Cwd: "/work",
		Timeout: 30 * time.Second, Stdout: out, Stderr: out}
}

func TestOCIForkExecClose(t *testing.T) {
	snap, rts := realRuntimes(t)
	for _, rt := range rts {
		t.Run(rt.Name(), func(t *testing.T) {
			ctx := context.Background()
			sb, err := rt.Fork(ctx, snap, "t1", Limits{MemoryBytes: 64 << 20, MilliCPU: 500, Pids: 32, DiskBytes: 8 << 20})
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			ex, err := sb.Exec(ctx, sh("id -u; echo hi > /work/f; exit 3", &out))
			if err != nil || ex.Code != 3 || strings.TrimSpace(strings.Split(out.String(), "\n")[0]) != "10000" {
				t.Fatalf("%+v %v %q", ex, err, out.String())
			}
			// The write is in the sandbox, visible to the host and to the next Exec, and not in the snapshot.
			if b, _ := os.ReadFile(filepath.Join(sb.Root(), "work", "f")); string(b) != "hi\n" {
				t.Fatalf("host sees %q", b)
			}
			out.Reset()
			if ex, err := sb.Exec(ctx, sh("cat /work/f", &out)); err != nil || ex.Code != 0 || out.String() != "hi\n" {
				t.Fatalf("%+v %v %q", ex, err, out.String())
			}
			if _, err := os.Stat(filepath.Join(snap.RootFS, "work", "f")); err == nil {
				t.Fatal("write reached the snapshot")
			}
			out.Reset()
			ex, err = sb.Exec(ctx, Process{Args: []string{"/bin/sh", "-c", "while :; do :; done"}, UID: 10000, GID: 10000,
				Env: Env(), Timeout: time.Minute, CPULimit: 200 * time.Millisecond, Stdout: &out})
			if err != nil || !ex.CPUExceeded {
				t.Fatalf("cpu limit: %+v %v", ex, err)
			}
			u, err := sb.Usage()
			if err != nil || u.CPU < 200*time.Millisecond || u.DiskBytes != 3 {
				t.Fatalf("usage %+v %v", u, err)
			}
			if err := sb.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(rt.WorkDir, "t1")); !os.IsNotExist(err) {
				t.Fatal("sandbox dir left behind")
			}
			if _, err := os.Stat("/sys/fs/cgroup/envfarm-test/t1"); !os.IsNotExist(err) {
				t.Fatal("cgroup left behind")
			}
		})
	}
}

func TestOCIMissingBinaryIsInfra(t *testing.T) {
	snap, rts := realRuntimes(t)
	rt := *rts[0]
	rt.Binary = "/nonexistent/runc"
	sb, err := rt.Fork(context.Background(), snap, "t2", Limits{MemoryBytes: 64 << 20, MilliCPU: 500, Pids: 32})
	if err != nil {
		t.Fatal(err)
	}
	defer sb.Close()
	if _, err := sb.Exec(context.Background(), sh("true", &bytes.Buffer{})); err == nil {
		t.Fatal("missing runtime binary not reported")
	}
}

func TestOCIBadRootfsIsInfra(t *testing.T) {
	_, rts := realRuntimes(t)
	empty := snapshot.Snapshot{ID: "empty", RootFS: t.TempDir()}
	sb, err := rts[0].Fork(context.Background(), empty, "t3", Limits{MemoryBytes: 64 << 20, MilliCPU: 500, Pids: 32})
	if err != nil {
		t.Fatal(err)
	}
	defer sb.Close()
	// No /bin/sh in the rootfs: the container never starts, which is the runtime's failure, not the episode's.
	if _, err := sb.Exec(context.Background(), sh("true", &bytes.Buffer{})); err == nil {
		t.Fatal("container that never started reported as an exit")
	}
}

// TestOCIRefusesCommaColonPaths: a snapshot path with ',' or ':' would split the overlay options, so Fork refuses it
// before mounting. Needs no root: the check runs before any privileged syscall.
func TestOCIRefusesCommaColonPaths(t *testing.T) {
	o := &OCI{name: "runc", Binary: "runc", CgroupParent: "envfarm",
		StateDir: filepath.Join(t.TempDir(), "state"), WorkDir: filepath.Join(t.TempDir(), "sandboxes")}
	lim := Limits{MemoryBytes: 64 << 20, MilliCPU: 500, Pids: 32}
	for _, bad := range []string{"/snap,x", "/snap:x"} {
		if _, err := o.Fork(context.Background(), snapshot.Snapshot{ID: "s", RootFS: bad}, "t", lim); err == nil || !errors.Is(err, ErrInfra) {
			t.Fatalf("snapshot %q: want an infra error, got %v", bad, err)
		}
	}
}
