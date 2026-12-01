#!/bin/sh
# Fails when a doc links a relative path that doesn't exist, or names a results/ file in backticks that doesn't
# exist, so a claim can't point at evidence that was never committed. Globs and brace patterns are skipped.
#   hack/docs-links.sh
set -eu
cd "$(dirname "$0")/.."
bad=0
for doc in README.md STATUS.md DECISIONS.md SECURITY.md AGENTS.md docs/*.md docs/design/*.md results/README.md mascot/README.md; do
	[ -f "$doc" ] || continue
	dir=$(dirname "$doc")
	# markdown links: ](target), relative only
	for target in $(grep -o '](\([^)#]*\)' "$doc" | sed 's/^](//' | grep -v -E '^(https?:|mailto:|$)' || true); do
		if [ ! -e "$dir/$target" ]; then
			echo "$doc: broken link: $target"
			bad=1
		fi
	done
	# backticked results/ paths, from the repo root (the backticks are literal: nothing should expand). The plan's
	# milestone gates name the files planned work will produce, so only its lines before "## Milestones" count.
	# shellcheck disable=SC2016
	for path in $(if [ "$doc" = docs/design/PLAN.md ]; then sed '/^## Milestones/,$d' "$doc"; else cat "$doc"; fi |
		grep -o '`results/[^`]*`' | tr -d '`' | grep -v -E '[*{<]' || true); do
		path=${path%%:*}
		if [ ! -e "$path" ]; then
			echo "$doc: missing evidence: $path"
			bad=1
		fi
	done
done
exit "$bad"
