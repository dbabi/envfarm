# Docs standard

This standard covers `README.md`, `SECURITY.md`, `docs/*.md` and `docs/design/*.md`. `DECISIONS.md` and `STATUS.md` are the working
record: they may hold internal detail, but rule 5 applies there too.

## Who the reader is

A developer who has never heard of envfarm. They want to know, in this order: what it is, whether it works yet, why
they would want it, and how to try it.

## Rules

1. **Describe what it does, not how we plan it.** Planned work goes in "Not yet", "Designed, not built", STATUS.md
   or docs/design/PLAN.md, marked as planned. docs/design/PLAN.md is planned work by design, so this rule doesn't
   apply to it; rule 2 still applies to every measured number on it. docs/design/ARCHITECTURE.md holds the built
   design and the planned one, and each planned part says so.
2. **Numbers are measured.** Every number links to the file under `results/` that holds the command and its output.
3. **Plain words.** One idea per sentence, active voice, about 20 words or fewer. No hype, superlatives or emoji.
   State each limit once, plainly.
4. **Commands work.** State the prerequisites and the machine (Mac or VM) before a command. Warn before a destructive
   command, every time it appears.
5. **Nothing private.** No secrets, personal data, employer names or URLs, internal hostnames or author-specific local
   paths, in any page or commit.
