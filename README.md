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
> scripted policy and a stand-in model. No real model or agent has run in it yet.

A runner for many isolated, reproducible environments for RL-style agent tasks. Each episode forks a sandbox from a
snapshot, runs a policy within a CPU, memory, process and disk budget, and returns a scored result. Replay the same
seed and the result digest is identical, because the episode's only network is a record-and-replay tape.

[Getting started](#getting-started) · [Threat model](docs/THREAT-MODEL.md) · [Results](results/README.md) ·
[Decisions](DECISIONS.md) · [Status](STATUS.md)

## What envfarm does

- **Forks every episode from a snapshot.** A snapshot is a root filesystem named by the digest of its contents. Each
  episode gets an overlayfs copy-on-write fork with a size-capped writable layer. The snapshot itself never changes.
- **Runs each episode on runc, crun or gVisor.** The runtime is an interface (fork, exec, close), so a microVM
  backend can plug in later.
- **Gives the episode no network.** Each sandbox has an empty network namespace. The only network path the probes
  found is a Unix socket where envfarm records calls to one fixed upstream, or replays them from a tape without
  contacting anything. A seccomp rule refuses `socket()` outside AF_UNIX, AF_INET and AF_INET6, so AF_VSOCK, AF_NETLINK
  and the rest can't open on runc, crun or gVisor ([results/probe/](results/probe/families-runc.txt)).
- **Budgets in CPU time, not wall time.** On a loaded host wall time stretches, so wall-clock timeouts fire at
  different points on different runs. CPU time stretches much less, and the budget sits far above what an episode
  uses, so the outcome doesn't change with load.
- **Scores with a grader the policy never sees.** The grader runs after the policy has exited, in the same sandbox,
  with hidden tests mounted only for it. Three file-planting attacks, run on the Mac against a copy of the grader,
  didn't change the grade; code the policy writes into the graded file still runs (#4).

## Works today

- 200 episodes of the sample task run at once in one 6 GiB VM on crun, all `ok` and within budget, with VM memory
  peaking at 2.9 GiB ([parallel-crun-all](results/runs/parallel-crun-all/vm-memory.txt)).
- Replays are deterministic: all 20 replay runs give the record's result digest for all 200 seeds, on runc, crun and
  gVisor, including the 200-at-once run ([determinism.txt](results/determinism.txt)).
- Without the tape the same seeds differ: two live runs against the sampling stand-in model differ on 200 of 200
  ([live-nondeterminism.txt](results/live-nondeterminism.txt)).
- Isolation and budget probes pass on all three runtimes: no network, no view of other sandboxes, an unchanged
  snapshot, and capped memory, CPU, disk and time; processes are capped on runc and crun, and on gVisor memory.max
  stops a fork bomb ([probe/](results/probe/)).
- A scheduler admits episodes by reserved memory and CPU, retries only runtime failures, and reports throughput and
  per-episode cost ([results/README.md](results/README.md)).

## Not yet

- A microVM backend. `/dev/kvm` works in the VM, but gVisor on KVM there crashed the VM at 16 concurrent sandboxes
  ([results/kvm/](results/kvm/README.txt)). The KVM runs wait for an x86 host ([#1](https://github.com/dbabi/envfarm/issues/1), [#7](https://github.com/dbabi/envfarm/issues/7)).
- Running across hosts ([#6](https://github.com/dbabi/envfarm/issues/6)), and process-memory snapshots: a fork today copies the filesystem, not a running process.
- A seccomp allowlist and user namespaces. Today it is a denylist, and uid 10000 in the sandbox is uid 10000 on the
  host ([#3](https://github.com/dbabi/envfarm/issues/3)).
- Counting the runtime's own memory in admission. Each runc process holds about 26 MiB outside the sandbox cgroup,
  and 200 runc sandboxes at once ran the VM out of memory ([parallel-runc-all](results/runs/parallel-runc-all/README.txt),
  [shim/](results/shim/runtime-process-rss.txt), [#2](https://github.com/dbabi/envfarm/issues/2)).
- A real model or agent behind the tape.

The plan for all of this is [docs/ROADMAP.md](docs/ROADMAP.md): five milestones and 32 issues.

## Results

Sample task `fixtest`: fix an off-by-one in `median()` in a small Python repo. The scripted policy runs the
visible tests, asks the model for a patch, applies it, and repeats for up to 4 steps. The grader runs 3 visible and
6 hidden tests. Budget per episode: 64 MiB, 0.25 CPU, 32 processes, a 16 MiB writable layer (each Exec also gets a
fresh /tmp of 32 MiB and /dev/shm of 16 MiB, bounded by the 64 MiB), and 30 CPU-seconds for the
policy plus 15 for the grader. All runs replay the same 200 tapes with 16 episodes at a time (16 × 0.25 CPU = the
VM's 4 cores). Each row is the median of 3 runs:

| runtime | episodes/min | episode wall p50 | CPU per episode | peak memory per episode | fork p50 (mounts and cgroup) |
|---|---|---|---|---|---|
| runc | 228 | 3.2 s | 0.57 s | 16.6 MiB | 1.2 ms |
| crun | 330 | 2.8 s | 0.52 s | 16.5 MiB | 1.4 ms |
| gVisor (runsc, systrap) | 69 | 12.5 s | 2.67 s | 28.1 MiB | 1.3 ms |

The episodes score 0.814 on average, and 87 of 200 are fully solved. The rows come from the `rep-*` runs in
[results/README.md](results/README.md), which also has the runs at 4 to 200 at once. The repeats ran round-robin
while other workloads kept the Mac's load average between 58 and 67 ([host-load.txt](results/host-load.txt)); at a
load near 22, earlier in the same pass, crun replayed the same 200 episodes at 705 per minute and runc at 485.
For the same runc replay, wall time ranged from 25 s to 54 s (2.2x) and mean CPU per episode from 0.37 s to
0.70 s (1.9x). Under that load the busiest episode, on gVisor, was charged 25.5 CPU-seconds for policy and grader together
(budgets: 30 and 15), against 2.67 s for the median gVisor repeat: in a VM, time the host takes the vCPU away is still charged
to the guest's task ([#10](https://github.com/dbabi/envfarm/issues/10)).

## Getting started

You need a Mac with Apple silicon (M3 or later) on macOS 15 or later, for nested virtualization. You also need Lima
2.x with the `ubuntu-26.04` template, Go 1.26.11, and about 8 GiB of free memory. Everything runs in one Lima VM; the
Mac only builds.

1. Start the VM (4 vCPU, 6 GiB). It mounts this checkout read-only, with only `results/` and the tapes writable, and
   refuses an older VM that has the checkout writable:
   ```sh
   hack/vm.sh up
   ```
2. Install the runtimes in the VM:
   ```sh
   limactl shell envfarm -- sudo sh -c 'apt-get update && apt-get install -y runc crun bzip2'
   ```
   For gVisor, download `gvisor.tar.bz2` and `gvisor.tar.bz2.sha512` from a release directory such as
   `https://storage.googleapis.com/gvisor/releases/release/20261123.2/aarch64/`, check the sum, unpack it to
   `/usr/local/lib/gvisor` and link `/usr/local/lib/gvisor/runsc` into `/usr/local/bin`.
3. Build envfarm and the snapshot (the Alpine 3.23.8 minirootfs, sha256-pinned, plus python3 from the Alpine
   repository):
   ```sh
   make build
   limactl shell envfarm -- sudo hack/build-snapshot.sh
   ```
4. Replay the 200 committed tapes:
   ```sh
   limactl shell envfarm -- sudo bin/envfarm-linux-arm64 run -runtime crun -mode replay -n 200 -out /tmp/envfarm-run
   ```
   It prints a one-row table: throughput, episode time, CPU and memory per episode, and outcome counts.
5. Check that a second replay gives the same results:
   ```sh
   limactl shell envfarm -- sudo bin/envfarm-linux-arm64 run -runtime runc -mode replay -n 200 -out /tmp/envfarm-run2
   limactl shell envfarm -- bin/envfarm-linux-arm64 compare /tmp/envfarm-run/episodes.jsonl /tmp/envfarm-run2/episodes.jsonl
   ```

More commands, all in the VM:
- `-mode live` runs against the stand-in model without recording.
- **`-mode record` overwrites `tasks/fixtest/tapes`.** Pass `-tapes /tmp/envfarm-tapes` to keep the committed ones.
- `sudo bin/envfarm-linux-arm64 probe -runtime runsc` runs the isolation and budget probes.
- `sudo hack/bench.sh` reruns the replays and live runs under `results/runs/`, the determinism compares, the probes
  and the runtime memory sample, against the committed record. It doesn't rerun `record-runc`, and
  `parallel-runc-all` is only a note from an earlier commit.
- **`sudo hack/bench.sh record` deletes the committed tapes and records new ones** (only that step runs). The
  committed results came from `sudo hack/bench.sh record vm replay runtimes live density reps probe shim`.

When you are done, `hack/vm.sh stop`. **`hack/vm.sh delete` deletes the VM and its disk.**

## How it works

```
                 envfarm (root, in the VM)
  scheduler ── admits by reserved memory/CPU, retries runtime failures
      │
      ▼ per episode
  fork ─────── overlayfs: snapshot (lower, read-only) + tmpfs upper (disk cap)
  cgroup ───── envfarm/<id>: memory.max, cpu.max, pids.max; counters for the result
  tape ─────── Unix socket (0600, sandbox uid; root's 0710 dir) → recorder (one upstream) or replayer
      │
      ├─ exec policy  (runc | crun | runsc; empty netns; socket at /run/envfarm)
      │    CPU-time kill at cpu_budget, wall-clock backstop
      ├─ digest /work/repo
      ├─ exec grader  (/grader mounted read-only, for this exec only; python3 -I, HOME=/tmp)
      └─ close: kill the cgroup, unmount, delete
  result ──── score, outcome, digests of trajectory, workspace and tape → one result digest
```

A result's digest covers the task, snapshot, seed, outcome, policy exit code, score, passed and total tests, steps,
and the digests of the trajectory, workspace and tape. It leaves out timings, the runtime and the attempt number, so
the same seed replayed on runc, crun or gVisor gives the same digest, and in results/ it does for every seed. An
episode that a budget stops (timeout, CPU, memory, tape limit) is scored 0, and its digest covers only the task,
snapshot, seed and outcome, because how far it got depends on the host. Two limits apply:
- The budget counts everything in the sandbox's cgroup, gVisor's sentry and gofer included (about 4.7x the CPU and
  11 MiB more memory per episode here). An episode near its budget can end `ok` on runc and be stopped on gVisor.
- A record that a budget stopped saves a tape that ends where the kill landed, so replaying that seed can end
  differently (for example in `tape-miss`). In results/ no episode was stopped, but under heavy host load one
  came close to its CPU budgets; how its 25.5 CPU-seconds split between policy and grader isn't recorded
  ([#10](https://github.com/dbabi/envfarm/issues/10), [#18](https://github.com/dbabi/envfarm/issues/18)).

## Similar projects

- **SWE-bench's harness, SWE-Gym, R2E-Gym:** run agent tasks in Docker containers and grade them with tests.
  envfarm adds per-episode budgets in CPU time, a tape as the only network, and a digest that proves a replay matched.
- **SWE-ReX, OpenHands runtime:** give an agent a sandboxed shell. envfarm runs batches of scored episodes, not one
  interactive session.
- **E2B, Modal, Daytona:** hosted sandboxes with an API. envfarm is a local runner, and its runtime layer is open to
  swap (runc, crun, gVisor today).
- **vcrpy, go-vcr, mitmproxy:** record and replay HTTP inside a test process or on a network. envfarm's tape sits on
  the far side of a Unix socket from a sandbox with only its own loopback, so the tape is the episode's only network
  path (for what else could get out, see the [known limits](docs/THREAT-MODEL.md#known-limits)).
- **gVisor, runc, crun, Firecracker:** the isolation layers themselves. envfarm uses the first three and is shaped to
  add the fourth.

## License

Apache-2.0. See [LICENSE](LICENSE). The seccomp clone rules follow agentbox's task profile (Apache-2.0, same author).

<p align="center"><img src="mascot/envfarm-mascot.png" alt="Kern, the envfarm mascot: a seedling peeking out of a wooden crate" width="128"></p>

<p align="center">Kern is envfarm's mascot. Its <a href="mascot/README.md">style guide</a> has the story, the palette and the files.</p>
