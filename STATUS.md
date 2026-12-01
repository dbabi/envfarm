# Status

Early alpha, v0. Updated 2026-11-30.

## Works (with evidence under results/)

- **200 parallel episodes, isolated and within budget.** 200 sandboxes ran at once on crun in the 6 GiB VM, all
  `ok`, with VM memory peaking at 3013 of 5901 MiB (`results/runs/parallel-crun-all/`).
- **Deterministic replay.** All 20 replay runs matched the runc record on 200 of 200 seeds, on runc, crun and runsc,
  at 4 to 200 episodes at once (`results/determinism.txt`). Two live runs, with no tape, differ on 200 of 200
  (`results/live-nondeterminism.txt`).
- **Throughput and per-episode cost table:** `results/README.md`.
- **Per-phase timing and traces.** Each episode records a span per phase (setup, fork, policy exec, digest, grade,
  close) and the policy's runtime-start and first-line times. `envfarm trace` writes a Perfetto trace; the cold-start
  breakdown at 16 and 200 episodes at once is in `results/startup/cold.md`.
- **A failed isolation layer still reaches nothing on the host.** envfarm's base, sandbox, state, cgroup and socket
  directories are 0700 root-owned, so a host process running as a sandbox's uid (10000) is refused the snapshot,
  another sandbox's layer, every episode's socket, the sandbox cgroups and the runtime state; as root each succeeds
  (`results/host/reach.txt`). The overlay is mounted nosuid, and a snapshot or work path with `,` or `:` is refused.
- **A sandbox can't flood or bloat the host.** The tape server caps concurrent connections (extra ones wait, none
  refused) and counts refused requests toward the tape limit, so a flood ends in tape-full. `tape.Load` refuses an
  oversized tape, the layer tmpfs caps inodes (ENOSPC at ~32k empty files on runc and crun, `results/probe/`), the
  workspace digest caps paths and depth, and recording refuses to overwrite a tape without `-force`.
- **Isolation and budgets** on runc, crun and runsc (`results/probe/`): loopback-only network, 1 visible pid, no
  cross-sandbox files, an unchanged snapshot, unshare and setuid EPERM. Memory OOM-kills at 64 MiB, CPU is held to
  0.25, disk gets ENOSPC at 16 MiB, and the timeout kills at 1.0 s. A fork bomb gets EAGAIN after 31 forks, at the
  32-process cap, on runc and crun; on gVisor the sentry doesn't enforce the process cap, and memory.max OOM-kills the
  bomb.
- **Planted files can't forge the grade:** the `tasks/forge` attacks run as real episodes on runc, crun and runsc
  (`results/grader-forge.txt`). Shadow modules, a `.pth` in the policy's home and planted bytecode are all ignored
  (the honest 5 of 9). But code the policy writes into stats.py still runs in the grader's process, so four attacks
  (print-and-exit, patched asserts, patched results, an always-equal object) still forge a perfect 9 of 9,
  indistinguishable from the correct solution, and reading the grader's hidden file scores 9 too. Closing that is
  [#4](https://github.com/dbabi/envfarm/issues/4) PR 2: a runner beside the policy and a checker in a fresh sandbox.
- **Tests:** unit tests for the scheduler, tape (record/replay), episode runner, cgroup, snapshot, report and fake
  model; `go vet`, `go test -race`, gofmt, staticcheck (darwin/arm64 and linux/arm64), shellcheck and govulncheck
  are clean (`results/lint.txt`; CI runs staticcheck for linux/amd64 only). The
  real-runtime tests pass as root in the VM on runc, crun and runsc (`results/vm-test.txt`).

## Next

The plan is [docs/ROADMAP.md](docs/ROADMAP.md): five milestones and 32 issues. The first milestone,
[M1 Gates and true claims](https://github.com/dbabi/envfarm/milestone/1), comes first:

1. [#12](https://github.com/dbabi/envfarm/issues/12): make CI start on push and pull_request (only manual runs start it today), and fix the doc claims that
   go past their evidence.
2. [#13](https://github.com/dbabi/envfarm/issues/13): mount the checkout read-only in the VM before any attack code runs there.
3. [#15](https://github.com/dbabi/envfarm/issues/15), [#4](https://github.com/dbabi/envfarm/issues/4), [#16](https://github.com/dbabi/envfarm/issues/16): probe every socket family, score in a sandbox that never sees the policy's
   files, and shrink what a sandbox can reach on the host.
4. [#14](https://github.com/dbabi/envfarm/issues/14), [#17](https://github.com/dbabi/envfarm/issues/17): run every runtime suite on gVisor in CI, and fuzz the parsers a sandbox can reach.

## Blocked

- **KVM runs** ([#7](https://github.com/dbabi/envfarm/issues/7)) need an x86 KVM host and three changes first: a
  runtime option for `hack/bench.sh` (its steps fix their runtimes), an amd64 target in `make build`, and an x86_64
  pin in `hack/build-snapshot.sh` (it accepts aarch64 only). On this Mac, `runsc-kvm` passes the probes, but a
  16-concurrent replay crashed the VZ VM (`results/kvm/`).
