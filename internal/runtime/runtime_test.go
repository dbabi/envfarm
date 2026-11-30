package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"envfarm/internal/snapshot"
)

func TestSpecIsLockedDown(t *testing.T) {
	s := specFor(Process{Args: []string{"/bin/true"}, UID: 10000, GID: 10000, Mounts: []Mount{
		{Source: "/host/sock", Target: "/run/envfarm", ReadOnly: false},
		{Source: "/host/grader", Target: "/grader", ReadOnly: true},
	}}, "/rootfs", "/envfarm/ep/1")
	if !s.Process.NoNewPrivileges || s.Process.User.UID != 10000 || s.Process.Cwd != "/" {
		t.Fatalf("process %+v", s.Process)
	}
	c := s.Process.Capabilities
	if len(c.Bounding)+len(c.Effective)+len(c.Permitted)+len(c.Inheritable)+len(c.Ambient) != 0 {
		t.Fatal("capabilities granted")
	}
	var ns []string
	for _, n := range s.Linux.Namespaces {
		ns = append(ns, n.Type)
	}
	for _, want := range []string{"pid", "network", "ipc", "uts", "mount", "cgroup"} {
		if !slices.Contains(ns, want) {
			t.Errorf("no %s namespace", want)
		}
	}
	if s.Linux.CgroupsPath != "/envfarm/ep/1" || s.Root.Path != "/rootfs" {
		t.Fatal(s.Linux.CgroupsPath, s.Root.Path)
	}
	var grader, sock *ociMount
	for i, m := range s.Mounts {
		switch m.Destination {
		case "/grader":
			grader = &s.Mounts[i]
		case "/run/envfarm":
			sock = &s.Mounts[i]
		case "/sys":
			if !slices.Contains(m.Options, "ro") {
				t.Error("/sys writable")
			}
		}
	}
	if grader == nil || !slices.Contains(grader.Options, "ro") || slices.Contains(grader.Options, "rw") {
		t.Fatalf("grader mount %+v", grader)
	}
	if sock == nil || !slices.Contains(sock.Options, "nosuid") {
		t.Fatalf("socket mount %+v", sock)
	}
	if _, err := json.Marshal(s); err != nil {
		t.Fatal(err)
	}
	for _, r := range s.Process.Rlimits {
		if r.Type == "RLIMIT_NPROC" {
			t.Fatal("RLIMIT_NPROC set without NprocLimit: under runc it is per host uid")
		}
	}
	s = specFor(Process{NprocLimit: 32}, "/r", "/c")
	if r := s.Process.Rlimits[len(s.Process.Rlimits)-1]; r.Type != "RLIMIT_NPROC" || r.Hard != 32 {
		t.Fatalf("%+v", r)
	}
}

func TestSeccompDeniesEscapePrimitives(t *testing.T) {
	p := seccompProfile()
	if p.DefaultAction != "SCMP_ACT_ALLOW" {
		t.Fatal(p.DefaultAction)
	}
	denied := map[string]bool{}
	cloneBits := uint64(0)
	for _, r := range p.Syscalls {
		if r.Action != "SCMP_ACT_ERRNO" || r.ErrnoRet == nil {
			t.Fatalf("rule %+v is not an errno rule", r)
		}
		for _, n := range r.Names {
			if len(r.Args) == 0 {
				denied[n] = true
			}
		}
		if slices.Equal(r.Names, []string{"clone"}) {
			if len(r.Args) != 1 || r.Args[0].Op != "SCMP_CMP_MASKED_EQ" || r.Args[0].Value != r.Args[0].ValueTwo {
				t.Fatalf("clone rule %+v", r.Args)
			}
			cloneBits |= r.Args[0].Value
		}
	}
	for _, n := range []string{"mount", "unshare", "setns", "bpf", "keyctl", "io_uring_setup", "userfaultfd", "ptrace", "clone3", "init_module"} {
		if !denied[n] {
			t.Errorf("%s allowed", n)
		}
	}
	if denied["clone"] {
		t.Fatal("clone denied unconditionally")
	}
	if cloneBits != cloneNewMask {
		t.Fatalf("clone rules cover %#x, want %#x", cloneBits, cloneNewMask)
	}
}

func TestSeccompSocketFamilies(t *testing.T) {
	// Collect the (masked) family values the socket rules refuse. Each rule is one masked-eq comparator on arg 0's
	// low 32 bits, so the profile refuses family (domain & 0xffffffff) == value.
	blocked := map[uint64]bool{}
	for _, r := range seccompProfile().Syscalls {
		if !slices.Contains(r.Names, "socket") {
			continue
		}
		if !slices.Contains(r.Names, "socketpair") {
			t.Error("socketpair not covered with socket")
		}
		if r.Action != "SCMP_ACT_ERRNO" || len(r.Args) != 1 {
			t.Fatalf("socket rule %+v", r)
		}
		a := r.Args[0]
		if a.Index != 0 || a.Op != "SCMP_CMP_MASKED_EQ" || a.Value != 0xffffffff {
			t.Fatalf("socket arg %+v is not a low-32-bit family match", a)
		}
		blocked[a.ValueTwo] = true
	}
	// refused mirrors the kernel: the family is domain's low 32 bits.
	refused := func(domain uint64) bool { return blocked[domain&0xffffffff] }
	for _, b := range []uint64{0, 16, 17, 38, 40, 44, 0x100000028} { // incl. AF_VSOCK and its high-bits form
		if !refused(b) {
			t.Errorf("family %#x not refused", b)
		}
	}
	for _, allow := range []uint64{1, 2, 10} {
		if refused(allow) {
			t.Errorf("family %d refused", allow)
		}
	}
}

func TestEnvOverrides(t *testing.T) {
	env := Env("TZ=Asia/Tokyo", "EF_SEED=7")
	if !slices.Contains(env, "TZ=Asia/Tokyo") || slices.Contains(env, "TZ=UTC") || !slices.Contains(env, "EF_SEED=7") {
		t.Fatal(env)
	}
	if !slices.Contains(env, "PYTHONHASHSEED=0") {
		t.Fatal("hash seed not pinned")
	}
}

func TestNew(t *testing.T) {
	for _, n := range []string{"runc", "crun", "runsc", "runsc-kvm"} {
		o, err := New(n, "/var/lib/envfarm")
		if err != nil || o.Name() != n {
			t.Fatal(n, err)
		}
		if strings.HasPrefix(n, "runsc") && (!slices.Contains(o.Flags, "--overlay2=none") || !o.GuestPids) {
			t.Fatalf("%s: writes would stay in the sentry or pids would count sentry threads", n)
		}
		if !strings.HasPrefix(n, "runsc") && o.GuestPids {
			t.Fatalf("%s: RLIMIT_NPROC is per host uid under %s", n, n)
		}
	}
	if o, _ := New("runsc-kvm", "/x"); !slices.Contains(o.Flags, "--platform=kvm") {
		t.Fatal(o.Flags)
	}
	if _, err := New("docker", "/x"); err == nil {
		t.Fatal("unknown runtime accepted")
	}
}

func TestCapped(t *testing.T) {
	c := &Capped{Max: 5}
	for _, s := range []string{"abc", "defg", "hi"} {
		if n, err := c.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatal(n, err)
		}
	}
	if string(c.Bytes()) != "abcde" || c.Truncated != 4 {
		t.Fatalf("%q %d", c.Bytes(), c.Truncated)
	}
}

func TestTailKeepsTheEnd(t *testing.T) {
	tl := &Tail{Max: 5}
	for _, s := range []string{"abc", "defg", "hi"} {
		tl.Write([]byte(s))
	}
	if string(tl.Bytes()) != "efghi" || tl.Dropped != 4 {
		t.Fatalf("%q dropped %d", tl.Bytes(), tl.Dropped)
	}
}

func TestInfraErrorsAreMarked(t *testing.T) {
	base := errors.New("boom")
	err := infra(base)
	if !errors.Is(err, ErrInfra) || !errors.Is(err, base) || err.Error() != "boom" {
		t.Fatal(err)
	}
	if infra(nil) != nil {
		t.Fatal("nil wrapped")
	}
}

func TestFakeForkIsolatesCopies(t *testing.T) {
	src := t.TempDir()
	os.MkdirAll(filepath.Join(src, "work"), 0o755)
	os.WriteFile(filepath.Join(src, "work", "f"), []byte("orig"), 0o644)
	os.Symlink("f", filepath.Join(src, "work", "l"))
	snap, _ := snapshot.Open(src)
	f := &Fake{Dir: t.TempDir(), Programs: map[string]Program{
		"write": func(_ context.Context, root string, p Process) (int, error) {
			return 0, os.WriteFile(filepath.Join(root, "work", "f"), []byte(p.Args[1]), 0o644)
		},
		"sleep": func(ctx context.Context, _ string, _ Process) (int, error) {
			<-ctx.Done()
			return 0, nil
		},
	}}
	a, err := f.Fork(context.Background(), snap, "a", Limits{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := f.Fork(context.Background(), snap, "b", Limits{})
	if _, err := a.Exec(context.Background(), Process{Args: []string{"write", "A"}, UID: 10000}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(b.Root(), "work", "f"))
	if string(got) != "orig" {
		t.Fatal("sandboxes share files")
	}
	if d, _ := snapshot.Digest(src); d != snap.ID {
		t.Fatal("fork wrote to the snapshot")
	}
	ex, err := a.Exec(context.Background(), Process{Args: []string{"sleep"}, UID: 10000, Timeout: 10 * time.Millisecond})
	if err != nil || !ex.TimedOut {
		t.Fatal(ex, err)
	}
	ex, err = a.Exec(context.Background(), Process{Args: []string{"sleep"}, UID: 10000, Timeout: time.Second, CPULimit: 10 * time.Millisecond})
	if err != nil || !ex.CPUExceeded || ex.TimedOut {
		t.Fatal(ex, err)
	}
	if ex, _ := a.Exec(context.Background(), Process{Args: []string{"nope"}, UID: 10000}); ex.Code != 127 {
		t.Fatal(ex)
	}
	// A cancelled caller is not the process's timeout: Exec returns the cause, not a TimedOut exit.
	cctx, cancel := context.WithCancelCause(context.Background())
	go func() { time.Sleep(10 * time.Millisecond); cancel(errors.New("run interrupted")) }()
	if ex, err := a.Exec(cctx, Process{Args: []string{"sleep"}, UID: 10000, Timeout: time.Minute}); err == nil || ex.TimedOut || err.Error() != "run interrupted" {
		t.Fatalf("cancel: %+v %v", ex, err)
	}
	if _, err := a.Exec(cctx, Process{Args: []string{"sleep"}, UID: 10000}); err == nil {
		t.Fatal("Exec started under a cancelled context")
	}
	for _, ids := range [][2]int{{0, 0}, {-1, 0}, {1 << 32, 0}, {10000, -1}, {10000, 1<<32 - 1}} {
		if _, err := a.Exec(context.Background(), Process{Args: []string{"nope"}, UID: ids[0], GID: ids[1]}); err == nil {
			t.Errorf("uid %d gid %d accepted", ids[0], ids[1])
		}
	}
	if f.Alive() != 2 {
		t.Fatal(f.Alive())
	}
	a.Close()
	b.Close()
	if f.Alive() != 0 {
		t.Fatal("leak")
	}
	f.FailForks.Store(1)
	if _, err := f.Fork(context.Background(), snap, "c", Limits{}); !errors.Is(err, ErrInfra) {
		t.Fatal(err)
	}
}
