# Decisions

Each entry gives the decision and the reason for it. Newest last.

## 1. Linux runs in one Lima VM (vz, 4 vCPU, 6 GiB); the Mac only builds
The host has no Linux kernel. `hack/vm.sh up` makes one VM from `hack/envfarm-vm.yaml.in`, sized to share the Mac
with other VMs: Ubuntu 26.04, `vmType: vz`, `nestedVirtualization: true`. It mounts only this directory, not `~`, so nothing in the VM can reach agentbox. The checkout is read-only in the VM, with only `results/` and the tapes writable: sandboxes there run hostile code on purpose, and the Mac runs the checkout's Makefile, scripts and sources, so an escape must stop at the VM. Root in the VM can't write it, even after a remount, because Virtualization.framework enforces it (results/host/vm-mounts.txt). Lima's
ssh forward is pinned to 127.0.0.1:18160, inside envfarm's port range. Go cross-compiles on the Mac
(`make build`), and the binary runs as root in the VM, because overlay mounts and cgroup writes need root.
`/dev/kvm` exists in the VM (results/00-vm-probe.txt). v0 can run gVisor on it (`-runtime runsc-kvm`), but on this
Mac only single sandboxes work (decision 14).

## 2. Stdlib only, OCI spec structs written by hand
No dependencies. The OCI runtime-spec subset envfarm writes (process, root, mounts, namespaces, cgroupsPath, masked
paths and seccomp) is about 100 lines. Importing opencontainers/runtime-spec would pull in a module for that.

## 3. Runtime interface = Fork / Exec / Close, not "run a container"
`runtime.Runtime.Fork(snapshot, id, limits) -> Sandbox`, and `Sandbox.Exec / Root / Usage / Close`. A microVM backend
fits the same shape: Fork = restore a VM snapshot with a CoW disk, Exec = a call to an agent in the guest, Close =
destroy. That shape is also what lets the grader run in the same sandbox after the policy without sharing anything
with it (decision 7). The container implementation makes each Exec its own `runtime run` on the shared overlay.

## 4. Snapshot = digest-named immutable rootfs; fork = overlayfs with a tmpfs upper
A snapshot is a directory named by a sha256 over paths, types, modes, owners, link targets and contents
(`internal/snapshot`). Modification times are left out, so a copy keeps its digest. Each sandbox gets a
`lowerdir=snapshot` overlay. The upper layer is a tmpfs of `disk_mib`. That caps disk: the first probe found writes
unbounded (that probe's output wasn't kept), and with the cap they get ENOSPC at 16 MiB (results/probe/). It also charges written pages to the writer's memory cgroup, so disk
counts against memory too. Forking costs two mounts: about 1 ms p50 at 16 episodes at once, rising to hundreds of
ms when 128 or 200 fork together (results/README.md, fork p50 column).
This is a filesystem snapshot only. Restoring process memory (CRIU, `runsc checkpoint`, Firecracker snapshots) is what
the microVM backend is for.

## 5. One cgroup per sandbox, created by envfarm; the runtime nests under it
envfarm creates `/sys/fs/cgroup/envfarm/<id>` with memory.max (swap 0), cpu.max and pids.max. The runtime's per-exec
group is a child of it. So the limits and the counters (cpu.stat, memory.peak, memory.events oom_kill, pids.peak)
cover everything the sandbox runs, gVisor's sentry and gofer included, and they are read the same way for every
runtime.

## 6. Isolation: Network=none + Unix socket; no caps, nnp, non-root uid, seccomp denylist
- An empty network namespace (loopback only). The episode's only way out is the tape's Unix socket, bind-mounted
  at /run/envfarm (the agentbox pattern). There is no proxy on any network for it to reach.
- Every capability set is empty, no_new_privs is on, and the uid is 10000, which has no account on the host.
- The seccomp profile is **default-allow with a denylist** of escape primitives: namespaces, mounts, keyrings, bpf,
  io_uring, userfaultfd, perf, modules, ptrace and clock setting. clone gets one rule per CLONE_NEW* bit and clone3
  answers ENOSYS (agentbox's trick, copied with a note). A denylist is weaker than podman's allowlist. v0 takes it
  because the allowlist would need agentbox's profile builder ported. With no capabilities most denied calls fail
  anyway, and gVisor is the strong layer when it matters. Porting the allowlist is in STATUS.md.
- No user namespace in v0: rootfs ownership would need idmapped mounts or chowned copies. Listed for later.

## 7. The grader runs after the policy, in the same sandbox, with a mount the policy never had
The policy Exec ends with its pid namespace, so nothing it started is left. The grader Exec then gets
`tasks/<task>/grader` bind-mounted read-only at /grader. The grader runs the *original* visible tests and the hidden
tests against `stats.py`, so a policy that edits the tests (the `hack-test` candidate) gains nothing. Known limit: the
grader imports the policy's code, so a policy that plants code in stats.py could fake the grader's output. A grader
that runs the code in a child process with a nonce on its own fd would close that. Not in v0.

## 8. Record/replay at the HTTP layer over the socket, matched by (method, path, canonical body, occurrence)
The tape stores each request and response. Replay matches on the key plus how many times that key was seen before,
so repeated identical requests replay in order. A miss answers 599 and is counted, never forwarded. A tape is one
file per seed. The stand-in model is deliberately non-deterministic: it samples a candidate at random, with fresh ids
and timestamps. A live rerun with the same seed differs, and only the tape makes reruns identical; results/ measures
both.

## 9. Budgets are CPU time; wall clock is only a backstop
The first 200-episode run at 64 concurrent on 4 vCPUs was **not** deterministic: many seeds differed between record
and replay (that run's files weren't kept). Its
budgets were wall-clock (30 s episode, and the policy's own 10 s subprocess timeout), and under contention episodes
stretched past them, at different steps on different runs. A record that timed out early leaves a short tape, and the
replay then misses. Fix:
- Exec takes a `CPULimit`. It polls the exec's cgroup `cpu.stat` every 20 ms and kills at the limit. The task sets
  `cpu_budget` and `grade_cpu_budget`. Wall timeouts (300 s / 120 s) stay as backstops for a wedged runtime.
- CPU time stretches far less than wall time, but it does stretch. In a VM on a busy host, time the host takes the
  vCPU away is still charged to whatever the guest was running, and contention costs cycles. Across the identical
  runc replays in results/, the mean CPU per episode ranges from 0.37 s to 0.70 s (1.9x). So the budget is set far
  above what episodes use: 30 CPU-seconds for the policy and 15 for the grader, against under 1 s typical on runc
  and crun and under 3 s on gVisor. The margin is not unconditional: with the Mac's load average near 60, one gVisor
  episode used 25.5 CPU-seconds (results/runs/rep-runsc-3, seed 137). Budgets that steal can't inflate are issue
  [#10](https://github.com/dbabi/envfarm/issues/10). The determinism claim holds while no episode comes near its budget.
- The policy sets no wall-clock timeouts of its own.
- The scheduler's default CPU capacity is the real core count, so by default it doesn't overcommit cpu.max.

After the fix: record vs replay and replay vs replay are 200/200 identical (results/determinism.txt), including a run
with all 200 admitted at once, overcommitted. An episode a budget does stop (timeout, CPU, OOM, tape limit) is scored
0, and its digest covers only the task, snapshot, seed and outcome: how far it got before the kill depends on the
host (decision 16).

## 10. Scheduler: FIFO admission by reserved memory + CPU (+ optional slot cap), retry only runtime failures
Jobs reserve what their limits ask for. A job that can never fit fails at once (ErrTooBig) instead of blocking the
queue. Failures wrapped as `runtime.ErrInfra` (fork failed, container never started, the runtime process itself was
killed, tape socket couldn't listen) are tried up to 3 times in all, at the back of the queue. Episode failures (timeout, OOM, bad patch) are results, not errors,
and are never retried: a retry would bias the score. The first version waited on a `sync.Cond`, and under
`-count=300` a cancel test hung with no job goroutines left. I didn't find the lost wakeup by reading the code. I
replaced the cond with a 1-buffered wake channel, where a send that finds the buffer full is redundant by
construction. The scheduler tests then passed 300 runs in a row under `-race` (results/sched-stress.txt).

## 11. gVisor: --overlay2=none, --host-uds=open, pids headroom for the sentry
- runsc's default rootfs overlay keeps writes in sentry memory, where the host can't digest them. `--overlay2=none`
  sends them to the host overlay.
- `--host-uds=open` lets the guest connect to the bind-mounted tape socket.
- Host `pids.max` counts the sentry's own threads. At pids=32 a guest fork bomb killed the sentry (it exited with no
  output; that probe's output wasn't kept) instead of getting EAGAIN. With runsc the host cap is now pids+256, and the spec sets RLIMIT_NPROC for the guest.
  Measured: the sentry does not refuse forks at RLIMIT_NPROC. The bomb ran until memory.max OOM-killed the sandbox at
  64 MiB, so the budget holds through memory, not pids (results/probe/runsc.txt). Under runc, RLIMIT_NPROC is not set,
  because it counts the uid's processes across every sandbox on the host.
- The guest's own `time.process_time()` misreads CPU under the systrap platform: the spin probe reports more than
  the 0.25 CPU the host cgroup allows (results/probe/runsc.txt, `spin`). envfarm only trusts the host counters.

## 12. Ports and names
Every listener is on 127.0.0.1 or a Unix socket, and TCP ports stay in 18160-18169:

| port | use |
|---|---|
| 18160 | Lima's ssh forward |
| 18161 | the stand-in model, in record and live mode |
| 18162 | the probe's host listener |
| 18163 | reserved for the coordinator (issue #6), only if its Unix socket can't be forwarded |
| 18164-18169 | free |

New listeners use Unix sockets. Sandboxes live under /var/lib/envfarm/sandboxes and
/sys/fs/cgroup/envfarm (episode ids are `<run id>-<seed>-<attempt>`; `envfarm probe` uses `probe<hex><name>`), the
VM is named envfarm, and temp files start with envfarm.

## 13. Admission doesn't yet count the runtime's own memory; the 200-at-once run uses crun
`runc run` and `crun run` stay attached for the container's life, outside the sandbox cgroup (results/shim/ has the
measured RSS per runtime process). 200 runc sandboxes at once ran the 5.8 GiB VM out of memory: the kernel's global
OOM killer took a `runc` process holding 28 MiB (results/runs/parallel-runc-all/README.txt). 200 crun sandboxes fit
(results/runs/parallel-crun-all/vm-memory.txt). So the 200-at-once run uses crun; the CLI default stays runc. Next is
to charge the runtime process to the sandbox (start it inside the cgroup with CLONE_INTO_CGROUP) or to add a
per-runtime overhead to each reservation (issue [#2](https://github.com/dbabi/envfarm/issues/2)).

## 14. gVisor's KVM platform: probed, not benchmarked, on this Mac
`runsc-kvm` passes every probe one sandbox at a time; its four budget probes took 10-18 s each, against 2.9-6.2 s on
systrap in results/probe/runsc.txt. A 200-episode replay at 16 concurrent made Virtualization.framework kill the VM (VirtualMachineStateError).
One at a time, a 40-episode replay was stopped before writing a summary, with the kernel logging timer stalls
(results/kvm/). Nested KVM on an M5 under vz is fine for a smoke test and not for throughput, so the KVM numbers wait
for an x86 KVM host (issue [#7](https://github.com/dbabi/envfarm/issues/7)).

## 15. SIGTERM cancels like SIGINT
Killing a run with SIGTERM used to skip the deferred Close calls and left overlay mounts, tmpfs layers and cgroups
behind. Both signals now cancel the run's context, so each running episode closes its sandbox before exit; every
step of that is bounded (about 30 s worst case with a wedged runtime). A second signal exits at once. SIGKILL, a
second signal or a crashed VM still leaves debris. `envfarm sweep` (and every `run`/`probe` at start) removes it:
each run and probe holds an flock on /run/envfarm/runs/<token>.lock for its life, and the sweep cleans only
sandboxes whose token's lock is free, so it never touches a live run (decision 19).

## 16. Seccomp refuses socket families outside AF_UNIX, AF_INET and AF_INET6
The profile is default-allow, and `socket()` had no rule: an episode could open AF_VSOCK (the vz VM has a vsock
device), AF_NETLINK or AF_PACKET. One rule now refuses `socket()` and `socketpair()` for every family but the three
episodes use. It is one EPERM rule per blocked family value, each a single masked-eq on the low 32 bits
((domain & 0xffffffff) == family), not one rule with several `!=` comparators: this libseccomp ORs comparators on the
same argument instead of ANDing them, so a combined "!= each allowed" rule refused every family, AF_UNIX included.
The mask catches the int-truncation trick (socket(0x100000028) is AF_VSOCK). Measured on runc, crun and runsc: only
AF_UNIX, AF_INET and AF_INET6 open, AF_INET reaches only loopback, and replays stay 200 of 200
(results/probe/families-*.txt, results/determinism.txt). The probe runs probe.py from a read-only bind mount of
tasks/probe, not the copy baked into the snapshot, so a new probe mode leaves the snapshot digest alone until #9.

## 17. A pre-publish review, and what it changed
Before the first push, five reviewers read the code, the isolation, the docs, the CI and what would be published, and
three independent verifiers checked each finding; 63 of 69 held up. The ones that changed the design:
- **The grader was steerable.** It ran with HOME in the policy's /work and with the repo first on sys.path, so a
  policy could plant shadow test modules, a `.pth` file or stats.py bytecode in `__pycache__` and score perfectly
  without a fix. The grader now runs as `python3 -I -B` with HOME=/tmp and no user site, compiles stats.py and its
  tests from source by path, and requires exactly 9 tests (results/grader-forge.txt runs each attack against the
  grader before and after).
- **The tape recorder was an open proxy.** It joined its target URL with the request target the policy sent, and an
  opaque target (`http:@other-host/`) became userinfo plus a new host. It now forwards only origin-form paths, its
  transport dials only the model's address, and each episode may make 1000 exchanges or 16 MiB; past that both the
  recorder and the replayer answer 429 at the same request, and the outcome is `tape-full`. Request lines count
  toward the 16 MiB, headers are capped at 8 KiB, and at most 16 requests are held at once.
- **Cancellation looked like a timeout.** Ctrl-C or SIGTERM ended every in-flight episode as a scored `timeout` and
  saved partial tapes. An interrupted episode now returns no result and saves no tape.
- **Budget kills weren't deterministic.** Where a timeout or CPU kill lands depends on the host, so those results
  could differ between replays. They are now scored 0 with a digest of task, snapshot, seed and outcome only.
- **Misclassified failures.** A policy that made its workspace undigestible got its seed retried and dropped (now it
  is a result); a runtime process killed by the host was scored as the policy's exit (now it is a runtime failure);
  a broken grader read as `ok` (now `grader-error`); the grader's score line was lost past 64 KiB of output (now
  the tail is kept); Exec's kill could wait forever on a wedged runtime (now every step is bounded and the runtime
  process is killed after 10 s).
- **Smaller:** the socket is now private to the sandbox uid, in a root-owned directory mounted read-only, so the
  sandbox can't write the host's /run; replayed responses carry no Date header; upstream failures are taped so a
  replay sees them; uids that wrap to 0 and milli_cpu below the kernel's minimum are refused; a fault in the grader's
  own files is `grader-error`.
A second pass of verifiers then checked every fix against the tree, which found the bytecode route, the socket
directory and a few more, fixed above. Everything under results/ was then regenerated on the final code, except the
runc 200-at-once OOM and the KVM runs, which are marked as from an earlier commit. The repository starts from one
squashed commit.


## 18. CI ran only on manual dispatch for the repo's first minutes
When the repo was new, `push` and `pull_request` events started no CI run, only `workflow_dispatch` did. There was
no workflow or setting to fix: `ci.yml` registered at 2026-11-30T14:48:31Z, and the only push and the mascot PR
happened in those same minutes, before GitHub Actions began creating runs for this repo. Every event since has
triggered CI on its own. `push` runs fire only for `main` (`on.push.branches: [main]`), so pushing a feature branch
makes no push run by design; the `pull_request` trigger gates PRs. Evidence: results/ci/triggers.txt.

## 19. Run identity and the sweep
Run and probe tokens are a short prefix plus 64 random bits (crypto/rand), so two never collide and a sandbox
directory name carries its token before the first '-'. Each run and probe holds an flock on
/run/envfarm/runs/<token>.lock, open for its life; the lock frees however the process dies, which a lockfile's mere
existence would not catch. `envfarm sweep` (called by every run and probe at start, and runnable alone) cleans the
sandboxes, cgroups, runtime state and socket directories of any token whose lock is free: cgroup.kill and rmdir, the
runtime's delete --force, a detach-unmount of merged and layer, and removal of the directories. It never touches a
token a run still holds. It keys leftovers by the token prefix rather than a separate manifest: the lock already
gives the alive/dead answer, so a manifest would add nothing. Measured on runc, crun and runsc: after a SIGKILL
mid-run, leftovers drop from 16 sandboxes (32 mounts, 16 cgroups, 16 sockets) to 0, and a sweep during a live run
skips its 16 locked sandboxes and that run still ends 200 of 200 (results/sweep/kill9.txt).

## 20. Per-episode spans and the schematic trace
Each episode records a span for every phase from fork to close, plus the policy exec's own spans, and two cold-start
measures: runtime start (the `crun run` to the container running) and first line (launch to the policy's first
trajectory byte). The spans and both measures stay out of the result digest, so timing never changes a result. They
ride in `episodes.jsonl` as microsecond offsets from each episode's own start, not absolute wall times, because the
absolute times would bloat the file and aren't needed: the breakdown a reader wants is within one episode. So
`envfarm trace` reconstructs the cross-episode layout for Perfetto schematically (episodes in seed order, packed
greedily onto a track freed at each start), while every span stays exact relative to its episode. The span-coverage
unit test asserts the top-level spans cover at least 90% of an episode under the fake runtime, where an episode is
microseconds and fixed bookkeeping (usage reads, tape, outcome) is a few percent; on the VM's millisecond execs the
same bookkeeping is under 1%, so the spans cover the episode (results/startup/cold.md).

## 21. A failed isolation layer still reaches nothing on the host
uid 10000 is the sandbox's uid, so a host process a policy somehow starts as 10000 must reach none of envfarm's
files. envfarm's base directory (/var/lib/envfarm) is made 0700 root-owned, which covers the snapshot, every
sandbox's layer and the runtime state in one stroke: all sit under base, so blocking traversal into base blocks them
all. The cgroup parent (/sys/fs/cgroup/envfarm) and the socket parent (/run/envfarm/s) are 0700 root-owned too.
ensureDirs sets this on each Fork rather than once: it is a few cheap syscalls, and the chmod also tightens a
directory an older, looser run left behind; keeping it off the OCI struct leaves the struct copyable (a test copies
it). Each episode's socket directory stays 0710 with the sandbox's gid, because the directory is bind-mounted into
the sandbox and the sandbox's own process reaches the socket through that mount, not the host path; the 0700 parent
only blocks a host process. gVisor's gofer still reaches the socket under the 0700 parent because it runs as root.
The overlay is mounted nosuid, so a setuid file in a snapshot can't escalate. A snapshot or work path containing ','
or ':' is refused: the overlay mount options are a comma-separated list of key=path and ':' separates lowerdirs, so
such a path could inject an option. Measured: during a live run of 16 episodes, uid 10000 is refused every target and
root reaches each (results/host/reach.txt); replays still match the record on 200 of 200 (results/determinism.txt).

## 22. Bounds on what one episode can cost the host
The tape server already caps concurrent exchanges at 16 (a connection past the cap waits for a slot, so no answer
turns on timing); PR 2 closes the rest. A request the server rejects before metering it (an oversized body, a
non-origin-form target) now counts one interaction against the tape limit, so a flood of bad requests ends in
tape-full like any other rather than running until the CPU budget; the recorder and replayer charge it identically,
so a given policy still refuses at the same request on both sides. tape.LoadLimited refuses a file larger than the
episode's own tape limits allow (the metered bytes, times three for base64 and JSON overhead), before unmarshalling
it, so neither can a planted tape exhaust memory nor can the recorder write a tape its own replay would refuse; the
cap is derived from the limits rather than a fixed MaxTape so a task with a large Limits still round-trips. The
layer tmpfs gets nr_inodes = DiskBytes/512, so a policy can't exhaust inode and dentry memory with many empty files,
which the byte cap alone wouldn't stop (measured: ENOSPC at 32759 files on runc and crun; gVisor's gofer is slow
enough that the 20 s probe times out first, results/probe/). The workspace digest caps depth at 64 and the path
count at twice that inode allotment, so an in-budget workspace never digests as unreadable; past either cap the
digest is the result 'unreadable: too many paths', not a runtime failure, since the policy controls its workspace.
Recording refuses to overwrite an existing tape without -force, checked before the episode runs so a collision
fails fast, so a rerun can't silently replace the record the other results were measured against. The tape server
has no read-header or idle timeout: any wall-clock deadline is a host clock the policy could see fire in one run and
not the next; a stuck connection instead holds one of the 16 in-flight slots until the policy Exec ends, when
srv.Close() tears it down.

## 23. Tasks bring their own policy, and a forge task records the grading vulnerability (#4 PR 1)
Each task's policy/ directory is bind-mounted read-only at /opt/envfarm for the policy Exec, so a task brings its
own policy without a snapshot of its own; fixtest's mounted policy is byte for byte the copy baked into the snapshot
there, so results don't change (replay still matches the record 200 of 200). This is what lets tasks/forge exist
without rebuilding the snapshot (that regeneration is #9). The tape directory is now created only for a record run,
so a live run like forge's works from the read-only checkout, where it can't be made.

tasks/forge is the "before" of #4: thirteen attacks, one per seed, each trying to claim a grade it didn't earn,
run as real episodes on runc, crun and runsc (results/grader-forge.txt), replacing the earlier check that ran on
the Mac against a copy of the grader. Because grade.py loads /work/repo/stats.py in its own process, four attacks
(print-and-exit, patched assert methods, patched TestResult, an always-equal object) forge a perfect 9 of 9,
indistinguishable from the correct solution, and reading the grader's hidden file scores 9 too. The three planting
attacks (a shadow module, planted bytecode, a .pth in the home) are ignored and score the honest 5 of 9, which is
the load-by-path, -I, -B hardening working; a budget-burning stats.py ends as grader-error, the current behaviour
PR 2's new outcome rule will change. PR 2 moves scoring to a runner beside the policy and a checker in a fresh
sandbox so none of these forge.

## 24. The plan to v1 follows agentbox's shape, and v1 means a stranger can install and trust it
The design and the plan now live in `docs/design/ARCHITECTURE.md` and `docs/design/PLAN.md`, which replaces
`docs/ROADMAP.md`. They follow agentbox: numbered sections; GitHub milestones titled `N. Title`, each described by a
`Gate:` of conditions a run can check, most with the path of their evidence; one issue per piece of work, each with a
done-when; a list of what needs the owner; and a kill test. The target moved from "works on the maintainer's VM" to a
v1 a stranger installs from a signed release and trusts. That added milestone 4 (x86_64 in #29; release tarballs,
`envfarm doctor`, a task guide and a real model server in #49 to #52) and the release work in milestone 7 (#53 to #56).
The five old milestones became seven, in this order: gates and true claims, grades a policy can't forge, correct
outcomes and one baseline, install and use, containment, fast startup and density, benchmark and first release.
Grading got its own milestone because a forgeable reward makes every later number conditional. Install comes before
containment and speed so that the kill test (three outside users by the end of milestone 4) runs before the larger
investments. Out of scope for v1, each kept as an issue labelled `v2`: the microVM backend (#1, #34), many hosts (#6),
the KVM and two-host runs (#7), gVisor's KVM platform (#28), restoring a started process (#27) and per-episode
credentials through agent-gateway (#33); v1 keeps one credential on the host side of the tape (#52). The split
grader's design changed after a five-lens review (ARCHITECTURE §8): the runner writes its header on its own
descriptor before any policy code runs, the checker treats every runner byte as hostile, and no in-process grading
mode stays in the binary. The same review found a record-mode retry bug from #45 (#57).

## 25. The plan review reshaped the milestones before they landed
Five lenses reviewed the v1 plan: whether a stranger can install, use and trust v1, whether each gate is checkable,
order and effort, evidence and style, and scope. 60 findings held up ([REVIEWS.md](docs/design/REVIEWS.md)). What
changed, and why:
- **Release order.** A gate that times the download can't wait for the release, and v0.1.0 goes to outside users.
  So signing (#55) moved into milestone 4, each release is first a signed pre-release whose download the gate times,
  and the tarball carries everything the quickstart runs as root.
- **A stranger's own task.** A task now gets its own snapshot (a `docker export` of its image) and a `workspace`
  field; the stand-in speaks chat completions; an in-sandbox forwarder lets an unmodified SDK reach the tape; tape caps
  move into task.json (#51, #52). Without these, no outside task could run, and the kill test would fail by design.
- **A narrower promise.** The grade is unforgeable only for a checker that compares values a runner printed; a test
  suite run in the policy's sandbox can still be forged, and the task guide says so. Only gVisor keeps a hostile
  episode off the host kernel; runc and crun rely on the allowlist and user namespaces.
- **The credential's limits come first.** The method and path allowlist (#32) moved into milestone 4, before the
  first real key; the key goes only on allowlisted requests, and a response that echoes it is refused.
- **Scope.** The startup work (#20, #23, #25, #26) moved to v2: v1 promises install and trust, not speed, and the
  kill test decides whether any returns. vCPU steal (#10) moved into milestone 3, before #9's regeneration, which also
  carries the tape and result format versions. Milestone 6 became density and scale, with streamed, resumable results
  and a 10,000-episode soak (#61).
- **The kill test has an issue** (#60, milestone 5): within 3 weeks of v0.1.0, and milestone 6 waits for its verdict.
- **Gates are pass conditions,** each with numbers and an evidence path. A missed clause keeps its milestone open
  until a later run passes, or until the owner changes the clause here, with the measured number.
- **Needs you grew to ten:** the admin bypass on `main` (the ruleset lets admins skip the checks), loading the Mac on
  purpose, reports in the owner's name, and publishing the escape probe.
