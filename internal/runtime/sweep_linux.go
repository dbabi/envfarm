package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"envfarm/internal/cgroup"
	"envfarm/internal/runlock"
)

// SweepCounts is what a sweep removed.
type SweepCounts struct {
	Sandboxes int
	Cgroups   int
	State     int
	Sockets   int
	Skipped   int // leftovers whose run lock was still held
}

// Sweep removes the leftovers of dead runs: sandbox directories, their cgroups, runtime state and socket
// directories whose run token's lock under runsDir is free (runlock.Free). It never touches a token a run still
// holds, so it is safe to run while other runs and probes are live. sockDir is where the episode runner put each
// sandbox's socket directory (named by the full sandbox id).
func (o *OCI) Sweep(runsDir, sockDir string) (SweepCounts, error) {
	var c SweepCounts
	entries, err := os.ReadDir(o.WorkDir)
	if err != nil && !os.IsNotExist(err) {
		return c, err
	}
	swept := map[string]bool{} // tokens whose lock we've already cleared
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		token := runlock.TokenOf(name)
		if !runlock.Free(runsDir, token) {
			c.Skipped++
			continue
		}
		dir := filepath.Join(o.WorkDir, name)
		// Kill and remove the sandbox cgroup first; it works even if the runtime is gone.
		if cg, err := o.Cgroups.Path(o.CgroupParent + "/" + name); err == nil {
			if _, statErr := os.Stat(cg); statErr == nil {
				cgroup.Kill(cg, 2*time.Second)
				cgroup.Remove(cg)
				c.Cgroups++
			}
		}
		// Delete any runtime containers this sandbox started (ids "<name>-<n>").
		if st, err := os.ReadDir(o.StateDir); err == nil {
			for _, s := range st {
				if strings.HasPrefix(s.Name(), name+"-") {
					o.runtimeCmd(runtimeCmdTimeout, "delete", "--force", s.Name())
					c.State++
				}
			}
		}
		// Detach-unmount the overlay and the tmpfs layer, then remove the directory.
		syscall.Unmount(filepath.Join(dir, "merged"), syscall.MNT_DETACH)
		syscall.Unmount(filepath.Join(dir, "layer"), syscall.MNT_DETACH)
		if err := os.RemoveAll(dir); err == nil {
			c.Sandboxes++
		}
		if sockDir != "" {
			sd := filepath.Join(sockDir, name)
			if _, statErr := os.Stat(sd); statErr == nil {
				os.RemoveAll(sd)
				c.Sockets++
			}
		}
		swept[token] = true
	}
	for token := range swept {
		runlock.Remove(runsDir, token)
	}
	return c, nil
}
