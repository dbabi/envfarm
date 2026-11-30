#!/bin/sh
# Rebuilds results/README.md from the summary.json of every run under results/runs/. Run it on the Mac (it uses go run).
set -eu

HERE=$(cd "$(dirname "$0")/.." && pwd)
cd "$HERE"
GO=${GO:-go}

tmp=$(mktemp "${TMPDIR:-/tmp}/envfarm-results.XXXXXX")
trap 'rm -f "$tmp"' EXIT
{
	cat <<'EOF'
# Results

Every run below was made by `hack/bench.sh` inside the envfarm Lima VM (Ubuntu 26.04, 4 vCPU, 5901 MiB, kernel 7.0)
on an Apple M5 Pro, in one pass on the current commit. Each run directory holds the full command (`command.txt`),
its stdout and stderr, `episodes.jsonl` (one scored result per episode, trajectory included) and `summary.json`.
The Mac was shared with other workloads (its load averages are in `host-load.txt`), so wall-clock columns vary
between identical runs; `rep-*` repeats each runtime 3 times.

Columns: `slots` is the cap on episodes running at once (0: memory and CPU reservations decide, which on this VM is
16 x 0.25 CPU). `episode p50 / p95` is the wall time of one episode from fork to close. `CPU ms/episode` and
`peak mem` are read from the episode's cgroup, so they include the runtime's in-sandbox processes (for runsc, the
sentry and gofer) but not the `runc run`/`crun run` process outside it (see shim/).

## Runs

EOF
	$GO run ./cmd/envfarm table results/runs/*/summary.json
	cat <<'EOF'

`parallel-runc-all` has no row: on an earlier commit, 200 runc sandboxes at once ran the VM out of memory
(results/runs/parallel-runc-all/README.txt), so `hack/bench.sh` runs the 200-at-once step on crun.

## Other evidence

- `determinism.txt`: every replay compared with the runc record, seed by seed (`envfarm compare`).
- `grader-forge.txt`: three ways a policy could forge its grade by planting files, each run against the grader as
  it was before the review and as it is now (`hack/grader-forge.sh`, on the Mac).
- `sched-stress.txt`: the scheduler tests, 300 runs under the race detector.
- `snapshot-packages.txt`: the Alpine packages in the snapshot.
- `host-load.txt`: the Mac's load averages before and after the bench.
- `live-nondeterminism.txt`: two live runs (no tape) compared.
- `probe/`: isolation and budget probes per runtime (`envfarm probe`).
- `shim/`: memory of the runtime processes outside the sandbox cgroups.
- `vm-test.txt`: the real-runtime tests, run as root in the VM (`make vm-test`).
- `00-vm-probe.txt`: the VM's kernel, `/dev/kvm`, cgroup controllers and memory.
- `kvm/`: gVisor on nested KVM, from an earlier commit: it crashed the VM under load.
EOF
} > "$tmp"
mv "$tmp" results/README.md
trap - EXIT
echo "wrote results/README.md"
