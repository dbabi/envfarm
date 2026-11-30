# Startup

Every episode records a span for each phase from fork to close. `envfarm trace RUN/episodes.jsonl` turns a run's
spans into a Chrome trace-event file that [ui.perfetto.dev](https://ui.perfetto.dev) opens. Each episode is one track;
within it the bands are `setup`, `fork` (and the fork's `fork:tmpfs`, `fork:overlay`, `fork:cgroup`), `exec:policy`
(with `policy:exec:spawn`, `policy:exec:run`, `policy:exec:delete`), `digest`, `exec:grade` and `close`.

Two measures name the cold start inside `exec:policy`:

- **runtime start** is the policy's `exec:spawn`: the time from launching the runtime (`crun run`) to the container
  running.
- **first line** is the time from launching the runtime to the policy's first trajectory byte.

Both are in each run's `summary.json`, as `runtime_start_ms` and `first_line_ms`.

## Measured

Two crun replays of the fixtest task, 200 episodes each, made by `hack/bench.sh startup` in the envfarm VM (the
machine and method are in [the results README](../README.md)). One caps concurrency at 16 slots; the other runs all
200 at once. Traces: `results/trace/replay-crun-16.json` and `results/trace/parallel-crun-200.json`.

| phase (p50 / p95 ms) | 16 slots | 200 at once |
|---|---|---|
| fork | 0.7 / 5.6 | 36.6 / 1222.8 |
| runtime start | 18.9 / 45.6 | 1165.4 / 3647.2 |
| first line | 146.9 / 238.4 | 2482.9 / 6602.0 |
| episode total | 905.2 / 1497.1 | 14397.4 / 15955.7 |

Source: `results/runs/replay-crun-16/summary.json` and `results/runs/parallel-crun-200/summary.json`.

At 16 slots a container is running 19 ms after its runtime launches, and the policy prints its first line 147 ms in.
Running all 200 at once, those become 1165 ms and 2483 ms: the extra wall time is startup under contention, not the
policy's own work. The policy phase runs on a CPU budget, so it is not charged for time spent waiting to be scheduled.
