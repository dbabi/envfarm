# Results

Every run below was made by `hack/bench.sh` inside the envfarm Lima VM (Ubuntu 26.04, 4 vCPU, 5901 MiB, kernel 7.0)
on an Apple M5 Pro, in one pass on the current commit. Each run directory holds the full command (`command.txt`),
its stdout and stderr, `episodes.jsonl` (one scored result per episode, trajectory included) and `summary.json`.
The Mac was shared with other workloads (its load averages are in `host-load.txt`), so wall-clock columns vary
between identical runs; `rep-*` repeats each runtime 3 times.

Columns: `slots` is the cap on episodes running at once (0: memory and CPU reservations decide, which on this VM is
16 x 0.25 CPU). `episode p50 / p95` is the wall time of one episode from fork to close. `CPU ms/episode` and
`peak mem` are read from the episode's cgroup, so they include the runtime's in-sandbox processes (for runsc, the
sentry and gofer) but not the `runc run`/`crun run` process outside it (see shim/).

## Runs

| run | runtime | mode | episodes | slots | peak running | wall s | episodes/min | mean score | episode p50 / p95 ms | fork p50 ms | CPU ms/episode (mean) | peak mem MiB p50 / max | disk KiB p50 | outcomes |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| live-runc-1 | runc | live | 200 | 0 | 16 | 20.8 | 577 | 0.782 | 1558 / 2365 | 0.7 | 315 | 16.6 / 17.7 | 0.34 | ok=200 |
| live-runc-2 | runc | live | 200 | 0 | 16 | 16.6 | 724 | 0.814 | 1289 / 2183 | 0.6 | 253 | 16.6 / 17.8 | 0.34 | ok=200 |
| parallel-crun-200 | crun | replay | 200 | 200 | 200 | 16.3 | 737 | 0.814 | 14397 / 15956 | 36.6 | 248 | 16.4 / 16.7 | 0.34 | ok=200 |
| parallel-crun-all | crun | replay | 200 | 200 | 200 | 16.3 | 737 | 0.814 | 13661 / 16177 | 204.3 | 255 | 16.4 / 16.7 | 0.34 | ok=200 |
| record-runc | runc | record | 200 | 0 | 16 | 27.2 | 441 | 0.814 | 1980 / 2959 | 0.9 | 395 | 16.6 / 19.3 | 0.34 | ok=200 |
| rep-crun-1 | crun | replay | 200 | 0 | 16 | 57.4 | 209 | 0.814 | 4313 / 7493 | 1.8 | 790 | 16.5 / 17.0 | 0.34 | ok=200 |
| rep-crun-2 | crun | replay | 200 | 0 | 16 | 35.3 | 340 | 0.814 | 2481 / 5135 | 1.0 | 506 | 16.5 / 16.7 | 0.34 | ok=200 |
| rep-crun-3 | crun | replay | 200 | 0 | 16 | 36.3 | 330 | 0.814 | 2752 / 4274 | 1.4 | 524 | 16.5 / 16.9 | 0.34 | ok=200 |
| rep-runc-1 | runc | replay | 200 | 0 | 16 | 54.3 | 221 | 0.814 | 4174 / 6118 | 1.4 | 700 | 16.6 / 19.3 | 0.34 | ok=200 |
| rep-runc-2 | runc | replay | 200 | 0 | 16 | 29.2 | 411 | 0.814 | 2144 / 3154 | 1.2 | 416 | 16.6 / 19.3 | 0.34 | ok=200 |
| rep-runc-3 | runc | replay | 200 | 0 | 16 | 52.6 | 228 | 0.814 | 3178 / 10370 | 1.2 | 572 | 16.6 / 19.6 | 0.34 | ok=200 |
| rep-runsc-1 | runsc | replay | 200 | 0 | 16 | 172.8 | 69 | 0.814 | 12545 / 24583 | 1.3 | 2670 | 28.1 / 29.3 | 0.34 | ok=200 |
| rep-runsc-2 | runsc | replay | 200 | 0 | 16 | 143.4 | 84 | 0.814 | 10556 / 18240 | 1.2 | 2233 | 28.0 / 29.5 | 0.34 | ok=200 |
| rep-runsc-3 | runsc | replay | 200 | 0 | 16 | 400.0 | 30 | 0.814 | 19068 / 117208 | 2.0 | 5317 | 28.1 / 29.5 | 0.34 | ok=200 |
| replay-crun | crun | replay | 200 | 0 | 16 | 17.0 | 705 | 0.814 | 1230 / 2167 | 0.8 | 280 | 16.5 / 16.8 | 0.34 | ok=200 |
| replay-crun-16 | crun | replay | 200 | 16 | 16 | 12.1 | 995 | 0.814 | 905 / 1497 | 0.7 | 202 | 16.5 / 16.8 | 0.34 | ok=200 |
| replay-runc-1 | runc | replay | 200 | 0 | 16 | 24.7 | 485 | 0.814 | 1793 / 2769 | 1.1 | 367 | 16.6 / 18.0 | 0.34 | ok=200 |
| replay-runc-2 | runc | replay | 200 | 0 | 16 | 26.6 | 452 | 0.814 | 1941 / 3013 | 1.0 | 388 | 16.6 / 20.0 | 0.34 | ok=200 |
| replay-runsc | runsc | replay | 200 | 0 | 16 | 114.1 | 105 | 0.814 | 8062 / 12461 | 1.1 | 1905 | 28.0 / 29.4 | 0.34 | ok=200 |
| sweep-runc-128 | runc | replay | 200 | 128 | 128 | 93.2 | 129 | 0.814 | 30204 / 81430 | 138.2 | 1063 | 16.6 / 19.4 | 0.34 | ok=200 |
| sweep-runc-16 | runc | replay | 200 | 16 | 16 | 37.6 | 320 | 0.814 | 2369 / 6255 | 1.3 | 460 | 16.6 / 18.0 | 0.34 | ok=200 |
| sweep-runc-32 | runc | replay | 200 | 32 | 32 | 25.6 | 469 | 0.814 | 3721 / 5732 | 1.5 | 373 | 16.6 / 19.9 | 0.34 | ok=200 |
| sweep-runc-4 | runc | replay | 200 | 4 | 4 | 52.3 | 230 | 0.814 | 932 / 1812 | 1.0 | 270 | 16.8 / 18.2 | 0.34 | ok=200 |
| sweep-runc-64 | runc | replay | 200 | 64 | 64 | 29.8 | 403 | 0.814 | 8266 / 13211 | 3.7 | 416 | 16.6 / 17.9 | 0.34 | ok=200 |
| sweep-runc-8 | runc | replay | 200 | 8 | 8 | 86.5 | 139 | 0.814 | 2337 / 13167 | 2.0 | 662 | 16.7 / 18.2 | 0.34 | ok=200 |

`parallel-runc-all` has no row: on an earlier commit, 200 runc sandboxes at once ran the VM out of memory
(results/runs/parallel-runc-all/README.txt), so `hack/bench.sh` runs the 200-at-once step on crun.

## Other evidence

- `determinism.txt`: every replay compared with the runc record, seed by seed (`envfarm compare`).
- `grader-forge.txt`: the `tasks/forge` attacks run as real episodes on runc, crun and runsc, one seed per attack,
  recording what each gets from today's grader (`hack/grader-forge.sh` in the VM): four forge a perfect score, one
  reads the hidden answers, the planting attacks are ignored, and the correct solution also scores 9 of 9.
- `sched-stress.txt`: the scheduler tests, 300 runs under the race detector.
- `snapshot-packages.txt`: the Alpine packages in the snapshot.
- `host-load.txt`: the Mac's load averages before and after the bench.
- `live-nondeterminism.txt`: two live runs (no tape) compared.
- `trace/`: per-phase spans of a 16-slot and a 200-at-once crun replay, as Perfetto traces (`envfarm trace`).
- `startup/cold.md`: the cold-start breakdown read from those two runs: fork, runtime start and first trajectory line.
- `host/`: `reach.txt` is the host-side probe (`hack/host-reach.sh`): during a live run, a process as uid 10000 is
  refused the snapshot, another sandbox's layer, every episode's socket, the sandbox cgroups and the runtime state,
  and root (the control) reaches each. `vm-mounts.txt` shows the VM's read-only checkout mount.
- `probe/`: isolation and budget probes per runtime (`envfarm probe`).
- `shim/`: memory of the runtime processes outside the sandbox cgroups.
- `vm-test.txt`: the real-runtime tests, run as root in the VM (`make vm-test`).
- `00-vm-probe.txt`: the VM's kernel, `/dev/kvm`, cgroup controllers and memory.
- `kvm/`: gVisor on nested KVM, from an earlier commit: it crashed the VM under load.
