# Agent instructions

These rules apply to Codex, Claude and every other agent working in this repository.

## Docs

- Every change to `README.md`, `SECURITY.md`, `docs/*.md` or `docs/design/*.md` follows [docs/STYLE.md](docs/STYLE.md).
- A number in a doc needs the command and its output under `results/`. Measured, not claimed.

## Changes

1. Every change starts with a GitHub issue.
2. Branch from `main` as `issue-<n>-<slug>`. Never push to `main`.
3. Run `make test lint`, and `make vm-test` for any change to `internal/runtime`, `internal/cgroup` or `hack/`.
4. Open a pull request. The one that finishes the issue says `Closes #<n>`; an earlier one says `Part of #<n>`.
   GitHub reads "close #<n>" as closing even after "not", so write it only in the last one.
5. Merge only when the `test` and `lint` jobs are green. Squash merge.
