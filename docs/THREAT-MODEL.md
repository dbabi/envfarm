# Threat model

envfarm runs untrusted policies: scripted ones today, model-driven agents later. This page says what an episode can
reach, what stops it, and what isn't covered yet. The evidence behind each line is in
[results/probe/](../results/probe/), [results/grader-forge.txt](../results/grader-forge.txt) or the named unit test.

## What runs where

- **Host:** the Linux machine (in v0, a Lima VM on a Mac) running `envfarm` as root. It mounts overlays, creates
  cgroups, serves the tape socket and runs the OCI runtime.
- **Sandbox:** one per episode. A copy-on-write fork of a snapshot, one cgroup with the budget, and one or more
  containers (Execs) on that filesystem.
- **Policy Exec:** the untrusted code. **Grader Exec:** trusted code, run after the policy has exited, on the
  filesystem the policy left behind.

## Trust boundaries

| Boundary | What enforces it | Measured |
|---|---|---|
| VM ↔ the Mac | The checkout is mounted read-only into the VM, with only `results/` and the tapes writable; Virtualization.framework enforces it from the host | root in the VM can't write the Makefile, `.git`, `hack/` or the sources, even after a remount (results/host/vm-mounts.txt) |
| Sandbox ↔ network | Empty network namespace (loopback only); the only way out is the tape's Unix socket | only AF_UNIX, AF_INET and AF_INET6 open (a seccomp rule refuses the rest, AF_VSOCK and AF_NETLINK included); `lo` is the only interface on runc and crun, and gVisor lists none; 1.1.1.1 and the VM gateway give ENETUNREACH, a host listener on 127.0.0.1:18162 ECONNREFUSED (results/probe/families-*.txt) |
| Sandbox ↔ tape proxy | The proxy forwards only origin-form paths to its one upstream, and its transport can dial only that address; each episode may make 1000 exchanges or 16 MiB (request lines included), headers are capped at 8 KiB, and at most 16 requests are held at once | unit tests send absolute, authority, opaque and `//host` targets over a real socket: none reaches another host |
| Sandbox ↔ host users | The socket is the sandbox uid's, 0600, in a root-owned 0710 directory mounted read-only, so the sandbox can reach it but can't write the host's /run | unit test of the modes; owners are set only as root |
| Sandbox ↔ sandbox | Separate pid, mount, ipc, uts and cgroup namespaces; separate overlay upper layers | a second sandbox sees 1 pid and none of the first's processes or files |
| Sandbox ↔ snapshot | overlayfs: the snapshot is only ever a lower layer | the probe digests the snapshot before the first probe and after the last: unchanged on runc, crun and runsc |
| Sandbox ↔ host kernel | no capabilities, no_new_privs, uid 10000, seccomp denylist; with runsc, gVisor's sentry | unshare(USER), unshare(NET), setuid(0): EPERM |
| Policy ↔ grader | The grader's files are mounted only into the grader Exec, after the policy's processes died with its pid namespace. The grader runs as `python3 -I -B` with HOME=/tmp and no user site, compiles stats.py and its tests from source by path, and requires exactly 9 tests | shadow test modules, a `.pth` file in the policy's home and planted bytecode each score a perfect grade against the old grader and the honest 5 of 9 now (run on the Mac against a copy) |
| Episode ↔ host resources | cgroup memory.max (no swap), cpu.max, pids.max; tmpfs-capped writable layer; CPU-time and wall-time kills | see results/probe/: a 64 MiB hog is OOM-killed, a fork bomb is stopped, a spinner gets 0.25 CPU, disk writes hit ENOSPC at 16 MiB, a timeout kills at 1 s |

## Credentials

There are none in a sandbox. The stand-in model needs no key. When a real model is wired in, the key belongs on the
host side of the tape socket (the agentbox keys-broker pattern), never in the sandbox.

## Known limits

- **Seccomp is a denylist,** not an allowlist. Anything not listed is allowed (issue [#3](https://github.com/dbabi/envfarm/issues/3)).
- **No user namespace** with runc or crun: uid 10000 in the sandbox is uid 10000 on the host (issue [#30](https://github.com/dbabi/envfarm/issues/30)).
- **The runtime's own processes are outside the sandbox cgroup.** Each runc-named process holds about 26 MiB, each
  crun one about 2.4 MiB ([results/shim/](../results/shim/)). 200 runc sandboxes at once ran the 6 GiB VM out of
  memory. The scheduler doesn't count this overhead yet (issues [#2](https://github.com/dbabi/envfarm/issues/2), [#22](https://github.com/dbabi/envfarm/issues/22)).
- **The grader still executes the policy's stats.py.** Code planted there runs inside the grader and could print a
  forged score line and exit (issue [#4](https://github.com/dbabi/envfarm/issues/4)).
- **gVisor and processes:** the sentry didn't refuse guest forks at RLIMIT_NPROC. A guest fork bomb is stopped by
  memory.max instead (issue [#31](https://github.com/dbabi/envfarm/issues/31)).
- **CPU time inflates when the host steals the VM's vCPUs.** Under heavy host load one gVisor episode was charged
  25.5 CPU-seconds for policy and grader together, against budgets of 30 and 15 (issue
  [#10](https://github.com/dbabi/envfarm/issues/10)); past a budget, the outcome would depend on the host.
- **The budget counts the runtime's in-sandbox processes.** gVisor's sentry and gofer live in the sandbox cgroup, so
  the same episode costs more CPU and memory there; one near its budget can pass on runc and be stopped on gVisor
  (issues [#18](https://github.com/dbabi/envfarm/issues/18), [#25](https://github.com/dbabi/envfarm/issues/25)).
- **A budget-stopped record leaves a short tape.** Replaying that seed can end differently, in `tape-miss` for
  example (issue [#9](https://github.com/dbabi/envfarm/issues/9)).
- **Concurrent identical requests can swap on replay.** The tape numbers identical requests in the order they
  arrive, so two parallel identical calls that got different answers can come back the other way round (issue
  [#21](https://github.com/dbabi/envfarm/issues/21)).
- **The tape replays what the host recorded.** A tape is trusted input. Anyone who can write the tape directory
  decides what the episode sees.
- **The snapshot digest doesn't frame symlink targets,** so two crafted trees could share a digest (issue [#9](https://github.com/dbabi/envfarm/issues/9)).
