# envfarm: Build Plan (v1, matches ARCHITECTURE.md)

**What we're building:** envfarm runs many short, scored agent episodes on one Linux machine. Each episode gets a
fresh sandbox forked from a snapshot, and a hard budget of CPU time, memory, processes and disk. Its only network is a
tape of its calls to one model server. A grader the episode can't reach scores it, and replaying the same seed
reproduces the same result digest. v1 is the version a stranger can install from a signed release and point at a task
of their own. They can trust three things, each within its stated limit. When a task's checker compares the values
its runner printed, an episode can't forge its grade. Host load doesn't change a budget outcome. On gVisor a hostile
episode can't reach the host; on runc and crun it shares the host kernel, behind a syscall allowlist and its own user
namespace.

**Where the details live:** every technical decision and its evidence is in [ARCHITECTURE.md](ARCHITECTURE.md).
[REVIEWS.md](REVIEWS.md) records the reviews of this plan and the design. [DECISIONS.md](../../DECISIONS.md) is the
decision log, newest last, [STATUS.md](../../STATUS.md) says what works today, and [THREAT-MODEL.md](../THREAT-MODEL.md)
lists what an episode can reach. This file covers only the order of work, the gates, what needs the owner, and the
kill test. It replaces `docs/ROADMAP.md` (2026-12-01). It is planned work by design ([docs/STYLE.md](../STYLE.md));
every measured number on it still links to `results/`.

## Defaults (already decided; change any time)

| Item | Default |
|---|---|
| Name | `envfarm` |
| License | Apache-2.0 |
| Language | Go 1.26, standard library only ([DECISIONS 2](../../DECISIONS.md)). A task's policy and grader can use any language its snapshot has; the sample snapshot has Python 3.12. |
| Host | Linux on bare metal or a VM, with cgroup v2 (cpu, memory and pids at the root), overlayfs and tmpfs, and `envfarm` running as root on the host itself. The kernel floor is the oldest kernel milestone 4's runs pass on. arm64 today; x86_64 from milestone 4, tested on Ubuntu 26.04 and 24.04. |
| Runtimes | runc and crun from the distribution, and gVisor's `runsc` on its systrap platform, pinned and checksum-verified (`hack/install-gvisor.sh`). |
| Dev machine | An Apple silicon Mac. Linux runs in one Lima VM (vz, 4 vCPU, 6 GiB), stopped whenever no real-runtime step is running. |
| CI | GitHub Actions: `unit` on x86_64 and arm64, `runtimes` on arm64 (runc, crun, runsc), `lint`. The `main` ruleset requires `test` and `lint` and squash merges, and lets admins bypass them today ([ci/ruleset.txt](../../results/ci/ruleset.txt); Needs you, item 7). |
| How changes land | One issue per change, a branch `issue-<n>-<slug>`, a pull request, a squash merge when `test` and `lint` are green ([AGENTS.md](../../AGENTS.md)). |
| Team and time | 1 engineer (an agent) plus the owner's decisions. About 49 planned engineer-days to v1.0.0 (Milestones below). They size the work; they are not a calendar. The 11 pull requests from #35 to #47 merged within about 6 hours of the first one opening ([plan/pace.txt](../../results/plan/pace.txt)). The waits under Needs you set the calendar, so items 3 to 6 are asked for now. |
| Releases | Tarballs for linux/amd64 and linux/arm64 with a `SHA256SUMS` file and a minisign signature over it, from `v0.1.0` on (Needs you, items 1 and 2). |
| Model in tests | The stand-in model (`tasks/fixtest/model.json`), which samples a patch at random. A real model server on the host from milestone 4. |
| Listeners | TCP on 127.0.0.1 only, ports 18160-18169; the tape and new listeners use Unix sockets ([DECISIONS 12](../../DECISIONS.md)). |

## Where we are (2026-12-01)

**Milestone 1 is built except the flood evidence and the connection cap
([#46](https://github.com/dbabi/envfarm/issues/46)) and the record-retry fix
([#57](https://github.com/dbabi/envfarm/issues/57)). Milestone 2's first pull request is merged; the second, the split
grader, starts when milestone 1's gate passes.** The work landed as squash merges: PR #43 (per-phase spans and
Perfetto traces, #19), PR #44 and PR #45 (host reach and bounds, #16), and PR #47 (per-task policy mounts and the forge
suite, part of #4). CI's `unit`, `runtimes` and `lint` jobs passed on every push to `main`
([ci/main-runs.txt](../../results/ci/main-runs.txt)). The VM's real-runtime tests last ran for
[vm-test.txt](../../results/vm-test.txt) at PR #44.

Built and measured:
- 200 episodes run at once on crun in the 6 GiB VM, all `ok`, with VM memory peaking at 3013 of 5901 MiB
  ([parallel-crun-all](../../results/runs/parallel-crun-all/vm-memory.txt)).
- 20 replay runs, compared seed by seed, match the record on 200 of 200 seeds, on runc, crun and runsc, at 4 to 200
  at once ([determinism.txt](../../results/determinism.txt)). Two live runs without a tape differ on 200 of 200
  ([live-nondeterminism.txt](../../results/live-nondeterminism.txt)).
- Throughput, per-episode cost and startup: [results/README.md](../../results/README.md) and
  [startup/cold.md](../../results/startup/cold.md).
- Isolation and budget probes pass on all three runtimes ([probe/](../../results/probe/)).
- During a live run of 16 crun episodes, a host process as the sandbox uid (10000) is refused the snapshot, another
  sandbox's layer, every episode socket, the sandbox cgroups and the runtime state, and root reaches each
  ([host/reach.txt](../../results/host/reach.txt)). Run output, tapes and task files are not probed.
- Five of the 12 forge attacks still score a perfect 9 of 9 they didn't earn, on all three runtimes. Four forge the
  result and one reads the hidden tests, because the grader loads the policy's code
  ([grader-forge.txt](../../results/grader-forge.txt)). Milestone 2 closes that.
- On the arm64 CI runner, gVisor episodes come close to the 64 MiB budget: one 40-seed CI run OOM-killed one
  episode, so CI accepts `oom` on runsc ([ci/runsc.txt](../../results/ci/runsc.txt)). Milestone 3 sets fixtest's
  memory budget from the measured headroom (#9).

**Milestone 1 gate, item by item.**

| Gate item | State | Evidence |
|---|---|---|
| Push and pull_request runs start CI on their own | done (#12) | [ci/triggers.txt](../../results/ci/triggers.txt) |
| `test` (both `unit` legs and `runtimes` on runc, crun and runsc) and `lint` gate every merge, with no bypass actor | checks required; the admin bypass remains (Needs you, item 7) | [ci/ruleset.txt](../../results/ci/ruleset.txt), [ci/runsc.txt](../../results/ci/runsc.txt) |
| The VM can't write the checkout | done (#13) | [host/vm-mounts.txt](../../results/host/vm-mounts.txt) |
| Every socket family but AF_UNIX, AF_INET and AF_INET6 is refused, on each runtime | done (#15) | [probe/families-runc.txt](../../results/probe/families-runc.txt) and the crun and runsc files |
| The host state that reaches an episode is recorded | done (#15) | [probe/host-state-runc.txt](../../results/probe/host-state-runc.txt) and the crun and runsc files |
| Host uid 10000 is refused envfarm's state, sockets and cgroups; root reaches each | done (#16, PR #44) | [host/reach.txt](../../results/host/reach.txt) |
| 16 exchanges in flight, refused requests counted, tape size, inodes and digest paths are capped | done (#16, PR #45) | [host/bounds-tests.txt](../../results/host/bounds-tests.txt); the inode cap in [probe/runc.txt](../../results/probe/runc.txt) and [probe/crun.txt](../../results/probe/crun.txt) |
| Open tape connections are capped, and a flood at 32 processes × 1024 fds stays inside the caps | open | #46 |
| A record retry after a late runtime failure records the seed again | open | #57 |
| The parsers a sandbox can reach are fuzzed, and every crash is fixed | done (#17) | [fuzz/README.md](../../results/fuzz/README.md) |
| CI's `runtimes` job runs the family, reach and flood probes | reach done (#16); family and flood open | #46 |
| Every relative link and backticked `results/` path in the docs resolves | done; `docs/design/` joins the check here (#48) | `hack/docs-links.sh` |

## Milestones (each gate must pass before the next milestone starts)

Milestone numbers match the numbers in the GitHub milestone titles, not their URL ids. Efforts are plans, not
measurements. Each gate below is the milestone's description on GitHub.

| # | Milestone | Build | Gate | Effort | State |
|---|---|---|---|---|---|
| 1 | Gates and true claims | CI triggers (#12), a read-only checkout in the VM (#13), gVisor in CI (#14), socket families and host state (#15), host reach and bounds (#16), fuzzing (#17), the flood probe and connection cap (#46), these docs (#48), the record-retry fix (#57) | Push and pull_request runs start CI on their own (`results/ci/triggers.txt`). The `main` ruleset requires `test` and `lint` and squash merges, with no bypass actor (`results/ci/ruleset.txt`); `test` needs `unit` on x86_64 and arm64 and `runtimes` on runc, crun and runsc. The VM can't write the checkout (`results/host/vm-mounts.txt`). Every socket family but AF_UNIX, AF_INET and AF_INET6 is refused on all three runtimes (`results/probe/families-*.txt`). During a live run, host uid 10000 is refused the snapshot, another sandbox's layer, every episode socket, the sandbox cgroups and the runtime state, and root reaches each (`results/host/reach.txt`). In a 16-slot run where one seed floods at 32 processes × 1024 fds and 15 make ordinary requests: open tape connections are capped; at most 16 of the flood's exchanges are in flight and none is refused for concurrency; envfarm's RSS rises at most 64 MiB over its pre-flood sample; and the 15 other seeds end `ok` with the same scored fields as a run without the flood (`results/host/flood.txt`). The fuzzers run clean (`results/fuzz/README.md`). CI runs the family, reach and flood probes. Every relative link and backticked `results/` path in the docs resolves (`hack/docs-links.sh`). | 2 days left | in progress |
| 2 | Grades a policy can't forge | The runner beside the policy and the checker in a fresh sandbox (#4) | The 12 forge attacks and the control run as episodes on runc, crun and runsc under the new grader, next to part 1's committed run under the old one (`results/grader-forge.txt`). Under the new grader no attack scores above the honest 5 of 9 and none ends in `grader-error`. The added attacks on the runner and checker boundary (bare exits, writes to the protocol descriptor, a fake header, hostile lines, an output flood) score likewise, and the control still scores 9 of 9. 200-seed fixtest replays in the VM on all three runtimes match the record 200 of 200, with fork ms, CPU and wall per episode before and after (`results/grader-forge-replay.txt`). Unit tests cover the new outcome rules. CI runs the forge suite and fails on any forge. | 2 days left | next (part 1 merged) |
| 3 | Correct outcomes and one baseline | Runtime memory in admission (#2), budget headroom (#18), vCPU steal (#10), the agent task (#21), framed digests and one regeneration of `results/` (#9, last) | 200 runc episodes with `-slots 200` and the default capacity all end `ok`: peak running equals admission's computed limit, VM memory stays below its total, and the kernel log shows no global OOM. An OOM kill from outside a sandbox is retried, never scored (`results/runs/parallel-runc-admitted/`, `results/runs/oom-attribution/`). Every episode records each Exec's CPU and its headroom to each budget (`results/headroom.txt`). In 3 interleaved loaded and unloaded pairs of 200-seed runc and runsc replays at the owner's load ceiling, the loaded CPU p99 is at least 2x the unloaded one; with the budget at 1.2x the unloaded p99, the loaded runs have no `cpu-budget` outcome the unloaded ones lack, every seed has a result, and every scored result equals the reference (`results/steal/`). The agent task reports, per behavior, how many seeds replay the same, including requests that carry the date or a fresh id, and README names each behavior that breaks replay (`results/agent/README.md`). Every digest field is framed, the task is in the result digest, and tapes and results carry a format version. `results/` is regenerated once on one commit, and the reference replay equals the original record in every scored field, 200 of 200 (`results/determinism.txt`). | 9.5 days | 2 of 7 issues done (#5, #19) |
| 4 | Install and use on a Linux host | x86_64 in CI (#29), release tarballs (#49), signed releases (#55), `envfarm doctor` and a native quickstart (#50), the task guide and a task's own snapshot (#51), a real model server behind the tape (#52), tape-socket attacks and an allowlist (#32), debugging a failed episode (#58), what a run writes (#59) | CI builds linux/amd64 and linux/arm64 tarballs reproducibly with `SHA256SUMS`, and replays 40 seeds on x86_64: on runc and crun 40 of 40 end `ok` with scored fields equal to the arm64 record, and on runsc each ends `ok` or `oom` with every `ok` one equal (`results/ci/x86-replay.txt`). On x86_64 a GOARCH=386 probe and a syscall with the x32 bit set are killed or refused, and the family probe opens only AF_UNIX, AF_INET and AF_INET6 (`results/ci/x86-abi.txt`). The tarballs' `SHA256SUMS` carries a minisign signature that verifies with the public key in README; a tarball with one byte changed and a signature from another key each fail (`results/release/verify.txt`). `envfarm doctor` names every missing prerequisite on a bare machine, refuses a kernel below the floor by name, and passes on a prepared one (`results/quickstart/doctor.txt`). On a fresh Ubuntu 26.04 install of each architecture and a fresh Ubuntu 24.04 x86_64 install, README's quickstart, using only the files in the `v0.1.0-rc.1` download, reaches a first replay in under 5 minutes, timed per step, and its last step reports every replayed seed the same as the shipped reference (`results/quickstart/`). A task written from `docs/tasks.md` alone, and a task whose snapshot is a `docker export` of a public Debian-based image with its own repository, each pass `envfarm task check` and record and replay 20 of 20 the same; the forge attacks that don't depend on fixtest score no case the new task doesn't solve (`results/tasks/`). A 60-turn policy that resends its conversation ends `tape-full` at the same request in record and replay under the default caps, and replays 20 of 20 the same with raised task.json caps (`results/tasks/limits.txt`). An unmodified OpenAI Python client, given only `EF_MODEL_URL`, records against the stand-in and replays 20 of 20 the same through the forwarder on runc, crun and runsc (`results/upstream/sdk.txt`). Tape-socket attacks from inside a sandbox fail on every runtime, and the per-task method and path allowlist refuses at the same request on record and replay, with the credential never sent on a refused request (`results/egress/`). A record against a real model server on the host replays 20 of 20 the same; a stand-in that echoes the credential, raw or encoded, has each such response refused; and a scan finds the credential in no sandbox, trajectory or tape (`results/upstream/`). Four planted faults each name their outcome, with a stderr tail that names the cause, and `-keep-failed` keeps that episode's files (`results/tasks/debug.txt`). `summary.json` names every seed that failed after retries and what produced the run, and `docs/cli.md` and `docs/results.md` list every flag and field, checked by unit tests. | 15 days | not started |
| 5 | Containment for untrusted policies | A seccomp allowlist (#3), user namespaces (#30), gVisor's process cap (#31), the kill test (#60) | A seccomp allowlist built from traces of fixtest, the agent task and the guide's tasks, on runc and crun, on arm64 and x86_64, replaces the denylist, with fewer than 150 calls per architecture (`results/escape/seccomp.md`). Every call the denylist refused is still refused (`results/escape/seccomp-errno-*.txt`). The escape probe finds no leak outside `results/escape/accepted-leaks.txt` on any runtime (`results/escape/probe-*.txt`). CI's errno gate fails on a branch with the profile removed and passes on main (`results/escape/ci-gate.txt`). A task with another toolchain (git and a compiled language) runs 20 of 20 `ok` with the calls its task.json adds, and `hack/trace-syscalls.sh` lists a planted call outside the list (`results/escape/user-tasks.txt`). Each runc and crun sandbox gets its own user namespace and host uid range, and the reach probe still shows EACCES (`results/escape/userns.txt`, `results/host/reach.txt`). A gVisor fork bomb stops at a process cap, or the upstream issue is linked (`results/probe/runsc-pids.txt`). Replays on all three runtimes are 200 of 200 the same as the reference. The kill test's verdict is written (`results/kill-test/README.md`). | 7.5 days (9.5 if idmapped layers fail) | not started |
| 6 | Density and scale | Detached runtimes (#22), the density ceiling (#24), streamed results, resume and a soak (#61) | No runc or crun process lives through an episode (`results/shim/`). Per runtime, the highest N with N of N `ok` and N of N the same as the reference is measured, stepping from 200 to 450 on runc and crun and from 100 on runsc, with a per-episode memory breakdown within 10% of the MemAvailable drop (`results/density/ceiling.md`). A 5,000-episode live run writes each result as it ends, envfarm's RSS stays under a cap stated before the run, and the same run killed with SIGKILL near halfway and restarted with `-resume` ends with each seed exactly once (`results/scale/`). One live run of 10,000 episodes on crun ends with as many mounts, cgroups, socket directories, runtime state entries and envfarm file descriptors as it started with (`results/soak/`). | 5.5 days | not started |
| 7 | Benchmark and first release | The benchmark (#53), an outside review (#54), the release gate (#56) | On a fresh Ubuntu 26.04 install of each architecture, the quickstart from the signed `v1.0.0-rc.N` download verifies the signature and the checksums, then reaches a first replay in under 5 minutes using only the tarball's files (`results/release/quickstart-*.txt`). At the release commit, from those tarballs: `envfarm doctor` passes, the guide's task replays its committed tapes 20 of 20 the same, a 20-seed record against the real model server replays 20 of 20 the same, and the forge, reach, flood, escape and egress suites pass (`results/release/regression.md`). Tapes and results that v0.1.0 wrote for the guide's task replay on v1.0.0 with the same scored fields (`results/release/upgrade.txt`). The benchmark is measured on x86_64 bare metal and on arm64 for runc, crun and runsc, at 16 at once and at the density ceiling, next to one `docker run` per episode on the same host, 3 interleaved runs each. It reports episodes per minute, CPU seconds and peak MiB per episode, and first-line p50 and p95. Every replay is 200 of 200 the same as that machine's first replay, with every scored field equal to the reference (`results/bench/`). An outside reviewer, not a contributor, reviews one commit for at least a day against ARCHITECTURE.md §13 and THREAT-MODEL.md, and rates each finding critical, high, medium or low. Every critical or high finding is fixed with a test that fails on the old code, and the rest are fixed or listed as residuals (`results/review/`). | 7 days, plus the reviewer | not started |

Work out of scope for v1 keeps its issue, labelled `v2`, with no milestone: a microVM backend (#1, #34), many hosts
(#6), the KVM and two-host runs (#7), the start line, fork latency at 200, gVisor's CPU and the warm pool (#20, #23,
#25, #26), restoring a started process (#27), gVisor's KVM platform (#28) and credentials minted per episode (#33). Also out, with no issue: running without root, running inside a container or a
Kubernetes pod, and more than one task per run (a task set is one run per task).
[ARCHITECTURE.md §16](ARCHITECTURE.md#16-out-of-scope-for-v1-decided) gives the reasons.

## How the work runs

- Every change follows [AGENTS.md](../../AGENTS.md). An issue over 2 days lands as two pull requests. The first says
  `Part of #<n>`. Only the last one says `Closes #<n>`. GitHub reads "close #n" as closing even after "not".
- A gate clause is a pass condition. If a run misses it, the milestone stays open until a later run passes, or until
  the owner changes the clause in DECISIONS.md with the measured number.
- Each issue states its target before the run. A miss stays under `results/` with its data.
- Before and after runs are interleaved in one pass, 3 times each, with the Mac's load logged. On this shared Mac,
  identical runc runs already vary 2.2x in wall time and 1.9x in CPU ([results/README.md](../../results/README.md)).
- A pull request that changes a documented number reruns that bench step, and updates the docs in the same pull
  request. Review checks that every number in a changed doc line links its `results/` file.
- Digests change once, in #9. Until then, no change touches the snapshot, the tapes or what a result digest covers.
  After #9, no change touches fixtest's snapshot, task files or tapes; work that needs to uses a new task.
- Keep the VM's built snapshot: a rebuild can pull a newer python3 and change its ID.
- Every result that finds nothing also shows a positive control: the same check succeeding where it should.
- Each attack suite also runs a few episodes in CI's `runtimes` job, so a later change can't quietly reopen a hole.
  From milestone 4 on, CI also replays the guide's task's committed tapes, as it does fixtest's.
- CI logs that back a claim are copied into `results/`, because GitHub deletes them after 90 days by default.
- A hardening issue replaces its limit in [THREAT-MODEL.md](../THREAT-MODEL.md) with the narrower limit that remains.
- A reach through a third-party component is reported privately to that project first, as
  [SECURITY.md](../../SECURITY.md) asks of envfarm's own reporters.
- The VM runs only while a real-runtime step does. Nested KVM runs stay at 2 sandboxes or fewer at once.
- Code from the author's other projects is ported only from public repositories. Tapes beyond the committed sets stay
  out of git; a manifest of their digests is committed instead.

## Needs you

1. **The release signing key** (before milestone 4's release candidate). Recommend minisign, as agentbox does: run
   `minisign -G` once, keep the secret key off the repository and off CI, and sign `SHA256SUMS` locally at release
   time. The public key goes in README.
2. **Publishing releases.** Recommend signed GitHub pre-releases as release candidates. `v0.1.0-rc.1` goes out once
   milestone 4's other gate items pass, and its download is what the clean-machine quickstart times. When that passes,
   the same bytes become `v0.1.0`, for the kill-test users; its notes say it is for trusted policies only until
   milestone 5. Milestone 7 does the same with `v1.0.0-rc.N` and `v1.0.0`. Nothing is published before your yes to
   each.
3. **Machines for the clean-machine and benchmark gates** (milestones 4 and 7). Recommend a fresh Ubuntu 26.04
   install of each architecture and a fresh Ubuntu 24.04 x86_64 install; a VM is enough, and a fresh Lima VM covers
   arm64. A machine you own counts once it is reinstalled. The benchmark needs x86_64 bare metal, and an arm64 machine:
   the Lima VM on the Mac, or arm64 hardware you have. Renting either is your spend.
4. **A real model server** (milestones 4 and 7). Recommend an API key with a spend limit you set, used only on the
   host side of the tape, for one 20-seed record at each milestone. A free path exists: a local OpenAI-compatible server
   (llama.cpp or Ollama) on a machine other than the Mac, which needs no key and no spend.
5. **The outside reviewer** (ask during milestone 5, for milestone 7). Recommend one person with container-isolation
   experience, given [ARCHITECTURE.md §13](ARCHITECTURE.md#13-security-model) and the runtime, tape, episode and
   grader code for at least a day, plus the scripts users run as root. A paid
   review is your call.
6. **The kill-test users** (ask now: their tasks are needed when milestone 4 ends). Recommend three people you know
   who run SWE-bench-style evals or agent RL rollouts today, each with one task of their own.
7. **The admin bypass on `main`.** The ruleset lets admins skip `test` and `lint` at any time
   ([ci/ruleset.txt](../../results/ci/ruleset.txt)), and milestone 1's gate asks for no bypass actor. Recommend
   removing the bypass, or limiting it to pull requests and saying so in AGENTS.md. It is an account change.
8. **Loading the Mac on purpose** (milestones 3, 6 and 7). #9's one-commit bench pass takes 2 to 3 hours, #10 needs
   the Mac loaded under a ceiling you set, and #24, #61 and the arm64 benchmark are long passes. Recommend one agreed
   window per pass, such as a night, and for #10 a 1-minute load ceiling near the 58 to 67 the bench already ran under
   ([host-load.txt](../../results/host-load.txt)).
9. **Reports in your name** (milestone 5). #31 may need a public gVisor issue, and a reach through a third-party
   component goes privately to its project. Recommend drafting each in the repository, for you to file.
10. **The escape probe** (milestone 5). #3 builds it from source at a pinned commit, and CI can gate on it only once
    it is public. Recommend publishing it under Apache-2.0 before milestone 5; otherwise #3 gates on envfarm's own
    errno probe.

## Kill test

- **Users.** Within 3 weeks of the `v0.1.0` pre-release, three people outside the project have installed envfarm from
  the README alone. Each has run a task of their own, and at least one runs it in place of part of their current
  harness. #60 tracks it, in milestone 5: milestone 5 may start before the verdict, and milestone 6 starts only after
  it. Otherwise stop adding features, finish milestone 5 and milestone 7's review and signed release, and publish
  envfarm as a reference design. The reports also decide whether the deferred startup work (#20, #23, #25, #26)
  returns before v1.0.0.
- **Grading.** If milestone 2's split grader can't keep fixtest's 200 digests identical, or more than doubles the
  median per-episode wall time at 16 at once across 3 interleaved before-and-after pairs, keep the checker in the policy's sandbox (the issue's fallback). Then list the forge risk as a
  residual and say so in README.
- **Determinism.** If milestone 3's agent task shows that replay breaks for pooled connections, threads, parallel
  identical calls, or requests that carry the clock or a fresh id, narrow the reproducibility claim to the behaviors
  that hold, and say so in README.
