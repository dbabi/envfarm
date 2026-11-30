package runtime

import (
	"os"
	"path/filepath"
	"testing"

	"envfarm/internal/cgroup"
	"envfarm/internal/runlock"
)

// TestSweepOnlyFreeTokens checks the selection without real mounts or cgroups: a sandbox whose run lock is held is
// left alone, one whose lock is free is removed. It runs unprivileged (a tmp cgroup root with no real groups is
// skipped; unmounting a non-mounted path is ignored).
func TestSweepOnlyFreeTokens(t *testing.T) {
	base := t.TempDir()
	runs := filepath.Join(base, "runs")
	socks := filepath.Join(base, "socks")
	o := &OCI{name: "runc", Binary: "true", StateDir: filepath.Join(base, "state"),
		WorkDir: filepath.Join(base, "sandboxes"), CgroupParent: "envfarm-test", Cgroups: cgroup.Manager{Root: filepath.Join(base, "cg")}}

	live := runlock.Token("r") // held: a live run
	dead := runlock.Token("r") // free: a dead run
	lock, err := runlock.Acquire(runs, live)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	// dead's lock file exists but is unheld; Free() must read it as free.
	if l, err := runlock.Acquire(runs, dead); err == nil {
		l.Release() // drops and removes the file -> still free
	}

	mk := func(token, name string) string {
		d := filepath.Join(o.WorkDir, token+"-"+name)
		for _, sub := range []string{"merged", "layer", "bundles"} {
			os.MkdirAll(filepath.Join(d, sub), 0o755)
		}
		os.MkdirAll(filepath.Join(socks, token+"-"+name), 0o755)
		return d
	}
	liveDir := mk(live, "5-1")
	deadDir := mk(dead, "9-1")

	c, err := o.Sweep(runs, socks)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(deadDir); !os.IsNotExist(err) {
		t.Fatal("dead sandbox not removed")
	}
	if _, err := os.Stat(liveDir); err != nil {
		t.Fatal("live sandbox removed")
	}
	if _, err := os.Stat(filepath.Join(socks, dead+"-9-1")); !os.IsNotExist(err) {
		t.Fatal("dead socket dir not removed")
	}
	if c.Sandboxes != 1 || c.Sockets != 1 || c.Skipped != 1 {
		t.Fatalf("counts %+v", c)
	}
	// The live run still holds its lock.
	if runlock.Free(runs, live) {
		t.Fatal("live lock reported free after sweep")
	}
}
