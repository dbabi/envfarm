package cgroup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeTree makes a directory that looks like cgroupfs for the given groups.
func fakeTree(t *testing.T, groups ...string) string {
	t.Helper()
	root := t.TempDir()
	write := func(dir, file, val string) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(val), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(root, "cgroup.subtree_control", "cpu memory pids")
	for _, g := range groups {
		write(filepath.Join(root, g), "cgroup.subtree_control", "")
	}
	return root
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCreateWritesLimitsAndDelegates(t *testing.T) {
	root := fakeTree(t, "envfarm", "envfarm/ep1")
	m := Manager{Root: root}
	path, err := m.Create("envfarm/ep1", Limits{MemoryBytes: 64 << 20, MilliCPU: 500, Pids: 64})
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(root, "envfarm/ep1") {
		t.Fatal(path)
	}
	for file, want := range map[string]string{
		"memory.max":             "67108864",
		"memory.swap.max":        "0",
		"cpu.max":                "50000 100000",
		"pids.max":               "64",
		"cgroup.subtree_control": "+cpu +memory +pids",
	} {
		if got := read(t, filepath.Join(path, file)); got != want {
			t.Errorf("%s = %q, want %q", file, got, want)
		}
	}
	if got := read(t, filepath.Join(root, "envfarm", "cgroup.subtree_control")); got != "+cpu +memory +pids" {
		t.Errorf("parent not delegating: %q", got)
	}
	// Root already had every controller, so it must not be rewritten.
	if got := read(t, filepath.Join(root, "cgroup.subtree_control")); got != "cpu memory pids" {
		t.Errorf("root rewritten: %q", got)
	}
}

func TestCreateNoLimitsWritesNoLimitFiles(t *testing.T) {
	root := fakeTree(t, "g")
	path, err := Manager{Root: root}.Create("g", Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(path, "memory.max")); !os.IsNotExist(err) {
		t.Fatal("memory.max written without a limit")
	}
}

func TestPathRejectsEscape(t *testing.T) {
	m := Manager{Root: "/sys/fs/cgroup"}
	for _, bad := range []string{"", "/", "../x", "a/../../b"} {
		if _, err := m.Path(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if p, err := m.Path("envfarm/ep1"); err != nil || p != "/sys/fs/cgroup/envfarm/ep1" {
		t.Fatal(p, err)
	}
}

func TestReadUsage(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"cpu.stat":      "usage_usec 1500\nuser_usec 1000\nsystem_usec 500\n",
		"memory.peak":   "1048576\n",
		"memory.events": "low 0\nhigh 0\nmax 3\noom 1\noom_kill 1\noom_group_kill 0\n",
		"pids.peak":     "7\n",
	}
	for f, v := range files {
		os.WriteFile(filepath.Join(dir, f), []byte(v), 0o644)
	}
	u, err := ReadUsage(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := Usage{CPU: 1500 * time.Microsecond, PeakMemory: 1 << 20, OOMKills: 1, PeakPids: 7}
	if u != want {
		t.Fatalf("got %+v want %+v", u, want)
	}
}

func TestReadUsageOldKernel(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "cpu.stat"), []byte("usage_usec 10\n"), 0o644)
	u, err := ReadUsage(dir)
	if err != nil || u.CPU != 10*time.Microsecond || u.PeakMemory != 0 {
		t.Fatal(u, err)
	}
	if _, err := ReadUsage(t.TempDir()); err == nil {
		t.Fatal("missing cpu.stat accepted")
	}
}

func TestParseFlatSkipsJunk(t *testing.T) {
	m := parseFlat([]byte("a 1\nbad\nb x\nc 3 4\nd 5"))
	if len(m) != 2 || m["a"] != 1 || m["d"] != 5 {
		t.Fatal(m)
	}
}

func TestKillWaitsForEmpty(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "cgroup.events"), []byte("populated 1\nfrozen 0\n"), 0o644)
	go func() {
		time.Sleep(20 * time.Millisecond)
		os.WriteFile(filepath.Join(dir, "cgroup.events"), []byte("populated 0\nfrozen 0\n"), 0o644)
	}()
	if err := Kill(dir, time.Second); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(dir, "cgroup.kill")) != "1" {
		t.Fatal("cgroup.kill not written")
	}
	os.WriteFile(filepath.Join(dir, "cgroup.events"), []byte("populated 1\n"), 0o644)
	if err := Kill(dir, 20*time.Millisecond); err == nil {
		t.Fatal("populated group reported empty")
	}
}

func TestRemoveNested(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "g")
	os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755)
	if err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("not removed")
	}
	if err := Remove(dir); err != nil {
		t.Fatal("second remove:", err)
	}
}
