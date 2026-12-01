# envfarm: Build Plan (v1, matches ARCHITECTURE.md)

**What we're building:** envfarm runs thousands of short, scored agent episodes on one Linux machine. Each episode
gets a fresh sandbox forked from a snapshot, a hard budget of CPU time, memory, processes and disk, and no network
except a recorded tape of its calls to one model server. A grader the episode can't reach scores it, and replaying
the same seed reproduces the same result digest. v1 is the version a stranger can install from a signed release,
point at a task of their own, and trust: its grades can't be forged by the episode, its outcomes don't depend on how
busy the host was, and a hostile episode can't reach the host.

**Where the details live:** every technical decision and its evidence is in [ARCHITECTURE.md](ARCHITECTURE.md).
[DECISIONS.md](../../DECISIONS.md) is the dated decision log, [STATUS.md](../../STATUS.md) says what works today, and
[THREAT-MODEL.md](../THREAT-MODEL.md) lists what an episode can reach. This file covers only the order of work, the
gates, what needs the owner, and the kill test. It replaces `docs/ROADMAP.md` (2026-12-01). It is planned work by
design ([docs/STYLE.md](../STYLE.md)); every measured number on it still links to `results/`.

## Defaults (already decided; change any time)

| Item | Default |
|---|---|
| Name | `envfarm` |
| License | Apache-2.0 |
| Language | Go 1.26, standard library only ([DECISIONS 2](../../DECISIONS.md)). Tasks bring their own policy and grader language; the sample snapshot has Python 3.12. |
| Host | Linux with cgroup v2 and overlayfs, `envfarm` running as root. arm64 today; x86_64 from milestone 4. |
| Runtimes | runc and crun from the distribution, and gVisor's `runsc` on its systrap platform, pinned and checksum-verified (`hack/install-gvisor.sh`). |
| Dev machine | An Apple silicon Mac. Linux runs in one Lima VM (vz, 4 vCPU, 6 GiB), stopped whenever no real-runtime step is running. |
| CI | GitHub Actions: `unit` on x86_64 and arm64, `runtimes` on arm64 (runc, crun, runsc), `lint`. A check named `test` gates every merge. |
| How changes land | One issue per change, a branch `issue-<n>-<slug>`, a pull request, a squash merge when `test` and `lint` are green ([AGENTS.md](../../AGENTS.md)). |
| Team and time | 1 engineer plus the owner's decisions. About 48 engineer-days to v1.0.0 (Milestones below), about 10 weeks, plus the waits listed under Needs you. |
| Releases | Tarballs for linux/amd64 and linux/arm64, a `SHA256SUMS` file and a minisign signature over it (proposed; Needs you, item 1). |
| Model in tests | The stand-in model (`tasks/fixtest/model.json`), which samples a patch at random. A real model server on the host from milestone 4. |
| Listeners | 127.0.0.1 only, ports 18160-18169; new listeners use Unix sockets ([DECISIONS 12](../../DECISIONS.md)). |

## Where we are (2026-12-01)

**Milestone 1 is built except the flood evidence ([#46](https://github.com/dbabi/envfarm/issues/46)). Milestone 2's
first pull request is merged; the second, the split grader, is next.** The work landed as squash merges: PR #43
(per-phase spans and Perfetto traces, #19), PR #44 and PR #45 (host reach and bounds, #16), and PR #47 (per-task
policy mounts and the forge suite, part of #4). `go vet`, `go test -race` and the real-runtime tests pass on each
merged head, in CI and in the VM ([results/vm-test.txt](../../results/vm-test.txt)).

Built and measured:
- 200 episodes run at once on crun in the 6 GiB VM, all `ok`, with VM memory peaking at 3013 of 5901 MiB
  ([parallel-crun-all](../../results/runs/parallel-crun-all/vm-memory.txt)).
- All 20 replay runs match the record on 200 of 200 seeds, on runc, crun and runsc, at 4 to 200 at once
  ([determinism.txt](../../results/determinism.txt)). Two live runs without a tape differ on 200 of 200
  ([live-nondeterminism.txt](../../results/live-nondeterminism.txt)).
- Throughput, per-episode cost and startup: [results/README.md](../../results/README.md) and
  [startup/cold.md](../../results/startup/cold.md).
- Isolation and budget probes pass on all three runtimes ([probe/](../../results/probe/)).
- A host process running as a sandbox's uid reaches nothing of envfarm's, during a live run of 16 episodes
  ([host/reach.txt](../../results/host/reach.txt)).
- Four forge attacks still claim a perfect grade, because the grader loads the policy's code
  ([grader-forge.txt](../../results/grader-forge.txt)). Milestone 2 closes that.

**Milestone 1 gate, item by item.**

| Gate item | State | Evidence |
|---|---|---|
| Push and pull_request runs start CI on their own | done (#12) | [ci/triggers.txt](../../results/ci/triggers.txt) |
| `unit`, `runtimes` (runc, crun, runsc) and `lint` gate every merge | done (#14) | [ci/runsc.txt](../../results/ci/runsc.txt) |
| The VM can't write the checkout | done (#13) | [host/vm-mounts.txt](../../results/host/vm-mounts.txt) |
| Every socket family but AF_UNIX, AF_INET and AF_INET6 is refused, on each runtime | done (#15) | [probe/families-runc.txt](../../results/probe/families-runc.txt) and the crun and runsc files |
| The host state that reaches an episode is recorded | done (#15) | [probe/host-state-runc.txt](../../results/probe/host-state-runc.txt) and the crun and runsc files |
| Host uid 10000 is refused the snapshot, another sandbox's layer, every episode socket, the sandbox cgroups and the runtime state; root reaches each | done (#16, PR #44) | [host/reach.txt](../../results/host/reach.txt) |
| A sandbox can't make the host hold more than its caps: connections, refused requests, tape size, inodes, digest paths | done (#16, PR #45) | unit tests; the inode cap in [probe/runc.txt](../../results/probe/runc.txt) |
| A flood from inside a sandbox at 32 processes × 1024 fds is held at the cap, and envfarm's memory stays under a cap stated before the run | open (#46) | `results/host/flood.txt` |
| The parsers a sandbox can reach are fuzzed, and every crash is fixed | done (#17) | [fuzz/README.md](../../results/fuzz/README.md) |
| CI's `runtimes` job runs the family, reach and flood probes | reach done (#16); family and flood open (#46) | `.github/workflows/ci.yml` |
| Every number in the docs cites `results/` | done; `docs/design/` joins the check here (#48) | `hack/docs-links.sh` |

## Milestones (each gate must pass before the next milestone starts)

Milestone numbers are the GitHub milestones. Efforts are plans, not measurements.

| # | Milestone | Build | Gate | Effort | State |
|---|---|---|---|---|---|
| 1 | Gates and true claims | CI triggers (#12), a read-only checkout in the VM (#13), gVisor in CI (#14), socket families and host state (#15), host reach and bounds (#16), fuzzing (#17), the flood probe (#46), these docs (#48), the record-retry fix (#57) | Push and pull_request runs start CI on their own, and `unit` (x86_64, arm64), `runtimes` (runc, crun, runsc) and `lint` gate every merge (`results/ci/triggers.txt`, `results/ci/runsc.txt`). The VM can't write the checkout (`results/host/vm-mounts.txt`). Every socket family but AF_UNIX, AF_INET and AF_INET6 is refused on all three runtimes (`results/probe/families-*.txt`). Host uid 10000 is refused the snapshot, another sandbox's layer, every episode socket, the sandbox cgroups and the runtime state, and root reaches each (`results/host/reach.txt`). A flood at 32 processes × 1024 fds is held at the 16-exchange cap, and envfarm's RSS stays under a cap stated before the run (`results/host/flood.txt`). The fuzzers run clean (`results/fuzz/README.md`). CI runs the family, reach and flood probes. Every number in the docs cites `results/` (`hack/docs-links.sh`). | 1.5 days left | in progress |
| 2 | Grades a policy can't forge | The runner beside the policy and the checker in a fresh sandbox (#4) | The 13 forge attacks run as episodes on runc, crun and runsc against the old and the new grader (`results/grader-forge.txt`). Under the new grader no attack scores above the honest 5 of 9 and none ends in `grader-error`, while the control still scores 9 of 9. 200-seed fixtest replays on all three runtimes match the record 200 of 200, with fork ms, CPU and wall per episode before and after (`results/grader-forge-replay.txt`). Unit tests cover the new outcome rules. CI runs the forge suite. | 2 days left | in progress (PR 1 merged) |
| 3 | Correct outcomes and one baseline | Runtime memory in admission (#2), budget headroom (#18), the start line (#20), the agent task (#21), framed digests and one regeneration of `results/` (#9, last) | 200 runc episodes at once all end `ok` with no global OOM, and an OOM kill from outside a sandbox is retried, never scored (`results/runs/parallel-runc-admitted/`, `results/runs/oom-attribution/`). Every episode records each Exec's CPU and its headroom to each budget (`results/headroom.txt`). The start-line flag splits process start from episode work (`results/startup/start-line.md`). The agent task reports, per behavior, how many seeds replay the same (`results/agent/README.md`). Every digest field is framed and the task is in the result digest. `results/` is regenerated once on one commit, and the reference replay equals the original record in every scored field, 200 of 200 (`results/determinism.txt`). | 8.5 days | not started |
| 4 | Install and use on any Linux host | x86_64 in CI (#29), release tarballs (#49), `envfarm doctor` and a native quickstart (#50), the task guide (#51), a real model server on the host (#52) | CI builds linux/amd64 and linux/arm64 tarballs with `SHA256SUMS`, and replays 40 seeds on x86_64 with scored fields equal to the arm64 record (`results/ci/x86-replay.txt`). `envfarm doctor` names every missing prerequisite on a bare machine and passes on a prepared one (`results/quickstart/doctor.txt`). On a clean Ubuntu 26.04 machine of each architecture, README's quickstart reaches a first replay in under 5 minutes, timed (`results/quickstart/`). A task written from `docs/tasks.md` alone passes `envfarm task check` and records and replays 20 of 20 the same (`results/tasks/`). A record against a real model server on the host replays 20 of 20 the same, and a scan finds its credential in no sandbox (`results/upstream/`). | 7.5 days | not started |
| 5 | Containment for untrusted policies | A seccomp allowlist (#3), user namespaces (#30), gVisor's process cap (#31), tape-socket attacks and an allowlist (#32) | A seccomp allowlist traced on arm64 and x86_64 replaces the denylist, with each denied call's errno before and after, and a CI gate shown failing on a planted syscall and passing without it (`results/escape/`). Each runc and crun sandbox gets its own user namespace and host uid range, and the reach probe still shows EACCES (`results/escape/userns.txt`, `results/host/reach.txt`). A gVisor fork bomb stops at a process cap, or the upstream issue is linked (`results/probe/runsc-pids.txt`). Tape-socket attacks from inside a sandbox fail on every runtime, and a per-task method and path allowlist refuses at the same request on record and on replay (`results/egress/`). | 8 days (10 if idmapped layers fail) | not started |
| 6 | Fast startup and density | Detached runtimes (#22), fork latency (#23), the density ceiling (#24), gVisor's CPU (#25), a warm pool (#26), vCPU steal (#10) | No runc or crun process lives through an episode (`results/shim/`). The top wait in fork and close at 200 at once is named, and their p50 falls by at least half against a before run in the same pass (`results/fork-latency/`). The most episodes each runtime fits at once in the 6 GiB VM is measured, with a memory breakdown that adds up within 10% (`results/density/ceiling.md`). gVisor's top CPU cost is named, and per-episode CPU falls or the reason is recorded (`results/runsc-cpu/`). A warm-pool replay is 200 of 200 the same as the reference, with first-line p50 at 16 at once under 20 ms (`results/startup/matrix.md`). Under host load, vCPU steal changes no outcome and drops no seed (`results/steal/`). | 13 days | not started |
| 7 | Benchmark and first release | The benchmark (#53), an outside review (#54), signed releases (#55), the release gate (#56) | On clean x86_64 and arm64 machines, the signed release's quickstart reaches a first replay in under 5 minutes (`results/release/quickstart-*.txt`). The benchmark is measured: episodes per minute, CPU seconds and peak MiB per episode, and first-line p50 and p95, for runc, crun and runsc, at 16 at once and at the density ceiling, on x86_64 bare metal and on arm64, against one `docker run` per episode on the same host, 3 interleaved runs each, every replay 200 of 200 the same (`results/bench/`). An outside review is done, with every finding fixed or listed as a residual and no high finding open (`results/review/`). The release is signed: its checksums and minisign signature verify with the public key in README (`results/release/verify.txt`). | 8 days, plus the reviewer's time | not started |

Work out of scope for v1 keeps its issue, labelled `v2`, with no milestone: a microVM backend (#1, #34), many hosts
(#6), the KVM and two-host runs (#7), restoring a started process (#27), gVisor's KVM platform (#28) and credentials
minted per episode (#33). [ARCHITECTURE.md §16](ARCHITECTURE.md#16-out-of-scope-for-v1-decided) gives the reasons.

## How the work runs

- Every change follows [AGENTS.md](../../AGENTS.md). An issue over 2 days lands as two pull requests. The first says
  `Part of #<n>`. Only the last one says `Closes #<n>`. GitHub reads "close #n" as closing even after "not".
- Each issue states its target before the run. A miss stays under `results/` with its data.
- Before and after runs are interleaved in one pass, 3 times each, with the Mac's load logged. On this shared Mac,
  identical runs already vary 2.2x in wall time and 1.9x in CPU ([results/README.md](../../results/README.md)).
- A pull request that changes a documented number reruns that bench step, and updates the docs in the same pull
  request.
- Digests change once, in #9. Until then, no change touches the snapshot, the tapes or what a result digest covers.
  After #9, no change touches fixtest's snapshot, task files or tapes; work that needs to uses a new task.
- Keep the VM's built snapshot: a rebuild can pull a newer python3 and change its ID.
- Every result that finds nothing also shows a positive control: the same check succeeding where it should.
- Each attack suite also runs a few episodes in the CI `runtimes` job, so a later change can't quietly reopen a hole.
- CI logs that back a claim are copied into `results/`, because GitHub deletes them after 90 days by default.
- A hardening issue replaces its limit in [THREAT-MODEL.md](../THREAT-MODEL.md) with the narrower limit that remains.
- A reach through a third-party component is reported privately to that project first, as
  [SECURITY.md](../../SECURITY.md) asks of envfarm's own reporters.
- The VM runs only while a real-runtime step does. Loading the Mac on purpose, such as a long bench pass, needs the
  owner's agreement. Nested KVM runs stay at 2 sandboxes or fewer at once.
- Code from the author's other projects is ported only from public repositories. Tapes beyond the committed sets stay
  out of git; a manifest of their digests is committed instead.

## Needs you

1. **The release signing key** (before milestone 4's first tarball is published). Recommend minisign, as agentbox
   does: run `minisign -G` once, keep the secret key off the repository and off CI, and sign `SHA256SUMS` locally at
   release time. The public key goes in README.
2. **Publishing releases.** Recommend a `v0.1.0` pre-release when milestone 4's gate passes, for the kill-test users,
   and `v1.0.0` when milestone 7's gate passes. Nothing is published before your yes to each.
3. **Machines for the clean-machine and benchmark gates** (milestones 4 and 7). The quickstart gate needs a fresh
   Ubuntu 26.04 machine of each architecture; the benchmark needs x86_64 bare metal. Recommend any x86_64 Linux
   machine you already own for both, and a fresh Lima VM for the arm64 quickstart. Renting one is your spend.
4. **A real model server** (milestone 4). Recommend an API key with a spend limit you set, used only on the host
   side of the tape for one 20-seed record. A local model server on the Mac would avoid the key but needs several
   GiB of RAM next to the VM.
5. **The outside reviewer** (milestone 7). Recommend one person with container-isolation experience, given
   [ARCHITECTURE.md §13](ARCHITECTURE.md#13-security-model) and the runtime and tape code for one to two days. A
   paid review is your call.
6. **The kill-test users** (end of milestone 4). Recommend three people you know who run SWE-bench-style evals or
   agent RL rollouts today, each with one task of their own.

## Kill test

- **Users.** By the end of milestone 4, three people outside the project have installed envfarm from the README
  alone and run a task of their own, and at least one of them runs it in place of part of their current harness.
  Otherwise stop adding features, keep fixing what exists, and publish it as a reference design.
- **Grading.** If milestone 2's split grader can't keep fixtest's 200 digests identical, or doubles per-episode wall
  time at 16 at once, keep the checker in the policy's sandbox (the issue's fallback). Then list the forge risk as a
  residual and say so in README.
- **Determinism.** If milestone 3's agent task shows that replay breaks for pooled connections, threads or parallel
  identical calls, narrow the reproducibility claim to the behaviors that hold, and say so in README.
