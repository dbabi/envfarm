# envfarm: Reviews

Each review gives its scope, its method, what held up, and where each change landed. Newest last. Earlier reviews
are recorded in [DECISIONS.md](../../DECISIONS.md) 17 and in the pull requests that ran them.

## 2026-12-01: the split grader's design (#4, part 2)

**Scope:** the runner and checker design for #4's second pull request, before any of its code. **Method:** five
lenses (forge, protocol, fidelity, lifecycle and scope), each reading the code and prototyping in Python. A skeptic
then tried to refute each blocker and major finding. **Result:** 17 findings held, 23 minor ones passed unverified,
and 7 were refuted. [ARCHITECTURE.md §8](ARCHITECTURE.md#8-grading) holds the design as the review left it.

What held, and the change:
- **The runner's header could sit in Python's stdout buffer.** A policy that exits at import, or writes first, then
  turns its own fault into `grader-error`. The runner now writes the header on its own descriptor before it loads any
  of the policy's code, and the policy's prints go elsewhere (§8, item 1).
- **The checker could crash on hostile lines:** a list as an id, a huge integer in an "almost" compare, deep nesting,
  NaN, an over-long integer, or None where a number belongs. Each would end the episode in `grader-error`. The checker
  now treats every runner byte as hostile, and a bad line fails only its own case (§8, item 3).
- **A policy could make the grader's mount fail.** The runtime creates the grader's mount point in the sandbox at
  Exec time, after the policy has run. A policy that fills the layer makes that fail as a runtime error, retried
  until the seed is dropped. This holds for today's grader too. Part 2 creates the mount target from the host before
  the policy runs.
- **A record retry finds its own tape.** The tape is saved before a late runtime failure, and the retry then refuses
  to overwrite it. Filed as #57, in milestone 1.
- **Two sandboxes need their own bookkeeping.** The checker's sandbox needs an id that keeps the run's token
  (`<id>-check`), its own close, and its fork, CPU and close time in the result. Otherwise the before and after
  numbers hide the cost the issue asks for (§8, item 2).
- **The forge suite would pass the new grader vacuously:** no attack targets the runner and checker boundary, and
  `hack/grader-forge.sh` asserts nothing. Part 2 adds boundary attacks, and the script fails on any forge, any
  `grader-error`, or a control that isn't 9 of 9. CI runs it, accepting `oom` on runsc only, as the replay step does
  (§8, item 6).
- **A `-legacy-grader` mode would keep a forgeable grader in the binary.** There is none; the "before" column comes
  from part 1's committed run (§8, item 5).

Left to part 2's pull request: whether a checker stopped by its budget is a budget outcome or a runtime failure. The
reviewers split on it.

## 2026-12-01: the v1 plan, its milestones and its issues

**Scope:** PLAN.md as first drafted, the seven GitHub milestones and their gates, and the issues behind them.
**Method:** five lenses (v1 completeness for a stranger, gate checkability, order and effort, evidence and style, and
scope), each reading the repository, the GitHub state and agentbox's plan. A skeptic then tried to refute each blocker
and major finding. **Result:** 60 findings held, 51 minor ones passed unverified, and 10 were refuted.
[DECISIONS.md](../../DECISIONS.md) 25 lists what changed and why.

The findings that changed the most:
- **The release order was circular.** The quickstart gates timed a download that the plan published only after the
  gate, the tarball held only the binary, and v0.1.0 would have shipped unsigned. Now each release is first a signed
  pre-release, and the tarball carries what the quickstart runs.
- **No stranger's task could run:** no way to give a task its own repository and packages, a stand-in that spoke only
  fixtest's API, and no way for an unmodified SDK to reach the Unix socket. #51 and #52 now cover all three.
- **The trust promise went past the design.** The grade is unforgeable only for the runner and checker shape, and
  runc and crun share the host kernel. PLAN's first paragraph now says both.
- **The first real credential came before its allowlist.** #32 moved into milestone 4, before #52.
- **About 20 gate clauses could pass or fail on noise, or always passed.** Each is now a pass condition with numbers.
- **Evidence gaps,** each now committed: the ruleset (`results/ci/ruleset.txt`), CI on every push to `main`
  (`results/ci/main-runs.txt`), the bounds tests (`results/host/bounds-tests.txt`) and the pace of recent work
  (`results/plan/pace.txt`). `results/ci/runsc.txt` no longer calls a failed CI run green.

## 2026-12-01: these docs, fact-checked before merge

**Scope:** ARCHITECTURE.md, PLAN.md, README.md, STATUS.md and DECISIONS.md 24. **Method:** five checkers, each on one
slice: the evidence for ARCHITECTURE §0 to §7 and for §8 to §16, the evidence and commands in README, STATUS and
DECISIONS, ARCHITECTURE against the code, and every doc against [STYLE.md](../STYLE.md). **Result:** 104 findings,
many found by more than one checker, all fixed before merge.

The changes that mattered most:
- Principle 4 and the §1 checker row claimed the split grader as built. Both now say it is v1 work.
- "No host clock reaches the episode" was wrong: the probe shows the episode reads the host's clocks. It now says the
  tape adds no host clock.
- The forge suite is 12 attacks and a control, not 13 attacks.
- The milestone 1 gate said every number cites `results/`. `hack/docs-links.sh` checks only that links and
  backticked `results/` paths resolve, so the gate now says that.
- `results/host/vm-mounts.txt` showed the author's local checkout path. It now shows `<checkout>`.
- The quickstart gained the clone step, the exact Go version, the VM's memory check and `sudo` where envfarm needs
  root, and warns before every command that overwrites tapes or `results/`.
