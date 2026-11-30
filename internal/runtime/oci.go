package runtime

import (
	"fmt"
	"path/filepath"

	"envfarm/internal/cgroup"
)

// OCI runs sandboxes with an OCI runtime binary: runc, crun or runsc. A sandbox is an overlayfs fork of the snapshot
// plus a cgroup holding its budget; each Exec is one `<binary> run` of a fresh container on that rootfs, with its own
// pid, network, ipc, uts, mount and cgroup namespaces.
type OCI struct {
	name   string
	Binary string
	// Flags go before the subcommand, e.g. runsc's --platform.
	Flags []string
	// StateDir is the runtime's --root.
	StateDir string
	// WorkDir holds each sandbox's upper, work and merged directories. It must not be on overlayfs.
	WorkDir string
	// CgroupParent is the cgroup (relative to the cgroup root) every sandbox group goes under.
	CgroupParent string
	Cgroups      cgroup.Manager
	// GuestPids gives the host pids.max headroom for gVisor's sentry and gofer threads (Pids+SentryThreads), which it
	// counts: at Pids alone a guest fork bomb killed the sentry. The guest gets RLIMIT_NPROC instead, which the sentry
	// doesn't enforce (measured); memory.max stops the bomb.
	GuestPids bool
}

// SentryThreads is the host pids headroom for gVisor's sentry and gofer threads.
const SentryThreads = 256

// Name implements Runtime.
func (o *OCI) Name() string { return o.name }

// New returns the OCI runtime called name: "runc", "crun", "runsc" (gVisor, systrap platform) or "runsc-kvm"
// (gVisor, KVM platform). base is the directory for envfarm's runtime state and sandboxes.
func New(name, base string) (*OCI, error) {
	o := &OCI{
		name:         name,
		StateDir:     filepath.Join(base, "state", name),
		WorkDir:      filepath.Join(base, "sandboxes"),
		CgroupParent: "envfarm",
	}
	switch name {
	case "runc", "crun":
		o.Binary = name
	case "runsc", "runsc-kvm":
		o.Binary = "runsc"
		platform := "systrap"
		if name == "runsc-kvm" {
			platform = "kvm"
		}
		// --overlay2=none: writes go to the host overlay, where envfarm reads and digests them, instead of the
		// sentry's memory. --host-uds=open: the episode may connect to the tape socket bound into it.
		// --network=none: loopback only. --oci-seccomp: apply the profile inside the sandbox too.
		o.GuestPids = true
		o.Flags = []string{"--platform=" + platform, "--network=none", "--overlay2=none", "--host-uds=open", "--oci-seccomp"}
	default:
		return nil, fmt.Errorf("unknown runtime %q (want runc, crun, runsc or runsc-kvm)", name)
	}
	return o, nil
}
