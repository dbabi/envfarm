package main

import (
	"flag"
	"fmt"

	"envfarm/internal/runtime"
)

// cmdSweep removes the leftovers of dead runs for one runtime: sandboxes, cgroups, runtime state and socket
// directories whose run lock is free. It never touches a live run's or probe's, so it is safe to run any time;
// `run` and `probe` call it at start. It is the recovery path after a SIGKILL or a VM crash.
func cmdSweep(args []string) error {
	fs := flag.NewFlagSet("sweep", flag.ExitOnError)
	rtName := fs.String("runtime", "runc", "runtime whose state to sweep (runc, crun, runsc)")
	base := fs.String("base", "/var/lib/envfarm", "runtime state and sandboxes")
	fs.Parse(args)
	rt, err := runtime.New(*rtName, *base)
	if err != nil {
		return err
	}
	c, err := rt.Sweep(runsDir, sweepSockDir)
	if err != nil {
		return err
	}
	fmt.Printf("swept: %d sandboxes, %d cgroups, %d runtime-state, %d sockets; %d skipped (locked)\n",
		c.Sandboxes, c.Cgroups, c.State, c.Sockets, c.Skipped)
	return nil
}
