//go:build !linux

package runtime

import (
	"context"
	"errors"

	"envfarm/internal/snapshot"
)

// Fork implements Runtime. OCI runtimes need Linux; on other systems run envfarm inside the Lima VM
// (hack/envfarm-vm.yaml).
func (o *OCI) Fork(context.Context, snapshot.Snapshot, string, Limits) (Sandbox, error) {
	return nil, errors.New(o.name + ": OCI runtimes need Linux")
}
