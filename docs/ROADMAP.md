# Roadmap

This page is planned work, not a description of envfarm today. [STATUS.md](../STATUS.md) says what works now.
Each item is a GitHub issue, named here by a short key. An item is done when the file it names under `results/`
holds the command and its output. Efforts, counts and targets on this page are plans, not measurements.
[docs/STYLE.md](STYLE.md) exempts this page from its rule on planned work. Every measured number here still links
to `results/`.

There are five milestones and 32 issues, about 60 working days in all. M1 and M2 make the gates and the evidence
trustworthy, and they end in one regeneration of `results/`. M3 and M4 build on that baseline and can interleave.
M5 needs M2, and [#7](https://github.com/dbabi/envfarm/issues/7) also needs amd64-ci ([#29](https://github.com/dbabi/envfarm/issues/29)) from M4. [#7](https://github.com/dbabi/envfarm/issues/7) waits for an x86 KVM host.

## How the work runs

- Every change follows [AGENTS.md](../AGENTS.md): an issue, a branch `issue-<n>-<slug>`, a pull request with
  `Closes #<n>`, and a merge only when the `test` and `lint` jobs are green.
- An issue over 2 days lands as two pull requests. The first says `Part of #<n>`, and the second closes the issue.
- Each issue states its target before the run. A miss stays under `results/` with its data.
- Before and after runs are interleaved in one pass, 3 times each, with the Mac's load logged. On this shared Mac,
  identical runs already vary 2.2x in wall time and 1.9x in CPU ([results/README.md](../results/README.md)).
- A pull request that changes a documented number reruns that bench step. It updates the docs in the same pull
  request.
- Digests change once, in [#9](https://github.com/dbabi/envfarm/issues/9). Until then, no change touches the snapshot, the tapes or what a result digest covers.
  Policy and probe scripts run from read-only mounts of their task directories, so editing them leaves the snapshot
  alone.
- Keep the VM's built snapshot: a rebuild can pull a newer python3 and change its ID.
- [#9](https://github.com/dbabi/envfarm/issues/9) keeps the committed tapes and makes a v2 replay the reference. After [#9](https://github.com/dbabi/envfarm/issues/9), no change touches fixtest's snapshot,
  task files or tapes. Work that needs to change them uses a new task.
- Every result that finds nothing also shows a positive control: the same check succeeding where it should.
- Each attack suite also runs a few episodes in the CI `runtimes` job, so a later change can't quietly reopen a hole.
- CI logs that back a claim are copied into `results/`, because GitHub deletes them after 90 days by default.
- A hardening issue replaces its limit in [THREAT-MODEL.md](THREAT-MODEL.md) with the narrower limit that remains.
- A reach through a third-party component is reported privately to that project first, as
  [SECURITY.md](../SECURITY.md) asks of envfarm's own reporters.
- Loading the Mac on purpose needs the maintainer's agreement. Nested KVM runs stay at 2 sandboxes or fewer at once.
- Code from the author's other projects is ported only from public repositories, or after the maintainer records an OK
  in [DECISIONS.md](../DECISIONS.md). Tools that aren't public may run in the VM, but CI and the docs don't depend
  on them.
- Tapes beyond the committed sets stay out of git. A manifest of their digests is committed instead.
- New listeners use Unix sockets. TCP ports stay on 127.0.0.1, in 18160-18169:

| port | use |
|---|---|
| 18160 | Lima's ssh forward |
| 18161 | the stand-in model, in record and live mode |
| 18162 | the probe's host listener |
| 18163 | the coordinator ([#6](https://github.com/dbabi/envfarm/issues/6)), only if its Unix socket can't be forwarded |
| 18164-18169 | free |

## M1 Gates and true claims

**Goal:** CI gates every pull request, the VM can't write the checkout, and the docs claim only what `results/`
shows. Three claims get measured on runc, crun and runsc: no network but the tape, a grade the policy can't forge,
and nothing to reach on the host.

**Exit criteria:**
- `results/ci/triggers.txt` shows green push and pull_request runs, none started by hand, with their logs copied.
- `results/host/vm-mounts.txt` shows the checkout read-only in the VM.
- `results/ci/runsc.txt` shows gVisor running in CI, or why it can't.
- `results/probe/families-*.txt` and `results/probe/host-state-*.txt` exist for all three runtimes. Every socket
  family outside the ones episodes use is refused, and those still open.
- `results/grader-forge.txt` comes from VM episodes on all three runtimes. No attack scores above the honest 5 of 9
  or ends in `grader-error`, and the correct fix still scores 9 of 9.
- `results/host/reach.txt` shows EACCES from host uid 10000 for every host-side ([#16](https://github.com/dbabi/envfarm/issues/16)) target, and success as root.
- `results/host/flood.txt` shows envfarm's memory staying under the cap stated before the run.
- `results/fuzz/README.md` lists each fuzz run and every crash fixed.
- The CI `runtimes` job runs the family, forge, reach and flood suites.

**Issues:**
- **[#12](https://github.com/dbabi/envfarm/issues/12) ci-triggers ([#12](https://github.com/dbabi/envfarm/issues/12))** (1-2 hours of maintainer time, then a day): find why only manual runs start CI. The first pull
  request through the fixed gate adds this page and corrects the doc claims that go past their evidence.
- **[#13](https://github.com/dbabi/envfarm/issues/13) vm-readonly ([#13](https://github.com/dbabi/envfarm/issues/13))** (2 hours and a VM restart): mount the checkout read-only in the VM, with `results/` and the tapes
  as their own writable mounts. It lands before any attack code runs there.
- **[#14](https://github.com/dbabi/envfarm/issues/14) ci-runsc ([#14](https://github.com/dbabi/envfarm/issues/14))** (half a day): install gVisor in CI, and run every runtime suite on it.
- **[#15](https://github.com/dbabi/envfarm/issues/15) probe-net-families ([#15](https://github.com/dbabi/envfarm/issues/15))** (1.5 days): call socket() for every family, AF_VSOCK included, then refuse the families
  episodes don't use. Also record which host state, such as the clock or the CPU count, reaches an episode.
- **[#4](https://github.com/dbabi/envfarm/issues/4)** (3 days, two pull requests): run at least 10 forgery attacks as real episodes against today's grader. Then
  score in a fresh sandbox that never sees the policy's files.
- **[#16](https://github.com/dbabi/envfarm/issues/16) host-side ([#16](https://github.com/dbabi/envfarm/issues/16))** (2 days, two pull requests): make envfarm's host directories, sockets and cgroups root-only. Cap
  what a sandbox can make the host hold, with no timeout the policy can see.
- **[#17](https://github.com/dbabi/envfarm/issues/17) tape-fuzz ([#17](https://github.com/dbabi/envfarm/issues/17))** (1 day): fuzz the tape server, tape loading and the grade line. These are the parsers a sandbox
  can reach.

## M2 Correct outcomes and one baseline

**Goal:** an outcome means what it says, and every episode carries a timed breakdown. The policy can wait for its
start line, and an agent-shaped task shows when replay stays deterministic. Then `results/` is regenerated once, on
one commit, as the starting point for every later claim.

**Exit criteria:**
- `results/runs/parallel-runc-admitted/` shows 200 runc episodes, all `ok`, and no global OOM in the kernel log.
- `results/runs/oom-attribution/` shows OOM kills from outside a sandbox retried, never scored.
- `results/headroom.txt`, `results/startup/cold.md` and `results/startup/start-line.md` exist.
- `results/sweep/kill9.txt` shows 0 mounts, cgroups and socket directories left after a sweep.
- `results/agent/README.md` gives, for each agent behavior, how many seeds replay the same.
- Every `provenance.txt` under `results/` names the same commit. The original record and the KVM runs can't be
  rerun, and they are marked.
- `results/runs/reference-runc/` matches the original record in every scored field. Every compare in
  `results/determinism.txt` is 200 of 200 same against it.

**Issues:**
- **[#2](https://github.com/dbabi/envfarm/issues/2)** (1.5 days): measure each runtime's memory outside the sandbox cgroups and reserve it in admission. Cap the
  sandboxes' parent cgroup from the VM's free memory, and retry an OOM kill the sandbox didn't cause. 200 runc
  sandboxes at once ran the VM out of memory ([note](../results/runs/parallel-runc-all/README.txt)).
- **[#18](https://github.com/dbabi/envfarm/issues/18) budget-headroom ([#18](https://github.com/dbabi/envfarm/issues/18))** (1 day): record the CPU of each Exec and how close each episode came to each budget. Warn
  past half.
- **[#5](https://github.com/dbabi/envfarm/issues/5)** (1 day): per-run locks and random 64-bit run IDs. A sweep then removes a killed run's leftovers and never
  a live run's sandboxes.
- **[#19](https://github.com/dbabi/envfarm/issues/19) trace-spans ([#19](https://github.com/dbabi/envfarm/issues/19))** (1.5 days): time each phase down to the policy's first output line, and export a Perfetto trace.
  Today's fork column covers only the mounts and the cgroup.
- **[#20](https://github.com/dbabi/envfarm/issues/20) start-line ([#20](https://github.com/dbabi/envfarm/issues/20))** (1 day): behind a run flag, the policy starts, says it is ready, and waits for its seed. This
  splits process start from episode work before any warm pool exists.
- **[#21](https://github.com/dbabi/envfarm/issues/21) agent-task ([#21](https://github.com/dbabi/envfarm/issues/21))** (2 days): a stand-in agent with pooled connections, threads, parallel identical calls and clock
  reads. It measures which of them break replay.
- **[#9](https://github.com/dbabi/envfarm/issues/9)** (3 days, two pull requests): frame every digest field, and add xattrs, device numbers and the task to the
  digests. Record provenance and a tape manifest, then regenerate `results/` in one pass on the same tapes.

## M3 Fast startup, density and tracing

**Goal:** measure and cut what sits between admission and an episode's first instruction, at 16 and at 200 at
once. Find how many episodes fit in the VM, and explain the costs with traces, profiles and hypervisor exit counts.

**Exit criteria:**
- `results/startup/matrix.md` has cold, warm-pool ([#26](https://github.com/dbabi/envfarm/issues/26)) and gVisor-restore rows, each 200 of 200 same as the reference. A
  recorded restore failure also counts.
- `results/runs/parallel-runc-all/` is a real run of 200 runc sandboxes at once, all `ok`.
- `results/fork-latency/README.md` names the dominant wait, with fork and close times before and after the fix.
- `results/density/ceiling.md` gives the most episodes each runtime fits at once, with a memory breakdown that adds
  up, or the measured gap.
- `results/runsc-cpu/README.md`, `results/steal/` and `results/kvm-stalls/README.md` exist.

**Issues:**
- **[#22](https://github.com/dbabi/envfarm/issues/22) runtime-detach ([#22](https://github.com/dbabi/envfarm/issues/22))** (2 days): run runc and crun detached, with envfarm as the subreaper. No runtime process then
  lives through an episode.
- **[#23](https://github.com/dbabi/envfarm/issues/23) fork-latency ([#23](https://github.com/dbabi/envfarm/issues/23))** (2.5 days, two pull requests): find with kernel stacks why fork and close slow down at 64 to
  200 at once, and fix the top cause. Fork p50 is 3.7 ms at 64 at once on runc and 204 ms at 200 on crun
  ([results/README.md](../results/README.md)).
- **[#24](https://github.com/dbabi/envfarm/issues/24) density-ceiling ([#24](https://github.com/dbabi/envfarm/issues/24))** (2 days): step all-at-once replays from 200 to 450 under a memory guard, and account for each
  episode's memory. About 12.3 MiB per crun sandbox ([before](../results/00-vm-probe.txt),
  [after](../results/runs/parallel-crun-all/vm-memory.txt)) puts the target near 350.
- **[#25](https://github.com/dbabi/envfarm/issues/25) runsc-cpu ([#25](https://github.com/dbabi/envfarm/issues/25))** (2 days): profile where gVisor's extra CPU goes, and try one flag at a time. A gVisor episode costs
  2.67 s of CPU, against 0.57 s on runc ([results/README.md](../results/README.md)).
- **[#26](https://github.com/dbabi/envfarm/issues/26) warm-pool ([#26](https://github.com/dbabi/envfarm/issues/26))** (2.5 days, two pull requests): keep sandboxes with the policy started and waiting for its start
  line. Keeping them ready is a runtime capability, so a microVM backend can use its own pool.
- **[#27](https://github.com/dbabi/envfarm/issues/27) runsc-restore ([#27](https://github.com/dbabi/envfarm/issues/27))** (2 days, a spike): restore a started gVisor policy from a checkpoint. A recorded failure counts
  as an outcome.
- **[#10](https://github.com/dbabi/envfarm/issues/10)** (2 days): measure whether this VM shows vCPU steal or counts instructions. Then keep steal from deciding a
  CPU-budget outcome, without dropping any seed.
- **[#28](https://github.com/dbabi/envfarm/issues/28) kvm-stalls ([#28](https://github.com/dbabi/envfarm/issues/28))** (2 days): count the exits gVisor's KVM platform causes in the nested VM, at 2 sandboxes or fewer.
  One sandbox at a time already logged a 239 ms timer interrupt
  ([results/kvm/](../results/kvm/dmesg-timer-stalls.txt)).

## M4 Containment

**Goal:** back each isolation claim with an attack and a before and after. That covers the syscall surface on both
architectures, user ids, gVisor's process cap, egress and credentials.

**Exit criteria:**
- `results/ci/x86-replay.txt` shows 40 of 40 `ok` on x86_64, with scored fields equal to the arm64 record.
- `results/escape/` holds the escape probe's report and each denied call's errno, before and after the allowlist. It
  also holds the syscall lists traced on arm64 and x86_64, and a CI gate shown passing and failing, with logs.
- `results/escape/userns.txt` shows a private host uid range for each sandbox, and the rerun
  `results/host/reach.txt` still shows EACCES.
- `results/probe/runsc-pids.txt` shows a process cap on gVisor, or links the upstream issue.
- `results/egress/` shows each attack with what the upstream logged. It also shows the allowlist refusing at the
  same request on replay.
- `results/creds/` shows no copy of any credential, a planted copy found, every reflected credential refused, and a
  closed episode's credential rejected.

**Issues:**
- **[#29](https://github.com/dbabi/envfarm/issues/29) amd64-ci ([#29](https://github.com/dbabi/envfarm/issues/29))** (1 day): build, snapshot and replay on x86_64 in CI, and measure the 32-bit syscall entry points.
  It can start any time after ci-runsc ([#14](https://github.com/dbabi/envfarm/issues/14)), and [#3](https://github.com/dbabi/envfarm/issues/3) needs it.
- **[#3](https://github.com/dbabi/envfarm/issues/3)** (3 days, two pull requests): gate CI on a syscall probe. Then replace the seccomp denylist with an
  allowlist traced on both architectures.
- **[#30](https://github.com/dbabi/envfarm/issues/30) userns-idmap ([#30](https://github.com/dbabi/envfarm/issues/30))** (2.5 days, two pull requests): a user namespace and a private host uid range for each runc and
  crun sandbox. Idmapped layers keep the digests unchanged.
- **[#31](https://github.com/dbabi/envfarm/issues/31) runsc-pids ([#31](https://github.com/dbabi/envfarm/issues/31))** (half a day): find what can cap processes in a gVisor guest. Its sentry doesn't refuse forks at the
  process limit, and only memory.max stops a fork bomb ([results/probe/runsc.txt](../results/probe/runsc.txt)).
- **[#32](https://github.com/dbabi/envfarm/issues/32) egress-suite ([#32](https://github.com/dbabi/envfarm/issues/32))** (2 days, two pull requests): attack the tape socket from inside a sandbox on each runtime. Then
  let a task limit its upstream to listed methods and paths.
- **[#33](https://github.com/dbabi/envfarm/issues/33) session-creds ([#33](https://github.com/dbabi/envfarm/issues/33))** (1.5 days): put agent-gateway behind the recorder, with one session per episode, minted on the
  host and revoked at close. Scan everywhere for copies.

## M5 MicroVMs and many hosts

**Goal:** a runtime interface a microVM can meet, warmpool's Firecracker sandboxes behind it, and 10,000 episodes
through a coordinator. The coordinator survives the death of a worker or of itself. Bare-metal numbers and a run
across two hosts follow once an x86 KVM host exists.

**Exit criteria:**
- `results/conformance/` passes on the fake runtime, runc, crun, runsc and a fake warmpool daemon.
- `results/warmpool/smoke/` shows 20 of 20 same digests at 1 and at 2 sandboxes at once.
- `results/cluster/two-workers.txt` shows a killed worker and a killed coordinator. Each run ends with every seed
  once.
- `results/cluster/farm-10k/` shows 10,000 results, each equal to its seed's reference digest. No mounts, cgroups,
  sockets or fds leak.
- Once the x86 host exists, [#7](https://github.com/dbabi/envfarm/issues/7) closes the milestone with `results/x86/` and `results/cluster/two-hosts.txt`.

**Issues:**
- **[#34](https://github.com/dbabi/envfarm/issues/34) runtime-contract ([#34](https://github.com/dbabi/envfarm/issues/34))** (2.5 days, two pull requests): a conformance suite every backend must pass. Then a runtime
  interface with no host path into the sandbox.
- **[#1](https://github.com/dbabi/envfarm/issues/1)** (3.5 days in envfarm, two pull requests): a warmpool backend tested against a fake daemon on the Mac. Then
  a 20-seed smoke run on nested KVM in the VM.
- **[#6](https://github.com/dbabi/envfarm/issues/6)** (3.5 days, two pull requests): a lease coordinator that loses no seed when a worker or the coordinator
  dies. Then 10,000 episodes with leak counters.
- **[#7](https://github.com/dbabi/envfarm/issues/7)** (3 days once the host exists, two pull requests): bare-metal runs of every runtime, and Firecracker at 200
  seeds. Then one run across the VM and the x86 host.

## Blocked

- **[#7](https://github.com/dbabi/envfarm/issues/7)** waits for an x86_64 host with `/dev/kvm`, running Ubuntu 26.04 with cgroup v2, that the maintainer can reach
  over SSH. On this Mac, gVisor on KVM crashed the VM at 16 sandboxes at once
  ([results/kvm/](../results/kvm/README.txt)).
- **[#1](https://github.com/dbabi/envfarm/issues/1)**'s second pull request waits for changes in [warmpool](https://github.com/dbabi/warmpool), a separate Firecracker project by the
  same author. The first pull request files them as warmpool issues.
- **[#33](https://github.com/dbabi/envfarm/issues/33) session-creds ([#33](https://github.com/dbabi/envfarm/issues/33))** waits for two agent-gateway changes: minting a session with a time limit, and revoking it.
- README keeps saying that the KVM runs wait for an x86 host until [#1](https://github.com/dbabi/envfarm/issues/1)'s smoke run passes.

## Later

Not scheduled:
- Branching a live episode: snapshot it after step k and continue it several ways. It needs [#1](https://github.com/dbabi/envfarm/issues/1), and a tape path
  that survives a restore.
- A task with two stand-in services, through routing to several named upstreams. Routing widens egress, so it waits
  until egress-suite ([#32](https://github.com/dbabi/envfarm/issues/32))'s attacks run against it.
- A snapshot built from hosted copies of its packages, so anyone can rebuild the same snapshot digest. Alpine's
  repositories drop superseded packages, so this needs a copy of each file.
- A warm row for the microVM backend: a warmpool template whose policy already waits for its start line. It needs
  streamed stdin in warmpool's exec.
- Real model keys through agent-gateway. Until then, only stand-in upstreams take part.

## What could change this plan

- The reference's scored fields must equal the original record's. If any differ, an M1 or M2 change moved a score,
  and [#9](https://github.com/dbabi/envfarm/issues/9) stops until the cause is found.
- Lima may not layer writable mounts inside the read-only checkout. Then results and tapes are written on the VM
  disk and copied to the Mac with `limactl copy`.
- gVisor may not run on GitHub's hosted runners. Then gVisor claims rest on the VM files alone.
- Idmapped overlay layers may not work with this kernel and these runtimes. userns-idmap ([#30](https://github.com/dbabi/envfarm/issues/30)) then takes 4 to 5 days.
- runsc may refuse to restore this sandbox shape. runsc-restore ([#27](https://github.com/dbabi/envfarm/issues/27)) then records the reason.
- session-creds ([#33](https://github.com/dbabi/envfarm/issues/33)) and [#1](https://github.com/dbabi/envfarm/issues/1)'s second pull request depend on work in agent-gateway and warmpool.
- Not checked while planning: the CI trigger cause, whether this VM shows steal or counts instructions, and whether
  any socket family reaches outside a sandbox. Also unchecked: whether GitHub's x86_64 runners have `/dev/kvm`, and
  whether gVisor's file proxy reaches the tape socket under a root-only parent.
