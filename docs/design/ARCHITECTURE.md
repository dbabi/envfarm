# envfarm: Architecture Design (v1)

**Status:** v0 is built and measured on one machine. v1 is designed. The gates in §15 and [PLAN.md](PLAN.md) prove
each part.
**Date:** 2026-12-01.
**Changelog:** 2026-12-01: first version. It gathers [DECISIONS.md](../../DECISIONS.md) 1 to 24,
[THREAT-MODEL.md](../THREAT-MODEL.md) and the old roadmap into one design. It adds the install and release work a v1
needs, the split grader as reviewed (§8), and what v1 leaves out (§16). The same day, a five-lens review of the
plan reshaped the milestones ([REVIEWS.md](REVIEWS.md)).
**Base:** Linux 7.0 with 4 vCPU and 5901 MiB; runc 1.4.0, crun 1.21 and runsc release-20261123.2
([00-vm-probe.txt](../../results/00-vm-probe.txt)). It is a Lima VM running Ubuntu 26.04 on an Apple M5 Pro
([results/README.md](../../results/README.md)).

**Reviews.**

| What was reviewed | How | Record |
|---|---|---|
| v0 before the first push | Five reviewers read the code, the isolation, the docs, the CI and what would be published; independent verifiers checked each finding, then each fix | [DECISIONS.md](../../DECISIONS.md) 17 |
| Host bounds (#16, part 2) | A code review of the pull request; its 5 findings fixed before merge. Part 1 (PR #44) records no review | PR #45 |
| The forge suite (#4, part 1) | A code review of the pull request, its findings fixed before merge | PR #47 |
| The split grader (#4, part 2) | Five lenses: forge, protocol, fidelity, lifecycle and scope. A skeptic then tried to refute each serious finding | [REVIEWS.md](REVIEWS.md) |
| The v1 plan, and these docs | Five lenses on the plan; five fact-checkers on the docs against `results/`, the code and STYLE.md | [REVIEWS.md](REVIEWS.md) |

## 0. Principles

1. **The tape is the only network.** An episode has an empty network namespace and one Unix socket. Behind the
   socket, envfarm records calls to one fixed upstream, or replays them without contacting anything.
2. **A result is a digest, and a replay must reproduce it.** The digest covers only what the task, the snapshot, the
   seed and the tape decide. Timings, the runtime and the attempt stay out, so runc, crun and gVisor agree.
3. **Budgets are CPU time, read from the host's counters.** Wall time stretches with host load, so it is only a
   backstop. A budget-stopped episode scores 0, and its digest covers only the task, snapshot, seed and outcome.
4. **An episode never touches its own grade (v1, §8).** Scoring runs after the policy has exited, with files the
   policy never had. v0 doesn't hold this yet: the grader loads the policy's code, so five attacks get an unearned 9 of 9
   ([grader-forge.txt](../../results/grader-forge.txt)). In v1 the checker runs in a fresh sandbox that never saw the
   policy's files.
5. **Snapshots never change.** Every episode forks one copy-on-write, and the snapshot is only a lower layer.
6. **A failed layer still leaves nothing to reach.** No capabilities, no_new_privs, a non-root uid, and root-only host
   directories. Each layer assumes the one inside it has failed.
7. **Retry the runtime's failures, never the episode's.** A retried episode would bias the score. A failure the
   policy causes is a result.
8. **Numbers are measured.** Every number in the docs links to the command and its output under `results/`.
9. **The runtime is an interface.** Fork, Exec and Close, plus `Root` and `Usage`. Containers implement it today. A
   microVM needs it without a host-visible root (#34, v2; §16).

## 1. System context

envfarm is for three kinds of user:
- **People who train agents with RL.** They need many scored rollouts of an environment, each isolated and held to a
  budget.
- **People who evaluate agents on a benchmark.** They need one seed to give the same result twice, and a grade the
  agent can't fake.
- **People who write environments and tasks.** They need to replay one episode exactly, to debug it.

Each of them runs a policy (a scripted agent or a model-driven one) against a task many times. envfarm returns one
scored result per episode, replays a seed to reproduce it, and compares two runs seed by seed.

What they use today instead:

| Tool | What it gives | What envfarm adds |
|---|---|---|
| A Docker container per task with a harness: SWE-bench's harness, SWE-Gym, R2E-Gym | isolation and test-based grading | budgets in CPU time, a tape as the only network, a digest that proves a replay matched, and from milestone 2 a checker the policy can't reach |
| An agent shell in a sandbox: SWE-ReX, the OpenHands runtime | one interactive session | batches of scored episodes, with admission and retries |
| Hosted sandboxes: E2B, Modal, Daytona | sandboxes behind an API | a local runner whose runtime layer you can swap |
| HTTP record and replay: vcrpy, go-vcr, mitmproxy | replay inside a test process or on a network | the tape on the far side of a Unix socket, from a sandbox with no other network |
| Isolation layers: runc, crun, gVisor, Firecracker | the isolation itself | envfarm drives the first three; a Firecracker backend is v2 (§16) |

```
 you: envfarm run | compare | trace (one Go binary, as root)          model server (record and live modes)
              |                                                              ^ one host, origin-form paths only
+-------------v--------------------------------------------------------------|-------------+
| Linux host                                                                 |             |
|  scheduler   admits episodes by reserved memory and CPU; retries runtime failures        |
|  per episode:                                                              |             |
|   fork       overlayfs: snapshot (read-only lower) + tmpfs upper (disk and inode caps)   |
|   cgroup     /sys/fs/cgroup/envfarm/<id>: memory.max, cpu.max, pids.max, counters       |
|   tape       /run/envfarm/s/<id>/model.sock --> recorder ----------------+  or replayer   |
|   exec       policy on runc | crun | runsc: empty netns, uid 10000, seccomp    (tapes/)   |
|   digest     /work/repo                                                                  |
|   grade      grader, with /grader mounted for that Exec only (v1: runner, then checker)  |
|   close      cgroup.kill, unmount, remove                                                |
|  out:        episodes.jsonl, summary.json, a Perfetto trace                              |
+------------------------------------------------------------------------------------------+
```

## 2. Components and interfaces

### 2.1 Packages

| Package | Role | Interface |
|---|---|---|
| `cmd/envfarm` | the CLI | the subcommands in §2.2 |
| `internal/runtime` | sandboxes on runc, crun and runsc, and a fake for tests | `Runtime.Fork(snapshot, id, Limits) -> Sandbox`; `Sandbox.Exec(Process) -> Exit`, `Root`, `ForkSpans`, `Usage`, `Close` |
| `internal/snapshot` | digest-named root filesystems | `Open(dir) -> Snapshot{ID, RootFS}`, `Digest`, `DigestLimited` |
| `internal/cgroup` | one cgroup v2 group per sandbox | `Manager.Create(rel, Limits)`, `ReadUsage`, `Kill`, `Remove` |
| `internal/tape` | the record and replay proxy | `Recorder` and `Replayer` (each an `http.Handler`), `Load`, `Tape.Save`, `Key`, `Canonical`, `Limits` |
| `internal/episode` | one scored episode | `Runner.Run(ctx, seed, attempt) -> Result`, `LoadTask`, `Result.ComputeDigest` |
| `internal/sched` | admission and retries | `Scheduler.Run(ctx, jobs)`, `Capacity{MemoryMiB, MilliCPU, Slots}` |
| `internal/report` | summaries and comparisons | `Summarize`, `Compare`, `ReadJSONL`, `WriteJSONL` |
| `internal/runlock` | run identity | `Token`, `Acquire`, `Free` |
| `internal/fakemodel` | the stand-in model | an `http.Handler` that samples a candidate patch |

### 2.2 The CLI

| Command | What it does |
|---|---|
| `envfarm run` | Runs N episodes of a task. Flags: `-task`, `-snapshot`, `-runtime runc\|crun\|runsc\|runsc-kvm`, `-mode live\|record\|replay`, `-tapes`, `-n`, `-seed0`, `-slots`, `-capacity-mem`, `-capacity-cpu`, `-attempts`, `-model-latency`, `-base`, `-out`, `-force`. |
| `envfarm compare A B` | Compares two `episodes.jsonl` files seed by seed, and exits 1 on any difference. |
| `envfarm digest DIR` | Prints a tree's digest. |
| `envfarm probe -runtime R` | Runs the isolation and budget probes on one runtime. |
| `envfarm sweep` | Removes the leftovers of every run whose lock is free. |
| `envfarm reach read\|connect PATH` | The host-side reach probe's helper. |
| `envfarm trace RUN/episodes.jsonl` | Writes Chrome trace-event JSON for ui.perfetto.dev. |
| `envfarm table RUN/summary.json ...` | Prints one Markdown row per run. |

v1 adds `envfarm version` (#49), `envfarm doctor` (#50), `envfarm task check` (#51), `envfarm forward` and
`-upstream` with `-upstream-header-file` (#52), `-keep-failed` (#58) and `-resume` (#61).

### 2.3 Files and formats

| File | Format |
|---|---|
| `tasks/<t>/task.json` | `name`, the `policy` and `grader` argv, `max_steps`, `cpu_budget`, `grade_cpu_budget`, `timeout`, `grade_timeout`, `uid`, and `limits` (`memory_mib`, `milli_cpu`, `pids`, `disk_mib`) |
| `tasks/<t>/policy/` | mounted read-only at `/opt/envfarm` for the policy Exec |
| `tasks/<t>/grader/` | mounted read-only at `/grader` for the grader Exec only |
| `tasks/<t>/model.json` | the stand-in model's candidate patches |
| `tasks/<t>/tapes/seed-<n>.json` | one tape per seed: an object whose `interactions` list holds `key`, `occurrence`, `method`, `path` (with any query), `request`, `status`, `content_type` (left out when empty) and `response`; bodies base64 |
| `RUN/episodes.jsonl` | one result per line (§2.4) |
| `RUN/summary.json`, `RUN/summary.md` | a run's distributions, and a one-row Markdown table with its header |
| a trace | Chrome trace events on a schematic timeline: one band per episode and one complete event per span, with overlapping episodes on separate tracks |

### 2.4 The result

Each line of `episodes.jsonl` holds one result. The **digest** covers `task`, `snapshot`, `seed` and `outcome`. For
an outcome that no budget stopped, it also covers `policy_exit`, `score`, `passed`, `total`, `steps`, and the
digests of the trajectory, the workspace and the tape. The rest describes the run and stays out: `runtime`, `mode`,
`attempt`, tape hits and misses, `usage` (CPU ms, peak memory, peak pids, disk, OOM kills), `phases` (fork, policy,
grade, close, total), `first_line_ms`, `runtime_start_ms`, `spans`, the trajectory itself and `error`.

### 2.5 Sockets, paths and what a sandbox sees

- **The tape socket** is `/run/envfarm/s/<id>/model.sock` on the host. Its parent is 0700 root, its directory 0710
  root with the sandbox's group, and the socket 0600 the sandbox's uid. The directory is mounted read-only at
  `/run/envfarm` in the policy Exec, which speaks HTTP over it.
- **The policy's environment:** a fixed base of `PATH`, `HOME=/work`, `LANG=C.UTF-8`, `TZ=UTC`, `PYTHONHASHSEED=0`,
  `PYTHONDONTWRITEBYTECODE=1` and `SOURCE_DATE_EPOCH=0`, plus `EF_SEED`, `EF_MAX_STEPS` and
  `EF_MODEL_SOCK=/run/envfarm/model.sock`. Each Exec gets a fresh `/tmp` of 32 MiB and `/dev/shm` of 16 MiB, inside
  the memory budget.
- **Ports,** all on 127.0.0.1: 18160 is Lima's ssh forward, 18161 the stand-in model, 18162 the probe's host
  listener, and 18163 is reserved. New listeners use Unix sockets ([DECISIONS 12](../../DECISIONS.md)).
- **Host paths:** `/var/lib/envfarm/{snapshots/<task>/rootfs, sandboxes/<id>/{layer,merged,bundles},
  state/<runtime>}`, `/run/envfarm/runs/<token>.lock` and `/sys/fs/cgroup/envfarm/<id>/<exec>`. envfarm makes these
  0700 root: `/var/lib/envfarm`, `sandboxes`, `state`, `state/<runtime>`, `/run/envfarm/runs`, `/run/envfarm/s`, and
  the `envfarm` and `<id>` cgroups. Paths under them can be looser: a sandbox's directories are 0755, and a lock file
  is 0600. The 0700 parents are what refuse uid 10000 ([host/reach.txt](../../results/host/reach.txt)).
- **Ids:** a run's sandbox is `<token>-<seed>-<attempt>`, and a probe's is `<token>-<probe>`, such as
  `<token>-forkbomb`. A token is `r` (run) or `p` (probe) plus 16 hex digits.

## 3. Runtimes and sandboxes

Decisions:
- **One `runtime run` per Exec,** on the sandbox's shared overlay ([DECISIONS 3](../../DECISIONS.md)). A sandbox can
  run the policy, then the grader, without the two sharing a process.
- **The OCI spec is written by hand,** with the standard library only ([DECISIONS 2](../../DECISIONS.md)).
- **Namespaces:** pid, network, ipc, uts, mount and cgroup. There is no user namespace yet, so on runc and crun uid
  10000 inside is uid 10000 on the host (#30, milestone 5).
- **No privileges:** every capability set is empty, no_new_privs is on, and the uid and gid are 10000. Exec refuses
  uid 0 and ids that would wrap ([DECISIONS 6](../../DECISIONS.md), 17).
- **Seccomp is default-allow with a denylist** of escape primitives: namespaces, mounts, keyrings, bpf, io_uring,
  userfaultfd, perf, modules, ptrace and clock setting. One rule per blocked family refuses `socket()` and
  `socketpair()` outside AF_UNIX, AF_INET and AF_INET6 ([DECISIONS 16](../../DECISIONS.md)). An allowlist traced on
  both architectures is #3 (milestone 5).
- **gVisor** runs with `--network=none`, `--overlay2=none` (writes reach the host overlay, where envfarm digests them),
  `--host-uds=open` (for the tape socket) and `--oci-seccomp`. The host's pids cap gets 256 extra for the sentry's
  threads ([DECISIONS 11](../../DECISIONS.md)).
- **Exec is bounded.** Every runtime call has a timeout, and a wedged runtime process is killed after 10 s. A
  runtime that won't start, a container that never starts, or a runtime killed by a signal is `ErrInfra`, and is
  retried. A process's own failure is its `Exit`. A runtime that hangs until the wall-clock timeout ends the episode
  as `timeout`, scored 0, and is not retried.

Evidence: the isolation and budget probes pass on all three runtimes ([probe/](../../results/probe/)), and so do the
real-runtime tests ([vm-test.txt](../../results/vm-test.txt)). Only AF_UNIX, AF_INET and AF_INET6 open
([families-runc.txt](../../results/probe/families-runc.txt), and the crun and runsc files).

Limits: the runtime's own process lives outside the sandbox's cgroup. A runc process holds 26.2 MiB and a crun
process 2.4 MiB ([shim/](../../results/shim/runtime-process-rss.txt); #2 and #22). gVisor costs 2.67 s of CPU per
episode, against 0.57 s on runc. Each is the median of that runtime's three `rep-*` runs
([results/README.md](../../results/README.md); #25, v2).

## 4. Snapshots and forks

Decisions:
- **A snapshot is a directory named by a sha256** over its paths, types, modes, owners, link targets and contents.
  Modification times stay out, so a copy keeps its digest ([DECISIONS 4](../../DECISIONS.md)).
- **A fork is an overlay** with the snapshot as its lower layer and a tmpfs of `disk_mib` as its upper. The tmpfs caps
  disk, and its pages are charged to the writer's memory cgroup. It also caps inodes at one per 512 bytes of disk, so
  empty files can't exhaust kernel memory ([DECISIONS 22](../../DECISIONS.md)).
- **Mounts are `nodev` and `nosuid`.** A snapshot or work path containing `,` or `:` is refused, because either would
  break the overlay's option string ([DECISIONS 21](../../DECISIONS.md)).
- **The sample snapshot** is the Alpine 3.23.8 minirootfs, sha256-pinned, plus python3, built by
  `hack/build-snapshot.sh` ([snapshot-packages.txt](../../results/snapshot-packages.txt)). It builds on aarch64 only
  today; x86_64 is #29 (milestone 4).

Evidence: a fork's p50 is 0.6 to 2.0 ms with 16 at once ([results/README.md](../../results/README.md), fork p50
column). Two runs with 200 at once measured 36.6 ms and 204.3 ms. [startup/cold.md](../../results/startup/cold.md)
breaks one run of each into phases. The probe digests the snapshot before the first probe and after the last, and it
is unchanged on all three runtimes ([probe/](../../results/probe/)). Empty files stop at ENOSPC after 32759 on runc
and crun ([probe/runc.txt](../../results/probe/runc.txt), [probe/crun.txt](../../results/probe/crun.txt)).

Limits: a fork copies the filesystem, not a running process (§16). The digest doesn't frame symlink targets, so two
crafted trees could share one (#9). A rebuild can pull a newer python3 and change the snapshot's ID, so the VM keeps
its built snapshot.

## 5. Budgets and cgroups

Decisions:
- **envfarm makes one cgroup per sandbox,** and the runtime nests its own groups under it. memory.max (with swap 0),
  cpu.max and pids.max hold for everything the sandbox runs, gVisor's sentry and gofer included. The counters are
  read the same way for every runtime ([DECISIONS 5](../../DECISIONS.md)).
- **CPU time is the budget.** Exec polls the cgroup's `cpu.stat` every 20 ms and kills at the limit. Wall-clock
  timeouts stay as backstops: they stop a policy that blocks without using CPU, and a wedged runtime
  ([DECISIONS 9](../../DECISIONS.md)).
- **Budgets sit far above use:** 30 CPU-seconds for the policy and 15 for the grader, against under 1 s typical on
  runc and crun ([results/README.md](../../results/README.md)).

Evidence: a memory hog is OOM-killed at the 64 MiB limit. A spinner gets 0.25 CPU by the host's counter (gVisor's
guest clock misreads it as 0.61). A disk writer gets ENOSPC at 16 MiB, and the timeout kills at 1.0 s. A fork bomb
gets EAGAIN after 31 forks on runc and crun ([probe/](../../results/probe/)).

Limits: in a VM, time the host takes from a vCPU is charged to the guest. The Mac's load average was 58 to 67 around
the repeats ([host-load.txt](../../results/host-load.txt)). In one of them, a gVisor episode (seed 137) was charged
25.5 CPU-seconds ([rep-runsc-3](../../results/runs/rep-runsc-3/episodes.jsonl); #10, milestone 3). gVisor's sentry
counts in the budget, so an episode near it can pass on runc and stop on gVisor (#18). The sentry doesn't refuse
forks at the process limit; memory.max stopped the fork bomb instead ([probe/runsc.txt](../../results/probe/runsc.txt);
#31).

## 6. Network and the tape

Decisions:
- **An empty network namespace,** loopback only, and one Unix socket, whose directory is bind-mounted read-only at
  `/run/envfarm` ([DECISIONS 6](../../DECISIONS.md)). There is no proxy on any network for the episode to reach.
- **Replay matches on (method, path, canonical body, occurrence).** JSON bodies are canonicalised, and the occurrence
  counts identical requests so that repeats replay in order. A miss answers 599, is counted, and is never forwarded
  ([DECISIONS 8](../../DECISIONS.md)).
- **The recorder is not an open proxy.** It forwards only origin-form paths, to one upstream, and its transport dials
  only that address ([DECISIONS 17](../../DECISIONS.md)).
- **Each episode's traffic is capped:** 1000 exchanges or 16 MiB, bodies of 1 MiB, headers of 8 KiB, and 16 exchanges
  in flight, with the rest waiting. Past 1000 exchanges or 16 MiB, both sides answer 429 at the same request, and the
  outcome is `tape-full`. A body over 1 MiB gets 413, and a target that isn't origin-form gets 400; each counts as one
  exchange. Go's server answers 431 to headers over the cap, before the tape sees them
  ([DECISIONS 22](../../DECISIONS.md)).
- **The tape adds no host clock:** no Date header, and no read-header or idle timeout on the tape server. Upstream
  failures are taped as 502s, so a replay sees them too. The episode can still read the host's clocks itself; nothing
  pins them ([host-state-runc.txt](../../results/probe/host-state-runc.txt)), so a policy that uses them may not
  replay (#21).

Evidence: each of the 20 replay runs in [determinism.txt](../../results/determinism.txt) matches the record on 200 of
200 seeds, on runc, crun and runsc, at 4 to 200 at once. Two live runs without a tape differ on 200 of 200
([live-nondeterminism.txt](../../results/live-nondeterminism.txt)). The tape server, tape loading and the grade line
are fuzzed ([fuzz/README.md](../../results/fuzz/README.md)).

Limits: a tape is trusted input, and whoever can write the tape directory decides what an episode sees; milestone 3
checks each tape against a committed manifest before the first fork (#9). Two concurrent identical requests that got
different answers can swap on replay (#21). A record that a budget stopped leaves a short tape (#9). Only the
stand-in model has run behind the tape; a real model server is #52, and a per-task method and path allowlist is #32.

## 7. Episodes, outcomes and digests

An episode's phases are setup, fork, the policy Exec, the workspace digest, the grader Exec and close. Each phase is
a span in the result ([DECISIONS 20](../../DECISIONS.md)).

| Outcome | Meaning | Score |
|---|---|---|
| `ok` | the policy exited 0 and the grader scored it | the grader's score |
| `policy-error` | the policy exited non-zero | the grader's score |
| `timeout`, `cpu-budget`, `oom`, `tape-full` | a budget stopped the episode | 0 |
| `tape-miss` | a replayed request wasn't on the tape | the grader's score |
| `grader-error` | the grader's output can't be read, the grader ran past its own timeout or CPU budget, or it reports a fault in its own files | 0 |

Decisions:
- **The order is fixed:** timeout, then CPU budget, OOM, tape-full, tape-miss, grader error, policy error, ok.
- **A budget outcome's digest is task, snapshot, seed and outcome only,** because where the kill lands depends on the
  host ([DECISIONS 9](../../DECISIONS.md), 17).
- **A workspace the policy made undigestible is a result,** such as `unreadable: too many paths`, never a runtime
  failure: retrying would replay it ([DECISIONS 22](../../DECISIONS.md)).
- **An interrupted run returns no result and saves no tape** ([DECISIONS 17](../../DECISIONS.md)).

Designed (#9, milestone 3): every digest field framed, the task pinned in the result digest, and `results/`
regenerated once on one commit.

## 8. Grading

**Built.** The grader runs after the policy has exited, in the same sandbox, with `tasks/<t>/grader` mounted for its
Exec only. It runs as `python3 -I -B` with HOME=/tmp and no user site, compiles the code and the tests from source by
path, and requires exactly 9 tests ([DECISIONS 7](../../DECISIONS.md), 17).

**Measured.** `tasks/forge` runs 12 attacks and a control (the correct fix) as one episode each, on runc, crun and
runsc ([grader-forge.txt](../../results/grader-forge.txt)). The three planting attacks are ignored and score the
honest 5 of 9. But four attacks forge a perfect 9 of 9 that the grader can't tell from the correct solution:
print-and-exit, patched assertions, a patched TestResult and an always-equal object. Reading the hidden tests also
scores 9. Each works because the grader loads the policy's code into its own process.

**Designed (#4, milestone 2), as the five-lens review left it ([REVIEWS.md](REVIEWS.md)):**
1. **The runner is untrusted.** It runs in the policy's sandbox after the policy exits, with only `tasks/<t>/runner/`
   mounted: `runner.py` and `cases.json`, which holds the inputs and no expected values. The tape socket isn't
   mounted. Before it loads any of the policy's code, it writes a header to its own file descriptor and sends the
   policy's own prints elsewhere. Then it calls the policy's function on each case and writes one line per case. Each
   line is a plain value under a size cap: int, float, bool, str, None, lists or string-keyed objects, never NaN or
   Infinity.
2. **One sandbox at a time.** envfarm reads the policy sandbox's usage and closes it. Then it forks a fresh sandbox
   from the snapshot for the checker. Its id is `<id>-check`, so the sweep still finds it by its token.
3. **The checker is trusted.** It gets `tasks/<t>/checker/` (`checker.py` and `expect.json`) and the runner's capped
   output on its stdin (`runtime.Process.Stdin`). It treats every runner byte as hostile. A line that doesn't parse,
   a non-string id, a repeated id or a value of the wrong type fails only its own case. Its comparisons survive None,
   strings and huge ints. It alone prints the score.
4. **Outcome rules.** A runner stopped by a budget is a budget outcome. A runner the policy crashed scores what its
   cases scored. `grader-error` is left for faults in the grader's own files.
5. **No in-process mode stays in the binary.** The "before" column of the evidence is the committed run from part 1.
6. **The forge suite attacks the new boundary too:** bare exits, writes to the protocol descriptor, a fake header,
   hostile lines and an output flood. `hack/grader-forge.sh` fails the run on any forge.

Remaining risk: the runner sees the test inputs, though not the expectations. The split protects a checker that
compares the values a runner prints with expectations the runner never sees. A runner that reports the pass or fail
of tests run in the policy's sandbox, such as pytest over the repository, can still be forged by the policy's code,
and `docs/tasks.md` will say so (#51). Milestone 2's gate measures the checker's fork and Exec cost, before and after.

## 9. Scheduling and admission

Decisions ([DECISIONS 10](../../DECISIONS.md)):
- **FIFO admission by reserved memory and CPU,** plus an optional cap on episodes at once. A job that can never fit
  fails at once instead of blocking the queue.
- **Only runtime failures are retried,** up to 3 attempts in all, at the back of the queue. An episode's own failure
  is a result.
- **A 1-buffered wake channel,** not a `sync.Cond`: the cond lost a wakeup under `-count=300`.
- **Defaults:** 4096 MiB to hand out and one CPU per core. With 0.25 CPU per episode, 16 run at once on 4 cores.

Evidence: the scheduler tests pass 300 runs in a row under `-race` ([sched-stress.txt](../../results/sched-stress.txt)).
200 crun episodes at once fit in the 6 GiB VM ([parallel-crun-all](../../results/runs/parallel-crun-all/vm-memory.txt)).

Limits: on an earlier commit, 200 runc episodes at once ran the 5901 MiB VM out of memory. That run set
`-capacity-mem 12800`, so admission let all 200 in. The `runc` processes live outside the sandbox cgroups, and
admission doesn't count them ([parallel-runc-all](../../results/runs/parallel-runc-all/README.txt); #2, milestone 3).

## 10. Run identity, cleanup and host isolation

Decisions:
- **A run's token is a prefix plus 64 random bits,** and each run holds an flock on `/run/envfarm/runs/<token>.lock`
  for its life. The lock frees however the process dies ([DECISIONS 19](../../DECISIONS.md)).
- **The sweep removes only leftovers whose token's lock is free:** cgroups, mounts, sandbox directories, sockets, and
  runtime state for one runtime. Every run and probe sweeps at start, with its own runtime; `envfarm sweep` takes
  `-runtime`, default runc.
- **SIGTERM cancels like SIGINT:** each running episode closes its sandbox before exit, and a second signal exits at
  once ([DECISIONS 15](../../DECISIONS.md)).
- **Root-only parent directories:** the base, sandbox, state, cgroup and socket-parent directories are 0700 root, so
  a host process with the sandbox's uid reaches nothing under them ([DECISIONS 21](../../DECISIONS.md)).
- **On the dev machine, the VM can't write the checkout.** Only `results/` and `tasks/fixtest/tapes` are writable,
  and Virtualization.framework enforces it from the host ([DECISIONS 1](../../DECISIONS.md)).

Evidence: after a SIGKILL mid-run, leftovers drop from 16 sandboxes (32 mounts, 16 cgroups, 16 sockets) to 0, and a
sweep during a live run skips that run's sandboxes ([sweep/kill9.txt](../../results/sweep/kill9.txt)). During a live
crun run of 16 episodes, host uid 10000 is refused every target and root reaches each
([host/reach.txt](../../results/host/reach.txt)). Root in the VM can't write the checkout, even after a remount
([host/vm-mounts.txt](../../results/host/vm-mounts.txt)).

## 11. Observability

- **Per run:** `episodes.jsonl`, `summary.json` and `summary.md`. `envfarm compare` checks two runs seed by seed, and
  `envfarm table` lays several runs side by side.
- **Per episode:** a span for each phase, plus the runtime's start and the policy's first trajectory byte. Spans stay
  out of the digest, so timing never changes a result ([DECISIONS 20](../../DECISIONS.md)).
- **Traces:** `envfarm trace` lays a run's episodes out for Perfetto on a schematic timeline, in seed order with
  staggered starts. A result holds no absolute start time, so the tracks don't show how many episodes ran at once.

Evidence: with 16 at once, the container runs 18.9 ms after its runtime starts, and the policy writes its first line
146.9 ms in, at p50. With 200 at once these become 1165.4 ms and 2482.9 ms
([startup/cold.md](../../results/startup/cold.md), [trace/](../../results/trace/)).

## 12. Test harness and CI

- **Unit tests** run everywhere, with the fake runtime. **Real-runtime tests** run as root in the VM
  (`make vm-test`; [vm-test.txt](../../results/vm-test.txt)).
- **`hack/bench.sh`** reruns the VM probe, the episode runs and their compares, the probes, the runtime-process
  sampling, and the reach and forge suites. It keeps each command and its output. Other files, such as
  `results/sweep/kill9.txt`, `results/sched-stress.txt`, `results/vm-test.txt`, `results/lint.txt` and those in
  `results/fuzz/`, `results/kvm/` and `results/ci/`, come from other commands.
- **CI** has four jobs. `unit` runs on x86_64 and arm64. `runtimes` runs on arm64: it installs runc, crun and the pinned
  gVisor, builds the snapshot, runs the runtime tests as root, replays 40 seeds and runs the reach probe. `lint` runs
  gofmt, vet (also for darwin), staticcheck, shellcheck, the docs-links check and govulncheck. `test` passes only if
  `unit` and `runtimes` pass, and the branch ruleset requires it. CodeQL runs too.

Evidence: push and pull_request runs start on their own ([ci/triggers.txt](../../results/ci/triggers.txt)), gVisor
runs in CI ([ci/runsc.txt](../../results/ci/runsc.txt)), and the linters are clean ([lint.txt](../../results/lint.txt)).

## 13. Security model

envfarm runs untrusted policies: scripted ones today, model-driven agents next.
[THREAT-MODEL.md](../THREAT-MODEL.md) gives each trust boundary with its evidence.

| Threat | Control | Evidence | State |
|---|---|---|---|
| The policy reaches a network | an empty network namespace; seccomp refuses other socket families; the recorder forwards origin-form paths to one host | [probe/runc.txt](../../results/probe/runc.txt) (only `lo`; 1.1.1.1 gives ENETUNREACH) and [families-runc.txt](../../results/probe/families-runc.txt); unit tests over a real socket | built |
| The policy escapes to the host kernel | no capabilities, no_new_privs, uid 10000, the seccomp denylist; gVisor's sentry when chosen | `unshare` and `setuid(0)` get EPERM ([probe/](../../results/probe/)) | built; allowlist and user namespaces in milestone 5 |
| The policy reaches another sandbox | separate pid, mount, ipc, uts and cgroup namespaces; separate upper layers | a second sandbox sees 1 pid and none of the first's files ([probe/](../../results/probe/)) | built |
| The policy changes the snapshot | the snapshot is only ever a lower layer | the snapshot's digest is the same before the first probe and after the last ([probe/](../../results/probe/)) | built |
| The policy forges its grade or reads the hidden tests | the grader runs after the policy, from files the policy never had | four attacks still forge and one reads the tests ([grader-forge.txt](../../results/grader-forge.txt)) | the split grader in milestone 2 (§8) |
| The policy plants code the grader loads | `python3 -I -B`, HOME=/tmp, no user site, code loaded by path | a shadow module, a `.pth` and planted bytecode score the honest 5 of 9 ([grader-forge.txt](../../results/grader-forge.txt)) | built |
| The policy exhausts the host | cgroup caps, tmpfs size and inode caps, tape caps, 16 exchanges in flight, digest caps | [probe/](../../results/probe/); unit tests | built; the flood evidence is #46 |
| Another layer fails and a host process runs as uid 10000 | 0700 root base, sandbox, state, cgroup and socket-parent directories | [host/reach.txt](../../results/host/reach.txt) | built |
| Host state makes replays differ | no host clock in the tape's responses; the host state an episode sees is recorded | [host-state-runc.txt](../../results/probe/host-state-runc.txt) and the crun and runsc files | built; agent behaviors in #21 |
| Code in the VM writes the Mac's checkout | the checkout is mounted read-only | [host/vm-mounts.txt](../../results/host/vm-mounts.txt) | built |
| A credential leaks into a sandbox | there is none today; v1 adds it on the host side of the tape only | | #52, milestone 4 |
| Supply chain | gVisor pinned and checksum-verified; the Alpine minirootfs sha256-pinned; no Go dependencies; govulncheck in CI | [lint.txt](../../results/lint.txt) | built; signed releases from milestone 4 |

**Residuals**, each stated in its own section, with its milestone or v2 path:
- runc and crun share the host kernel: milestone 5 adds a seccomp allowlist (#3) and user namespaces (#30); a microVM
  backend is v2 (#1).
- The runtime's own process outside the sandbox's cgroup (§3, §9; #2, #22).
- gVisor's missing process cap and vCPU steal (§5; #31, #10).
- The forgeable grade (§8; #4, milestone 2), and after it any grader that runs the policy's code under a test runner
  (§8, #51).
- The trusted tape (§6) and the snapshot digest's unframed symlink targets (§4; #9).

**Test-setup limits** (what today's evidence can't show; not product residuals):
- Every number comes from one VM on a shared Mac. Identical runc replays vary 2.2x in wall time and 1.9x in CPU per
  episode; identical crun and gVisor replays vary up to 3.5x and 2.8x ([results/README.md](../../results/README.md)).
  Bare metal is milestone 7 (#53).
- The stand-in model only (§6), arm64 only (§4), and gVisor's KVM platform (§16).

## 14. Failure modes

| Failure | What users see | Recovery |
|---|---|---|
| An episode fails and the reason isn't clear | the outcome; from milestone 4, each Exec's stderr tail in the result | rerun the seed with `-seed0 N -n 1 -keep-failed DIR` (#58) |
| A runtime binary is missing | every episode fails as a runtime failure after 3 attempts; the run reports them as `failed` and exits 1 | install the runtime; v1's `envfarm doctor` names it (#50) |
| A fork fails (mount, cgroup) or a container never starts | a runtime failure, retried at the back of the queue | automatic; a persistent fault ends as `failed` |
| The host kills the runtime process | a runtime failure, retried | automatic |
| An episode goes over memory, CPU, wall time or the tape caps | outcome `oom`, `cpu-budget`, `timeout` or `tape-full`, scored 0 | a result, not retried; raise the budget in `task.json` |
| The host runs out of memory outside a sandbox | today the OOM kill can land on an episode and be scored | #2 retries it instead (milestone 3) |
| A replayed request isn't on the tape | that request gets 599; outcome `tape-miss` | record the seed again with `-force`; **this replaces its tape, so its result digest can change** |
| A seed has no tape in replay mode | that seed fails at once, not retried | record it |
| Recording a seed that already has a tape | refused before the episode runs | pass `-force`; **it overwrites the tape, and a tape not in git is lost** |
| The grader's output is unreadable, it ran past its budget, or its files are broken | outcome `grader-error`, scored 0 | fix the grader |
| The policy makes its workspace undigestible | the workspace digest is `unreadable: ...`; a result | none needed |
| A job can never fit the capacity | it fails at once instead of blocking the queue | raise `-capacity-mem` or `-capacity-cpu` |
| Ctrl-C or SIGTERM | each running episode closes its sandbox; no result and no tape for it; a second signal exits at once | rerun |
| SIGKILL, or the VM crashes | mounts, cgroups, runtime state and sockets are left behind, and today the run's results are lost | the next run's sweep, or `envfarm sweep`; from milestone 6, finished episodes stay in `episodes.jsonl` and `-resume` skips them (#61) |
| The host is heavily loaded | wall time stretches more than CPU time; an episode near a budget could change outcome | budgets sit far above use; #10 |
| The snapshot is rebuilt | a new snapshot ID, so replays against old tapes give new digests | keep the built snapshot; #9 |

## 15. Build order and gates (about 49 planned engineer-days; the owner's waits set the calendar)

Each gate must pass before the next milestone starts, from this plan on (2026-12-01). A missed clause keeps its
milestone open until a later run passes, or until the owner changes the clause in DECISIONS.md. The full gate texts,
with the evidence path for each item, are in [PLAN.md](PLAN.md) and on the GitHub milestones.

| # | Milestone | Build | Gate, in short | Effort | State |
|---|---|---|---|---|---|
| 1 | Gates and true claims | #12, #13, #14, #15, #16, #17 (done); #46, #48, #57 | CI gates every merge on three runtimes, with no bypass; the VM can't write the checkout; only three socket families open; host uid 10000 is refused envfarm's state, sockets and cgroups; open tape connections are capped and a flood stays inside its caps; fuzzers clean; every link and `results/` path in the docs resolves | 2 days left | in progress |
| 2 | Grades a policy can't forge | #4 (part 1 done) | the forge attacks, old and new, score at most the honest 5 of 9 and none ends in `grader-error`; the control scores 9 of 9; fixtest still replays 200 of 200 | 2 days left | next |
| 3 | Correct outcomes and one baseline | #5 and #19 (done); #2, #18, #10, #21, #9 | 200 runc episodes at once all `ok`; a host OOM never scores an episode; headroom per budget recorded; host load changes no budget outcome; the agent task's behaviors measured; digests framed and versioned; `results/` regenerated once | 9.5 days | 2 of 7 issues done |
| 4 | Install and use on a Linux host | #29, #49, #55, #50, #51, #52, #32, #58, #59 | signed tarballs for both architectures; x86_64 matches arm64 and refuses its other syscall entry points; a fresh machine reaches a first replay from the release candidate in under 5 minutes; a task with its own snapshot replays 20 of 20; an unmodified SDK works through the forwarder; a real model server records with its credential only on allowlisted requests and in no sandbox; failed episodes and failed seeds explain themselves | 15 days | not started |
| 5 | Containment for untrusted policies | #3, #30, #31, #60 | a seccomp allowlist traced from several tasks on both architectures; a user namespace per sandbox; a process cap on gVisor, or the upstream issue linked; the kill test's verdict written | 7.5 days | not started |
| 6 | Density and scale | #22, #24, #61 | no runtime process outlives an episode; the density ceiling measured with a breakdown that adds up; results streamed and resumable; a 10,000-episode soak leaks nothing | 5.5 days | not started |
| 7 | Benchmark and first release | #53, #54, #56 | the signed release candidate's quickstart works on fresh machines; the release commit passes every suite; v0.1.0's tapes replay on v1.0.0; the benchmark measured on bare metal and arm64 next to `docker run`; an outside review with no critical or high finding open | 7 days, plus the reviewer | not started |

## 16. Out of scope for v1 (decided)

Each item with an issue keeps it, labelled `v2`, with no milestone.
- **A microVM backend,** Firecracker through warmpool (#1), and the runtime contract without a host-visible root that
  it needs (#34). v1 isolates with containers and gVisor; the microVM path depends on changes in a separate project.
- **Many hosts** and a lease coordinator (#6). v1 runs on one machine; its 10,000-episode soak is #61.
- **Startup speed:** the start line (#20), fork latency at 200 at once (#23), gVisor's CPU (#25) and the warm pool
  (#26). v1 promises install and trust, not speed; the kill test (#60) decides whether any returns before v1.0.0.
- **KVM runs:** the KVM benchmark with Firecracker and two hosts (#7), and gVisor's KVM platform with its timer stalls
  (#28). On the dev Mac's nested KVM, gVisor on KVM crashed the VM ([kvm/](../../results/kvm/README.txt)). v1's gVisor
  platform is systrap; v1's bare-metal benchmark is #53.
- **Restoring a started process from a checkpoint** (#27). It builds on the warm pool (#26), also v2.
- **Credentials minted per episode** through agent-gateway (#33). v1 keeps one credential on the host side of the
  tape, and scans every sandbox for it (#52).
- **From the old roadmap's later list:** branching a live episode, several named upstreams, and a snapshot rebuilt
  from hosted copies of its packages.
- **Also out:** a hosted service, a web UI, Windows or macOS hosts (a Mac runs envfarm in a Linux VM), GPUs in a
  sandbox, and any egress but HTTP over the tape. So are running without root, running inside a container or a
  Kubernetes pod (envfarm mounts overlays and writes cgroups on the host), and more than one task per run: a task set
  is one run per task.
