# Status

Early alpha, v0. Updated 2026-12-01.

## Works (with evidence under results/)

- **200 parallel episodes, isolated and within budget.** 200 sandboxes ran at once on crun in the 6 GiB VM, all
  `ok`, with VM memory peaking at 3013 of 5901 MiB (`results/runs/parallel-crun-all/`).
- **Deterministic replay.** 20 replay runs matched the runc record on 200 of 200 seeds, on runc, crun and runsc,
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
- **Bounds on what a sandbox can make the host hold, in unit tests.** The tape server caps exchanges in flight at 16
  (extra ones wait, none refused) and counts refused requests toward the tape limit. `tape.Load` refuses an oversized
  tape, the workspace digest caps paths and depth, and recording refuses to overwrite a tape without `-force`. The
  layer tmpfs caps inodes: ENOSPC after 32759 empty files on runc and crun (`results/probe/`). The in-sandbox flood
  is still open ([#46](https://github.com/dbabi/envfarm/issues/46)).
- **Isolation and budgets** on runc, crun and runsc (`results/probe/`): loopback-only network, 1 visible pid, no
  cross-sandbox files, an unchanged snapshot, unshare and setuid EPERM. Memory OOM-kills at 64 MiB, and the cgroup holds CPU to
  0.25 (gVisor's own clock misreads it as 0.61), disk gets ENOSPC at 16 MiB, and the timeout kills at 1.0 s. A fork bomb gets EAGAIN after 31 forks, at the
  32-process cap, on runc and crun; on gVisor the sentry doesn't enforce the process cap, and memory.max OOM-kills the
  bomb.
- **Planted files can't forge the grade:** the `tasks/forge` attacks run as real episodes on runc, crun and runsc
  (`results/grader-forge.txt`). Shadow modules, a `.pth` in the policy's home and planted bytecode are all ignored
  (the honest 5 of 9). But code the policy writes into stats.py still runs in the grader's process, so four attacks
  (print-and-exit, patched asserts, patched results, an always-equal object) still forge a perfect 9 of 9,
  indistinguishable from the correct solution, and reading the grader's hidden file scores 9 too. Closing that is
  [#4](https://github.com/dbabi/envfarm/issues/4) PR 2: a runner beside the policy and a checker in a fresh sandbox.
- **Tests:** unit tests for the scheduler, tape (record/replay), episode runner, cgroup, snapshot, report and fake
  model. `go vet`, gofmt, staticcheck (darwin/arm64 and linux/arm64), shellcheck and govulncheck are clean
  (`results/lint.txt`; CI runs staticcheck for linux/amd64 only), and `go test -race` passes in CI
  (`results/ci/run-46509288950.log`). The real-runtime tests pass as root in the VM on runc, crun and runsc
  (`results/vm-test.txt`).

## Next

The plan to v1 is [docs/design/PLAN.md](docs/design/PLAN.md): seven gated milestones, each a GitHub
[milestone](https://github.com/dbabi/envfarm/milestones) whose description starts with its gate.
[docs/design/ARCHITECTURE.md](docs/design/ARCHITECTURE.md) holds the design and the evidence for each decision.

1. Finish milestone 1, Gates and true claims: a cap on open tape connections, the in-sandbox flood evidence, and
   the family and flood probes in CI ([#46](https://github.com/dbabi/envfarm/issues/46)); the record-retry fix
   ([#57](https://github.com/dbabi/envfarm/issues/57)).
2. Milestone 2, Grades a policy can't forge: the runner beside the policy and the checker in a fresh sandbox
   ([#4](https://github.com/dbabi/envfarm/issues/4), part 2). Its design was reviewed through five lenses
   ([ARCHITECTURE.md §8](docs/design/ARCHITECTURE.md#8-grading)).

## Blocked

- **The x86_64 benchmark** ([#53](https://github.com/dbabi/envfarm/issues/53)) needs an x86_64 bare-metal machine, and
  the clean-machine quickstart ([#50](https://github.com/dbabi/envfarm/issues/50)) needs a fresh machine of each
  architecture (PLAN, Needs you, item 3).
- **The outside review** ([#54](https://github.com/dbabi/envfarm/issues/54)) needs a reviewer, and signed releases
  ([#55](https://github.com/dbabi/envfarm/issues/55)) need the owner's key (PLAN, Needs you, items 1 and 5).
- **Out of scope for v1** and labelled `v2`: the KVM runs ([#7](https://github.com/dbabi/envfarm/issues/7)), a microVM
  backend ([#1](https://github.com/dbabi/envfarm/issues/1)) and many hosts ([#6](https://github.com/dbabi/envfarm/issues/6)).
  On this Mac, `runsc-kvm` passes the probes, but a 16-concurrent replay crashed the VZ VM (`results/kvm/`).
