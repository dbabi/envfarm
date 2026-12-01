<p align="center"><img src="mascot/banner.png" alt="envfarm banner: Kern, a pixel-art seedling in a wooden crate, next to the wordmark and the tagline reproducible sandboxes for agent episodes" width="640"></p>

<p align="center">
  <a href="https://github.com/dbabi/envfarm/actions/workflows/ci.yml"><img src="https://github.com/dbabi/envfarm/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/dbabi/envfarm" alt="License: Apache-2.0"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/dbabi/envfarm" alt="Go version"></a>
  <a href="STATUS.md"><img src="https://img.shields.io/badge/status-early%20alpha-orange" alt="Status: early alpha"></a>
</p>

# envfarm

> [!WARNING]
> **Early alpha.** Tested on one machine: a 4-vCPU, 6 GiB Ubuntu 26.04 VM on an Apple M5 Pro. The sample task uses a
> scripted policy and a stand-in model. No real model or agent has run in it yet, and a policy can still forge its
> grade ([#4](https://github.com/dbabi/envfarm/issues/4)).

A runner for many isolated, reproducible episodes of RL-style agent tasks. Each episode forks a sandbox from a
snapshot, runs a policy within a budget of CPU time, memory, processes and disk, and returns a scored result.
Replay the same seed and the result digest is identical.

[Quickstart](#quickstart) · [Architecture](docs/design/ARCHITECTURE.md) · [Plan](docs/design/PLAN.md) ·
[Threat model](docs/THREAT-MODEL.md) · [Results](results/README.md) · [Status](STATUS.md)

## What is envfarm

envfarm runs short, scored agent episodes on one Linux machine, 200 per run in the measured runs
([results/README.md](results/README.md)). It rests on four rules. Three are built today:

- **Every episode forks a snapshot (built).** A snapshot is a root filesystem named by the digest of its contents.
  Each episode gets a copy-on-write fork with a size-capped writable layer. The snapshot itself never changes.
- **The tape is the only network (built).** A sandbox has an empty network namespace. Its one way out is a Unix socket,
  where envfarm records calls to one fixed upstream, or replays them from a tape without contacting anything.
- **Budgets are CPU time (built).** Wall time stretches on a loaded host, so wall-clock timeouts fire at different
  points on different runs. CPU time stretches less, and the budget sits far above what a typical episode uses.
- **The policy never touches its grade (designed).** Today the grader runs after the policy has exited, with hidden
  tests mounted only for it. But it loads the policy's code, so a policy can forge a perfect score. Milestone 2
  scores in a fresh sandbox that never sees the policy's files.

## Status

v0 is built and measured, in one VM on an Apple silicon Mac. Episodes run on runc, crun or gVisor (runsc). The
sample task `fixtest` runs end to end. A scripted policy tries to fix a bug with patches from a stand-in model. A
grader then runs 3 visible and 6 hidden tests. [STATUS.md](STATUS.md) lists everything that works, with its
evidence.

**Works today**, in the VM:
- 200 episodes run at once on crun, all `ok` and within budget, with VM memory peaking at 3013 of 5901 MiB
  ([parallel-crun-all](results/runs/parallel-crun-all/vm-memory.txt)).
- Replays are deterministic: 20 replay runs, compared seed by seed, give the record's result digest for all 200
  seeds, on runc, crun and gVisor, at 4 to 200 at once ([determinism.txt](results/determinism.txt)). Without the tape,
  two live runs differ on 200 of 200 ([live-nondeterminism.txt](results/live-nondeterminism.txt)).
- The isolation and budget probes pass on all three runtimes: no network, no view of other sandboxes, an unchanged
  snapshot, and capped memory, CPU, disk and time ([probe/](results/probe/)).
- During a live crun run, a host process running as a sandbox's uid is refused the snapshot, another sandbox's
  layer, every episode socket, the sandbox cgroups and the runtime state ([host/reach.txt](results/host/reach.txt)).

Measured on the sample task, replaying 200 tapes 16 at a time, each row the median of 3 runs
([results/README.md](results/README.md)):

| runtime | episodes/min | episode wall p50 | CPU per episode | peak memory per episode | fork p50 |
|---|---|---|---|---|---|
| runc | 228 | 3.2 s | 0.57 s | 16.6 MiB | 1.2 ms |
| crun | 330 | 2.8 s | 0.52 s | 16.5 MiB | 1.4 ms |
| gVisor (runsc, systrap) | 69 | 12.5 s | 2.67 s | 28.1 MiB | 1.3 ms |

Other workloads loaded the Mac: its 1-minute load average was 67 before those repeats and 58 after
([host-load.txt](results/host-load.txt)). Five runc replays ran 16 at a time ([results/README.md](results/README.md)).
Their wall time ranged from 24.7 s to 54.3 s (2.2x), and CPU per episode from 0.37 s to 0.70 s (1.9x).

**Not yet:**
- A grade the policy can't forge (milestone 2, [#4](https://github.com/dbabi/envfarm/issues/4)).
- Counting each runtime's own memory in admission (milestone 3, [#2](https://github.com/dbabi/envfarm/issues/2)).
- x86_64, release downloads, and a real model server behind the tape (milestone 4).
- A seccomp allowlist and user namespaces (milestone 5).

## Why

- **RL needs many scored rollouts.** Each one should get a fresh environment and a hard budget, and the run should go
  on when one of them fails.
- **Results must replay.** To debug an episode, or to compare two policies on the same model answers, the same seed
  must give the same result. envfarm proves it with a digest, not a log.
- **The grade must be the grader's.** If a policy can print its own score, you can't trust any reward it gets.
- **Wall clocks lie on shared machines.** A budget in CPU time, read from the host's cgroup, stretches less than wall
  time when the host is busy.
- **What people use instead:** a Docker container per task with a harness (SWE-bench's harness, SWE-Gym, R2E-Gym),
  an agent shell in a sandbox (SWE-ReX, the OpenHands runtime), hosted sandboxes (E2B, Modal, Daytona), or HTTP
  record and replay in a test (vcrpy, go-vcr, mitmproxy). [ARCHITECTURE.md §1](docs/design/ARCHITECTURE.md#1-system-context)
  compares them.

## Quickstart

The quickstart replays the committed tapes of the sample task. Run every command from the root of a clone:
`git clone https://github.com/dbabi/envfarm && cd envfarm`. It runs on arm64 only until
[#29](https://github.com/dbabi/envfarm/issues/29) adds x86_64. It is not yet timed on a clean machine; milestone 4
times it ([#50](https://github.com/dbabi/envfarm/issues/50)).

### On an Apple silicon Mac (Lima VM)

You need an M3 or later on macOS 15 or later, for nested virtualization. You also need Lima 2.x with the
`ubuntu-26.04` template, Go 1.26.11, and free memory for a 6 GiB VM: `hack/vm.sh up` refuses to start when macOS
reports under 25% free. Linux runs in the VM; the Mac only builds.

1. Start the VM (4 vCPU, 6 GiB). It mounts this checkout read-only, with only `results/` and the tapes writable:
   ```sh
   hack/vm.sh up
   ```
2. Install the runtimes in the VM, then the pinned, checksum-verified gVisor:
   ```sh
   limactl shell envfarm -- sudo sh -c 'apt-get update && apt-get install -y runc crun bzip2'
   limactl shell envfarm -- sudo hack/install-gvisor.sh
   ```
3. Build envfarm and the snapshot (the Alpine 3.23.8 minirootfs, sha256-pinned, plus python3):
   ```sh
   make build
   limactl shell envfarm -- sudo hack/build-snapshot.sh
   ```
4. Replay 20 committed tapes:
   ```sh
   limactl shell envfarm -- sudo bin/envfarm-linux-arm64 run -runtime crun -mode replay -n 20 -out /tmp/envfarm-run
   ```
   It prints a one-row table: throughput, episode time, CPU and memory per episode, and outcome counts.

When you are done, `hack/vm.sh stop` frees the VM's memory. **`hack/vm.sh delete` deletes the VM and its disk.**

### On an arm64 Linux host

You need Ubuntu 26.04 with cgroup v2, root, and Go 1.26.11 or later, the version in `go.mod`. These are the steps the
CI `runtimes` job runs ([ci.yml](.github/workflows/ci.yml)):

```sh
sudo apt-get update && sudo apt-get install -y runc crun bzip2
sudo hack/install-gvisor.sh
sudo hack/build-snapshot.sh
go build -o bin/envfarm ./cmd/envfarm
sudo bin/envfarm run -runtime crun -mode replay -n 20 -out /tmp/envfarm-run
```

### Next

Below, `envfarm` is `sudo bin/envfarm` on a Linux host. On the Mac it is
`limactl shell envfarm -- sudo bin/envfarm-linux-arm64`, which runs it in the VM.

- Check that a second replay gives the same results:
  `envfarm run -runtime runc -mode replay -n 20 -out /tmp/envfarm-run2`, then
  `envfarm compare /tmp/envfarm-run/episodes.jsonl /tmp/envfarm-run2/episodes.jsonl`.
- `-mode live` runs against the stand-in model without recording.
- **`-mode record` writes tapes, and refuses to overwrite one unless you pass `-force`, which replaces it.** Pass
  `-tapes /tmp/envfarm-tapes` to keep the committed ones.
- `envfarm probe -runtime runsc` runs the isolation and budget probes.
- `envfarm trace /tmp/envfarm-run/episodes.jsonl > trace.json` writes a trace for ui.perfetto.dev.
- In the VM, `limactl shell envfarm -- sudo hack/bench.sh` reruns the measurements and **overwrites their committed
  files under `results/`**. It needs `make build` and the snapshot first. **`limactl shell envfarm -- sudo hack/bench.sh
  record` deletes the committed tapes and records new ones** (only that step runs).

## Features

### Built

| Feature | What it does |
|---|---|
| Snapshot forks | Each episode forks an overlayfs copy of a digest-named snapshot. The writable layer is a tmpfs capped in bytes and inodes. |
| Three runtimes | runc, crun and gVisor (`runsc`, systrap) behind one interface: Fork, Exec, Close. |
| No network but the tape | An empty network namespace; seccomp refuses every socket family but AF_UNIX, AF_INET and AF_INET6. |
| Record and replay | The tape matches each request on method, path, canonical body and occurrence. A replay never contacts the upstream. |
| Budgets | Memory, CPU share, processes and disk from one cgroup and one tmpfs per sandbox; CPU-time kills with wall-clock backstops. |
| Tape limits | 1000 exchanges or 16 MiB per episode, 16 in flight; past the caps, record and replay refuse at the same request. |
| Scheduler | FIFO admission by reserved memory and CPU; it retries only runtime failures, never an episode's result. |
| Result digests | One digest per episode over its deterministic fields; `envfarm compare` checks two runs seed by seed. |
| Grader | Runs after the policy, with files the policy never had, as `python3 -I -B`. It ignores planted modules, `.pth` files and bytecode ([grader-forge.txt](results/grader-forge.txt)). |
| Per-task policies | Each task's `policy/` is mounted read-only at `/opt/envfarm`, so a task needs no snapshot of its own. |
| Probes | Isolation, budgets, socket families and host state, on each runtime (`envfarm probe`); host reach (`hack/host-reach.sh`); grade forging (`hack/grader-forge.sh`). |
| Host isolation | Root-only parent directories for envfarm's state, sockets and cgroups; overlays mounted nosuid; unsafe paths refused. |
| Cleanup | Per-run locks; `envfarm sweep` removes a dead run's leftovers and never a live run's. |
| Traces | A span per phase, the runtime's start and the policy's first output, exported for Perfetto. |
| Test harness and CI | Fake-runtime unit tests; real-runtime tests on runc, crun and gVisor in the VM and in CI; `hack/bench.sh` for the runs, compares, probes and traces under `results/`. |

### Designed, not built

| Feature | Plan |
|---|---|
| A grade the policy can't forge | A runner beside the policy and a checker in a fresh sandbox (milestone 2). |
| Correct outcomes | Each runtime's memory counted in admission, budget headroom per Exec, framed digests (milestone 3). |
| Install on a Linux host | Signed release tarballs for both architectures, `envfarm doctor`, a task guide, a task's own snapshot, and a real model server behind the tape (milestone 4). |
| Containment for untrusted code | A seccomp allowlist, a user namespace per sandbox, a process cap on gVisor, a tape allowlist (milestone 5). |
| Density and scale | No runtime process outliving an episode, the density ceiling, results streamed as episodes end, and a 10,000-episode soak (milestone 6). |
| A first release | A benchmark on bare metal next to `docker run`, an outside review, and v1.0.0 (milestone 7). |

## Architecture

```
                 envfarm (root, on a Linux host)
  scheduler ── admits by reserved memory/CPU, retries runtime failures
      │
      ▼ per episode
  fork ─────── overlayfs: snapshot (lower, read-only) + tmpfs upper (disk and inode caps)
  cgroup ───── envfarm/<id>: memory.max, cpu.max, pids.max; counters for the result
  tape ─────── Unix socket (0600, sandbox uid; root's 0710 dir) → recorder (one upstream) or replayer
      │
      ├─ exec policy  (runc | crun | runsc; empty netns; socket at /run/envfarm; policy at /opt/envfarm)
      │    CPU-time kill at cpu_budget, wall-clock backstop
      ├─ digest /work/repo
      ├─ exec grader  (/grader mounted read-only, for this exec only; python3 -I, HOME=/tmp)
      └─ close: kill the cgroup, unmount, delete
  result ──── score, outcome, digests of trajectory, workspace and tape → one result digest
```

envfarm is one Go binary with no dependencies outside the standard library. The runtime is an interface. A microVM
backend needs it without a host-visible root, which is v2 work ([#34](https://github.com/dbabi/envfarm/issues/34)).
A result's digest leaves out timings, the runtime and the attempt number, so the same seed replayed on runc, crun or
gVisor gives the same digest. An episode a budget stops is scored 0, and its digest covers only the task, snapshot,
seed and outcome. [ARCHITECTURE.md](docs/design/ARCHITECTURE.md) has each component, its interface, and the
decisions with their evidence.

## Security model

envfarm runs untrusted policies. The table shows which of its rules are built:

| Rule | Status |
|---|---|
| 1. A sandbox has no network but the tape. | Built and probed on runc, crun and gVisor ([probe/](results/probe/): the `isolation` probe in each runtime's file, and `families-*.txt`). |
| 2. A sandbox has no privileges: no capabilities, no_new_privs, and uid 10000. | Built. `unshare` and `setuid(0)` get EPERM ([probe/](results/probe/)). envfarm doesn't check that uid 10000 has no account on the host. |
| 3. A sandbox can't hold more of the host than its budget. | Partly built: cgroup caps and a capped writable layer ([probe/](results/probe/)), and tape caps in unit tests ([bounds-tests.txt](results/host/bounds-tests.txt)). A cap on open tape connections and the flood evidence are [#46](https://github.com/dbabi/envfarm/issues/46). |
| 4. If a layer fails, a host process with the sandbox's uid is still refused envfarm's state, sockets, cgroups and other sandboxes' layers. | Built, probed during a crun run ([host/reach.txt](results/host/reach.txt)). The checkout, with the hidden tests and the tapes, isn't probed. |
| 5. The policy can't forge its grade. | Partly built. Planted files are ignored, but code in the graded file still forges ([grader-forge.txt](results/grader-forge.txt)). The fix is milestone 2. |
| 6. Syscalls are allowlisted, and each sandbox has its own host uid range. | Designed (milestone 5). |

Known limits of what is built today:
- runc and crun share the host kernel, and seccomp is a denylist. A kernel exploit escapes the container.
- With runc or crun, uid 10000 in the sandbox is uid 10000 on the host.
- The runtime's own processes are outside the sandbox cgroup, and admission doesn't count them. 200 runc sandboxes at
  once ran the VM out of memory ([parallel-runc-all](results/runs/parallel-runc-all/README.txt),
  [shim/](results/shim/runtime-process-rss.txt)).
- gVisor's sentry doesn't refuse forks at the process limit; memory.max stops a fork bomb instead
  ([probe/runsc.txt](results/probe/runsc.txt)).
- On a busy host, vCPU steal inflates CPU time; an episode near its budget could change outcome
  ([#10](https://github.com/dbabi/envfarm/issues/10)).
- A tape is trusted input. Anyone who can write the tape directory decides what an episode sees.

Read the [threat model](docs/THREAT-MODEL.md) and [ARCHITECTURE.md §13](docs/design/ARCHITECTURE.md#13-security-model).
Report security problems privately, as [SECURITY.md](SECURITY.md) says.

## Roadmap

envfarm is built in milestones, in this order. Each ends with a gate a run can check. From this plan on
(2026-12-01), a gate must pass before the next milestone starts. [PLAN.md](docs/design/PLAN.md) has every gate, and
the GitHub [milestones](https://github.com/dbabi/envfarm/milestones) track them.

1. **Gates and true claims: in progress.** CI gates every merge on three runtimes, the VM can't write the checkout,
   and the host stays out of reach. Left: the in-sandbox flood evidence and a record-retry fix.
2. **Grades a policy can't forge: next.** The forge suite landed before this plan. The split grader starts when
   milestone 1's gate passes.
3. **Correct outcomes and one baseline: planned.** Runtime memory in admission, budget headroom, an agent-shaped
   task, framed digests, then one regeneration of `results/`.
4. **Install and use on a Linux host: planned.** x86_64, signed release tarballs, `envfarm doctor`, a task guide
   with a task's own snapshot, and a real model server behind the tape. `v0.1.0` ships at its end, for trusted
   policies only.
5. **Containment for untrusted policies: planned.** A seccomp allowlist, user namespaces and gVisor's process cap.
   Three outside users try `v0.1.0` meanwhile, and their verdict decides what comes next.
6. **Density and scale: planned.** No runtime process outliving an episode, the density ceiling, streamed results,
   and a 10,000-episode soak.
7. **Benchmark and first release: planned.** Bare-metal numbers, an outside review, and the signed `v1.0.0`.

## Contributing

envfarm is early, and the design still changes. Issues and pull requests are welcome.

- Read [AGENTS.md](AGENTS.md): every change starts with an issue, lands on a branch `issue-<n>-<slug>` through a pull
  request, and merges only when CI's `test` and `lint` jobs are green.
- Run `make test lint` on the Mac or a Linux host before you send a change. `make lint` also needs shellcheck.
- For any change to `internal/runtime`, `internal/cgroup` or `hack/`, also run `make vm-test` on the Mac, with the VM
  up and the snapshot built (Quickstart steps 1 to 3).
- Docs follow [docs/STYLE.md](docs/STYLE.md). Every number cites its evidence under `results/`.
- Report security problems privately, as [SECURITY.md](SECURITY.md) says. Do not put any details in a public issue.

## License

Apache-2.0. See [LICENSE](LICENSE). The seccomp clone rules follow agentbox's task profile (Apache-2.0, same author).

<p align="center"><img src="mascot/envfarm-mascot.png" alt="Kern, the envfarm mascot: a seedling peeking out of a wooden crate" width="128"></p>

<p align="center">Kern is envfarm's mascot. Its <a href="mascot/README.md">style guide</a> has the story, the palette and the files.</p>
