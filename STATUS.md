# Status

Early alpha, v0. Updated 2026-11-30.

## Works (with evidence under results/)

- **200 parallel episodes, isolated and within budget.** 200 sandboxes ran at once on crun in the 6 GiB VM, all
  `ok`, with VM memory peaking at 3013 of 5901 MiB (`results/runs/parallel-crun-all/`).
- **Deterministic replay.** All 20 replay runs matched the runc record on 200 of 200 seeds, on runc, crun and runsc,
  at 4 to 200 episodes at once (`results/determinism.txt`). Two live runs, with no tape, differ on 200 of 200
  (`results/live-nondeterminism.txt`).
- **Throughput and per-episode cost table:** `results/README.md`.
- **Isolation and budgets** on runc, crun and runsc (`results/probe/`): loopback-only network, 1 visible pid, no
  cross-sandbox files, an unchanged snapshot, unshare and setuid EPERM. Memory OOM-kills at 64 MiB, CPU is held to
  0.25, disk gets ENOSPC at 16 MiB, and the timeout kills at 1.0 s. A fork bomb gets EAGAIN after 31 forks, at the
  32-process cap, on runc and crun; on gVisor the sentry doesn't enforce the process cap, and memory.max OOM-kills the
  bomb.
- **Planted files can't forge the grade:** shadow test modules, a `.pth` in the policy's home and planted bytecode
  each forge a perfect score against the grader as it was before the review, and score the honest 5 of 9 now
  (`results/grader-forge.txt`). Code the policy writes into stats.py itself still runs in the grader (#4).
- **Tests:** unit tests for the scheduler, tape (record/replay), episode runner, cgroup, snapshot, report and fake
  model; `go vet`, `go test -race`, gofmt, staticcheck (darwin and linux), shellcheck and govulncheck are clean. The
  real-runtime tests pass as root in the VM on runc, crun and runsc (`results/vm-test.txt`).

## Next

Each item is a GitHub issue.

1. [#2](https://github.com/dbabi/envfarm/issues/2): count each runtime's own process memory in admission. Measured:
   about 26 MiB per runc process and 2.4 MiB per crun process (`results/shim/`). Or start the runtime inside the
   sandbox cgroup, so 200 runc sandboxes don't run the VM out of memory.
2. [#1](https://github.com/dbabi/envfarm/issues/1): a Firecracker backend behind the same `runtime.Runtime`
   interface, and restore-to-first-exec measured against the overlay fork.
3. [#3](https://github.com/dbabi/envfarm/issues/3): a seccomp allowlist and user namespaces with idmapped mounts.
4. [#4](https://github.com/dbabi/envfarm/issues/4): a grader whose score the policy's code can't forge.
5. [#10](https://github.com/dbabi/envfarm/issues/10): CPU budgets that the host's vCPU steal can't inflate. Under a
   host load average near 60, one gVisor episode was charged 25.5 of its 30 CPU-seconds.
6. [#5](https://github.com/dbabi/envfarm/issues/5), [#6](https://github.com/dbabi/envfarm/issues/6),
   [#9](https://github.com/dbabi/envfarm/issues/9): a sweep of leftovers after a killed run, several hosts, and a
   framed snapshot digest.

## Blocked

- **KVM runs** ([#7](https://github.com/dbabi/envfarm/issues/7)) need an x86 KVM host and three changes first: a
  runtime option for `hack/bench.sh` (its steps fix their runtimes), an amd64 target in `make build`, and an x86_64
  pin in `hack/build-snapshot.sh` (it accepts aarch64 only). On this Mac, `runsc-kvm` passes the probes, but a
  16-concurrent replay crashed the VZ VM (`results/kvm/`).
