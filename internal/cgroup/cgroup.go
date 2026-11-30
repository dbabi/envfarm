// Package cgroup manages the cgroup v2 group that holds one sandbox: it sets the limits, reads what the sandbox used
// and kills everything left in it. The runtime (runc, crun, runsc) creates its own child groups below this one, so
// the limits hold for every process the sandbox starts, including gVisor's sentry and gofer.
package cgroup

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DefaultRoot is where cgroup v2 is mounted.
const DefaultRoot = "/sys/fs/cgroup"

// Limits for one group. Zero means no limit.
type Limits struct {
	MemoryBytes int64
	// MilliCPU is the CPU bandwidth in thousandths of a CPU (500 = half a CPU).
	MilliCPU int
	Pids     int
}

// Usage is what a group consumed.
type Usage struct {
	CPU        time.Duration
	PeakMemory int64
	OOMKills   int
	PeakPids   int
}

// Manager creates groups under Root (DefaultRoot when empty).
type Manager struct {
	Root string
}

func (m Manager) root() string {
	if m.Root == "" {
		return DefaultRoot
	}
	return m.Root
}

// Path returns the absolute path of the group rel, refusing paths that leave Root.
func (m Manager) Path(rel string) (string, error) {
	clean := filepath.Clean("/" + rel)
	if clean == "/" || strings.Contains(rel, "..") {
		return "", fmt.Errorf("cgroup path %q", rel)
	}
	return filepath.Join(m.root(), clean), nil
}

// controllers are the ones a sandbox group needs.
var controllers = []string{"cpu", "memory", "pids"}

// Create makes the group rel (and its parents), enables the controllers its children need and sets the limits.
func (m Manager) Create(rel string, lim Limits) (string, error) {
	path, err := m.Path(rel)
	if err != nil {
		return "", err
	}
	// Each ancestor below Root must delegate the controllers to its children, Root included.
	parts := strings.Split(strings.Trim(filepath.Clean("/"+rel), "/"), "/")
	dir := m.root()
	for _, p := range parts {
		if err := enable(dir); err != nil {
			return "", err
		}
		dir = filepath.Join(dir, p)
		// 0700 so a host process running as a sandbox's uid can't read another sandbox's counters. We run as root, so
		// the runtime (also root) still manages its child groups. Chmod tightens a group left looser by an older run.
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", err
		}
	}
	// The group itself delegates too: the runtime puts its processes in a child.
	if err := enable(path); err != nil {
		return "", err
	}
	for file, val := range limitFiles(lim) {
		if err := os.WriteFile(filepath.Join(path, file), []byte(val), 0o644); err != nil {
			return "", fmt.Errorf("cgroup %s: %w", file, err)
		}
	}
	return path, nil
}

func enable(dir string) error {
	f := filepath.Join(dir, "cgroup.subtree_control")
	cur, err := os.ReadFile(f)
	if err != nil {
		return err
	}
	have := strings.Fields(string(cur))
	var add []string
	for _, c := range controllers {
		found := false
		for _, h := range have {
			if h == c {
				found = true
			}
		}
		if !found {
			add = append(add, "+"+c)
		}
	}
	if len(add) == 0 {
		return nil
	}
	if err := os.WriteFile(f, []byte(strings.Join(add, " ")), 0o644); err != nil {
		return fmt.Errorf("enable controllers in %s: %w", dir, err)
	}
	return nil
}

// limitFiles maps cgroup files to the values that express lim.
func limitFiles(lim Limits) map[string]string {
	files := map[string]string{}
	if lim.MemoryBytes > 0 {
		files["memory.max"] = strconv.FormatInt(lim.MemoryBytes, 10)
		// No swap: a sandbox over its memory budget is OOM-killed, not slowed down.
		files["memory.swap.max"] = "0"
	}
	if lim.MilliCPU > 0 {
		const period = 100000
		files["cpu.max"] = fmt.Sprintf("%d %d", lim.MilliCPU*period/1000, period)
	}
	if lim.Pids > 0 {
		files["pids.max"] = strconv.Itoa(lim.Pids)
	}
	return files
}

// ReadUsage reads the group's counters. Files a kernel lacks (memory.peak before 5.19, pids.peak before 6.1) are
// left at zero.
func ReadUsage(path string) (Usage, error) {
	var u Usage
	b, err := os.ReadFile(filepath.Join(path, "cpu.stat"))
	if err != nil {
		return u, err
	}
	stat := parseFlat(b)
	u.CPU = time.Duration(stat["usage_usec"]) * time.Microsecond
	if v, err := readInt(filepath.Join(path, "memory.peak")); err == nil {
		u.PeakMemory = v
	}
	if b, err := os.ReadFile(filepath.Join(path, "memory.events")); err == nil {
		u.OOMKills = int(parseFlat(b)["oom_kill"])
	}
	if v, err := readInt(filepath.Join(path, "pids.peak")); err == nil {
		u.PeakPids = int(v)
	}
	return u, nil
}

// parseFlat parses cgroup "key value" files such as cpu.stat and memory.events.
func parseFlat(b []byte) map[string]int64 {
	out := map[string]int64{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 2 {
			continue
		}
		if v, err := strconv.ParseInt(f[1], 10, 64); err == nil {
			out[f[0]] = v
		}
	}
	return out
}

func readInt(path string) (int64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
}

// Kill kills every process in the group and its children (cgroup.kill, Linux 5.14+) and waits until it is empty.
func Kill(path string, wait time.Duration) error {
	if err := os.WriteFile(filepath.Join(path, "cgroup.kill"), []byte("1"), 0o644); err != nil {
		return err
	}
	deadline := time.Now().Add(wait)
	for {
		b, err := os.ReadFile(filepath.Join(path, "cgroup.events"))
		if err != nil {
			return err
		}
		if parseFlat(b)["populated"] == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("cgroup %s still populated after %s", path, wait)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Remove deletes the group and any empty children left behind by the runtime.
func Remove(path string) error {
	entries, err := os.ReadDir(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			if err := Remove(filepath.Join(path, e.Name())); err != nil {
				return err
			}
		}
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
