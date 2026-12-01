// Package episode runs one episode: fork a sandbox from the task's snapshot, run the policy with the tape as its only
// network, grade the result in the same sandbox with a grader the policy never saw, and return a scored Result whose
// Digest is the same every time the same seed is replayed.
package episode

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"envfarm/internal/runtime"
)

// Task describes an environment: what to run, how to grade it and its budget.
type Task struct {
	Name         string   `json:"name"`
	Policy       []string `json:"policy"`
	Grader       []string `json:"grader"`
	MaxSteps     int      `json:"max_steps"`
	Timeout      Duration `json:"timeout"`
	GradeTimeout Duration `json:"grade_timeout"`
	// CPUBudget and GradeCPUBudget are CPU time, the budget that decides the outcome. Timeout and GradeTimeout are
	// wall-clock backstops, set well above what the CPU budget allows on a loaded host.
	CPUBudget      Duration `json:"cpu_budget"`
	GradeCPUBudget Duration `json:"grade_cpu_budget"`
	UID            int      `json:"uid"`
	Limits         struct {
		MemoryMiB int `json:"memory_mib"`
		MilliCPU  int `json:"milli_cpu"`
		Pids      int `json:"pids"`
		DiskMiB   int `json:"disk_mib"`
	} `json:"limits"`

	// Dir is the task's directory on the host (holds grader/ and model.json); set by LoadTask.
	Dir string `json:"-"`
}

// Duration is a time.Duration that reads "30s" from JSON.
type Duration time.Duration

// UnmarshalJSON implements json.Unmarshaler.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// MarshalJSON implements json.Marshaler.
func (d Duration) MarshalJSON() ([]byte, error) { return json.Marshal(time.Duration(d).String()) }

// LoadTask reads dir/task.json.
func LoadTask(dir string) (*Task, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(abs, "task.json"))
	if err != nil {
		return nil, err
	}
	var t Task
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("%s/task.json: %w", dir, err)
	}
	t.Dir = abs
	// policy/ and grader/ are bind-mounted into the sandbox (at /opt/envfarm and /grader); a missing one would fail
	// every episode at Exec with a runtime mount error, so catch it at load.
	for _, sub := range []string{"policy", "grader"} {
		if fi, err := os.Stat(filepath.Join(abs, sub)); err != nil {
			return nil, fmt.Errorf("task %s: %s/: %w", t.Name, sub, err)
		} else if !fi.IsDir() {
			return nil, fmt.Errorf("task %s: %s must be a directory", t.Name, sub)
		}
	}
	return &t, t.Validate()
}

// Validate checks that the task can run within a budget.
func (t *Task) Validate() error {
	var errs []error
	if t.Name == "" {
		errs = append(errs, errors.New("no name"))
	}
	if len(t.Policy) == 0 || len(t.Grader) == 0 {
		errs = append(errs, errors.New("policy and grader are required"))
	}
	if t.Timeout <= 0 || t.GradeTimeout <= 0 || t.CPUBudget <= 0 || t.GradeCPUBudget <= 0 {
		errs = append(errs, errors.New("timeout, grade_timeout, cpu_budget and grade_cpu_budget are required"))
	}
	if t.Limits.MemoryMiB <= 0 || t.Limits.MilliCPU <= 0 || t.Limits.Pids <= 0 || t.Limits.DiskMiB <= 0 {
		errs = append(errs, errors.New("every limit (memory_mib, milli_cpu, pids, disk_mib) is required"))
	}
	// uid 0 is root; the OCI spec holds ids as uint32, so larger values would wrap (2^32 becomes 0).
	if t.UID <= 0 || t.UID > 1<<32-2 {
		errs = append(errs, fmt.Errorf("uid %d: must be 1..%d (episodes don't run as root)", t.UID, uint32(1<<32-2)))
	}
	// cpu.max takes a quota of at least 1000 us per 100000 us period: 10 milli-CPU.
	if t.Limits.MilliCPU > 0 && t.Limits.MilliCPU < 10 {
		errs = append(errs, fmt.Errorf("milli_cpu %d: the kernel's minimum is 10", t.Limits.MilliCPU))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("task %q: %w", t.Name, err)
	}
	return nil
}

// RuntimeLimits is the task's budget in runtime terms.
func (t *Task) RuntimeLimits() runtime.Limits {
	return runtime.Limits{MemoryBytes: int64(t.Limits.MemoryMiB) << 20, MilliCPU: t.Limits.MilliCPU, Pids: t.Limits.Pids,
		DiskBytes: int64(t.Limits.DiskMiB) << 20}
}
