//go:build !linux

package runtime

import "errors"

// SweepCounts is what a sweep removed.
type SweepCounts struct {
	Sandboxes int
	Cgroups   int
	State     int
	Sockets   int
	Skipped   int
}

// Sweep needs Linux (overlay unmounts, cgroups); on other systems run envfarm inside the Lima VM.
func (o *OCI) Sweep(string, string) (SweepCounts, error) {
	return SweepCounts{}, errors.New("sweep needs Linux")
}
