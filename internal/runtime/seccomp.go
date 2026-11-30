package runtime

// The seccomp profile episodes run with. It is a denylist on top of "no capabilities, no_new_privs, non-root uid":
// the calls listed are ones an episode never needs and that are the usual first step of a kernel escape (new
// namespaces, mounts, keyrings, BPF, io_uring, userfaultfd, perf, module loading, ptrace of other processes).
// clone may not ask for new namespaces and clone3 answers ENOSYS so libc falls back to clone, whose flags seccomp can
// read; agentbox's task profile (internal/seccomp/seccomp.go, Apache-2.0, same owner) uses the same two rules.
//
// A default-allow denylist is weaker than podman's allowlist; DECISIONS.md records why v0 takes it.

type ociSeccomp struct {
	DefaultAction string       `json:"defaultAction"`
	Architectures []string     `json:"architectures"`
	Syscalls      []ociSyscall `json:"syscalls"`
}

type ociSyscall struct {
	Names    []string    `json:"names"`
	Action   string      `json:"action"`
	ErrnoRet *uint       `json:"errnoRet,omitempty"`
	Args     []ociSecArg `json:"args,omitempty"`
}

type ociSecArg struct {
	Index    uint   `json:"index"`
	Value    uint64 `json:"value"`
	ValueTwo uint64 `json:"valueTwo"`
	Op       string `json:"op"`
}

// deniedSyscalls exist on both arm64 and amd64.
var deniedSyscalls = []string{
	"add_key", "request_key", "keyctl",
	"bpf", "perf_event_open", "userfaultfd",
	"io_uring_setup", "io_uring_enter", "io_uring_register",
	"init_module", "finit_module", "delete_module", "kexec_load", "kexec_file_load",
	"mount", "umount2", "pivot_root", "move_mount", "open_tree", "fsopen", "fsconfig", "fsmount", "fspick", "mount_setattr",
	"unshare", "setns",
	"ptrace", "process_vm_readv", "process_vm_writev",
	"open_by_handle_at", "name_to_handle_at",
	"reboot", "swapon", "swapoff", "acct", "quotactl", "syslog",
	"settimeofday", "clock_settime", "clock_adjtime", "adjtimex",
}

const (
	errnoEPERM  uint = 1
	errnoENOSYS uint = 38
	// CLONE_NEWNS|NEWCGROUP|NEWUTS|NEWIPC|NEWUSER|NEWPID|NEWNET.
	cloneNewMask = 0x7e020000
)

// The socket families an episode may open: AF_UNIX (the tape), AF_INET and AF_INET6 (loopback). Every other family,
// AF_VSOCK and AF_NETLINK and AF_PACKET included, is refused at socket() and socketpair().
//
// One EPERM rule per blocked family value, not a single "!= each allowed" rule: this libseccomp ORs several
// comparators on one argument instead of ANDing them, so a combined rule blocks everything, AF_UNIX included. Each
// rule has one masked-eq comparator on the low 32 bits ((domain & 0xffffffff) == family), as the kernel reads the
// family as an int, so socket(0x100000028) (low bits AF_VSOCK) is refused too. familyMax covers every AF_* the
// kernel has today with headroom; a family above it would not be blocked (the probe would catch that).
var allowedFamilies = map[uint64]bool{1: true, 2: true, 10: true}

const familyMax = 63

func seccompProfile() *ociSeccomp {
	eperm, enosys := errnoEPERM, errnoENOSYS
	p := &ociSeccomp{
		DefaultAction: "SCMP_ACT_ALLOW",
		Architectures: []string{"SCMP_ARCH_AARCH64", "SCMP_ARCH_X86_64"},
		Syscalls: []ociSyscall{
			{Names: deniedSyscalls, Action: "SCMP_ACT_ERRNO", ErrnoRet: &eperm},
			{Names: []string{"clone3"}, Action: "SCMP_ACT_ERRNO", ErrnoRet: &enosys},
		},
	}
	// One rule per CLONE_NEW* bit: (flags & bit) == bit. Conditions inside one rule are ANDed, so a single masked
	// rule can't say "any of these bits". clone's flags are argument 0 on arm64 and amd64.
	for bit := range uint(32) {
		if f := uint64(1) << bit; cloneNewMask&f != 0 {
			p.Syscalls = append(p.Syscalls, ociSyscall{Names: []string{"clone"}, Action: "SCMP_ACT_ERRNO", ErrnoRet: &eperm,
				Args: []ociSecArg{{Index: 0, Value: f, ValueTwo: f, Op: "SCMP_CMP_MASKED_EQ"}}})
		}
	}
	// Refuse socket() and socketpair() for every family but the allowed three. Argument 0 is the family for both
	// calls, on arm64 and amd64.
	for fam := uint64(0); fam <= familyMax; fam++ {
		if allowedFamilies[fam] {
			continue
		}
		p.Syscalls = append(p.Syscalls, ociSyscall{Names: []string{"socket", "socketpair"}, Action: "SCMP_ACT_ERRNO", ErrnoRet: &eperm,
			Args: []ociSecArg{{Index: 0, Value: 0xffffffff, ValueTwo: fam, Op: "SCMP_CMP_MASKED_EQ"}}})
	}
	return p
}
