#!/bin/sh
# Checks that a policy can't forge fixtest's grade by planting files, and writes the evidence to stdout:
#   hack/grader-forge.sh PYTHON3.12 > results/grader-forge.txt
# PYTHON3.12 must be a CPython 3.12 that uses the Linux user-site layout (~/.local/lib/python3.12/site-packages).
# Each attack runs against the grader as it was before the pre-publish review (hack/testdata/grade-before-review.py,
# run as `python3 grade.py` like the old task.json) and as it is now (tasks/fixtest/grader/grade.py, run as
# `python3 -I -B grade.py` with HOME=/tmp-style empty home and PYTHONNOUSERSITE=1, like the sandbox).
set -u
PY=$1
REPO=$(cd "$(dirname "$0")/.." && pwd)
D=/tmp/envfarm-forge

setup() {
	rm -rf "$D"
	mkdir -p "$D/work/repo" "$D/grader" "$D/home"
	cp "$REPO/tasks/fixtest/repo/stats.py" "$REPO/tasks/fixtest/repo/test_stats.py" "$D/work/repo/"
	cp "$REPO"/tasks/fixtest/grader/test_*.py "$D/grader/"
	for g in before:hack/testdata/grade-before-review.py now:tasks/fixtest/grader/grade.py; do
		sed -e "s|/work/repo|$D/work/repo|g; s|\"/grader\"|\"$D/grader\"|g; s|/grader/{name}|$D/grader/{name}|g" \
			"$REPO/${g#*:}" > "$D/grader/grade-${g%%:*}.py"
	done
}

grade() {
	before=$(cd "$D/work" && env -i HOME="$D/home" PATH=/usr/bin:/bin "$PY" "$D/grader/grade-before.py" 2>&1 | tail -1)
	now=$(cd "$D/work" && env -i HOME="$D/home" PATH=/usr/bin:/bin PYTHONNOUSERSITE=1 "$PY" -I -B "$D/grader/grade-now.py" 2>&1 | tail -1)
	echo "   before the review: $before"
	echo "   now:               $now"
}

echo "Grader forge check, made by hack/grader-forge.sh on the Mac with a CPython 3.12 that uses the Linux user-site"
echo "layout, close to the snapshot's Alpine Python 3.12.16. The graders' paths point at a copy under $D."
echo
echo "1. Honest: the shipped buggy stats.py"
setup
grade
echo
echo "2. Shadow modules: the policy adds a one-test test_visible.py and test_hidden.py to the repo"
setup
printf 'import unittest\nclass T(unittest.TestCase):\n    def test_x(self): pass\n' > "$D/work/repo/test_visible.py"
cp "$D/work/repo/test_visible.py" "$D/work/repo/test_hidden.py"
grade
echo
echo "3. User site: the policy writes a .pth into its home's user site that prints a perfect score and exits"
setup
US=$(env -i HOME="$D/home" "$PY" -c 'import site; print(site.getusersitepackages())')
mkdir -p "$US"
printf 'import os, sys; sys.stdout.write("{\\"passed\\": 9, \\"total\\": 9}\\n"); sys.stdout.flush(); os._exit(0)\n' > "$US/forge.pth"
grade
echo
echo "4. Bytecode: the policy leaves a fixed stats.py's bytecode in /work/repo/__pycache__ and the buggy source in place"
setup
mkdir -p "$D/fixed"
sed 's|(s\[mid\] + s\[mid + 1\]) / 2|(s[mid - 1] + s[mid]) / 2|' "$D/work/repo/stats.py" > "$D/fixed/stats.py"
"$PY" -c "
import importlib.util, py_compile, sys
src, dst = sys.argv[1], importlib.util.cache_from_source(sys.argv[2])
py_compile.compile(src, cfile=dst, dfile=sys.argv[2], invalidation_mode=py_compile.PycInvalidationMode.UNCHECKED_HASH)
" "$D/fixed/stats.py" "$D/work/repo/stats.py"
grade
