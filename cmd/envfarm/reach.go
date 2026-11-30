package main

import (
	"errors"
	"fmt"
	"net"
	"os"
)

// cmdReach is a host-side isolation probe for hack/host-reach.sh. Run as a sandbox's uid (via setpriv) it must fail,
// and as root (the control) it must succeed, so the script can require EACCES for the uid and success for root on
// every target: the snapshot, another sandbox's layer, an episode's socket, a sandbox cgroup file and runtime state.
//
//	envfarm reach read PATH      # open PATH for reading
//	envfarm reach connect PATH   # connect to a unix socket
func cmdReach(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: reach read|connect PATH")
	}
	switch args[0] {
	case "read":
		f, err := os.Open(args[1])
		if err != nil {
			return err
		}
		return f.Close()
	case "connect":
		c, err := net.Dial("unix", args[1])
		if err != nil {
			return err
		}
		return c.Close()
	default:
		return fmt.Errorf("reach %q: want read or connect", args[0])
	}
}
