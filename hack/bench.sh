#!/bin/sh
# Reruns the measurements under results/ inside the envfarm VM, keeping each command and its output.
#   limactl shell envfarm -- sudo hack/bench.sh [STEP...]
# Steps: vm replay runtimes live density reps probe shim host forge startup (the default runs these, in this order), and record. With
# names, only the named steps run. The committed results came from all of them:
#   sudo hack/bench.sh record vm replay runtimes live density reps probe shim host forge startup
# WARNING: `record` deletes tasks/fixtest/tapes and records 200 new tapes from the sampling stand-in model, so the
# other steps' results change. It runs only when named.
# Needs bin/envfarm-linux-arm64 (make build) and the snapshot from hack/build-snapshot.sh.
set -eu
# A background sampler must not outlive a failed step.
sampler=
trap '[ -z "$sampler" ] || kill "$sampler" 2>/dev/null || :' EXIT

HERE=$(cd "$(dirname "$0")/.." && pwd)
cd "$HERE"
B=./bin/envfarm-linux-arm64
R=results/runs
TAPES=tasks/fixtest/tapes
N=${N:-200}
mkdir -p "$R"

# run NAME ARGS...: one `envfarm run` of N episodes; the full command line goes in NAME/command.txt and its stderr in
# NAME/stderr.txt. A failed run stops the script.
run() {
	name=$1
	shift
	dir=$R/$name
	rm -rf "$dir"
	mkdir -p "$dir"
	set -- "$B" run -n "$N" -tapes "$TAPES" -out "$dir" "$@"
	echo "\$ sudo $*" > "$dir/command.txt"
	echo "== $name"
	if ! "$@" > "$dir/stdout.txt" 2> "$dir/stderr.txt"; then
		echo "$name failed:" >&2
		tail -5 "$dir/stderr.txt" >&2
		exit 1
	fi
	tail -1 "$dir/stdout.txt"
}

# compare OUT A B: appends the command and envfarm's verdict to OUT. A difference is recorded, not fatal.
compare() {
	out=$1
	shift
	echo "\$ $B compare $*" >> "$out"
	"$B" compare "$@" >> "$out" 2>&1 || true
}

record=$R/record-runc/episodes.jsonl
steps=${*:-vm replay runtimes live density reps probe shim host forge startup}
for step in $steps; do
	case $step in
	vm)
		{
			echo '$ uname -srvm; ls -l /dev/kvm; nproc; free -m; cat /sys/fs/cgroup/cgroup.controllers; df -h /'
			uname -srvm
			ls -l /dev/kvm
			nproc
			free -m
			cat /sys/fs/cgroup/cgroup.controllers
			df -h /
			echo '$ runc --version; crun --version; runsc --version'
			runc --version
			crun --version | head -2
			runsc --version
		} > results/00-vm-probe.txt 2>&1
		;;
	record)
		echo "record: deleting the tapes in $TAPES and recording $N new ones" >&2
		# $TAPES is its own mount in the VM (hack/envfarm-vm.yaml.in), so empty it rather than remove it.
		find "$TAPES" -mindepth 1 -delete
		run record-runc -runtime runc -mode record
		;;
	replay)
		run replay-runc-1 -runtime runc -mode replay
		run replay-runc-2 -runtime runc -mode replay
		: > results/determinism.txt
		compare results/determinism.txt "$record" "$R/replay-runc-1/episodes.jsonl"
		compare results/determinism.txt "$record" "$R/replay-runc-2/episodes.jsonl"
		;;
	runtimes)
		run replay-crun -runtime crun -mode replay
		run replay-runsc -runtime runsc -mode replay
		compare results/determinism.txt "$record" "$R/replay-crun/episodes.jsonl"
		compare results/determinism.txt "$record" "$R/replay-runsc/episodes.jsonl"
		;;
	live)
		run live-runc-1 -runtime runc -mode live
		run live-runc-2 -runtime runc -mode live
		: > results/live-nondeterminism.txt
		compare results/live-nondeterminism.txt "$R/live-runc-1/episodes.jsonl" "$R/live-runc-2/episodes.jsonl"
		;;
	density)
		# All N at once on crun, overcommitting the scheduler's memory and CPU reservations (memory.max and cpu.max
		# are caps, not reservations). runc is left out: its runtime processes (about 26 MiB each, results/shim/),
		# outside the sandbox cgroups, ran this 6 GiB VM out of memory at 200 (results/runs/parallel-runc-all/).
		samples=/tmp/envfarm-density.samples
		(while :; do free -m | awk '/^Mem:/ {print $3}'; sleep 1; done) > "$samples" &
		sampler=$!
		run parallel-crun-all -runtime crun -mode replay -slots "$N" -capacity-mem $((N * 64)) -capacity-cpu $((N * 250))
		kill "$sampler"
		sampler=
		{
			echo "\$ while :; do free -m | awk '/^Mem:/ {print \$3}'; sleep 1; done   (VM memory used in MiB, once a second during the run)"
			echo "samples: $(wc -l < "$samples")"
			echo "peak used MiB: $(sort -n "$samples" | tail -1)"
			echo "VM total MiB: $(free -m | awk '/^Mem:/ {print $2}')"
		} > "$R/parallel-crun-all/vm-memory.txt"
		rm -f "$samples"
		compare results/determinism.txt "$record" "$R/parallel-crun-all/episodes.jsonl"
		for s in 4 8 16 32 64 128; do
			run sweep-runc-$s -runtime runc -mode replay -slots "$s" -capacity-mem $((s * 64)) -capacity-cpu $((s * 250))
			compare results/determinism.txt "$record" "$R/sweep-runc-$s/episodes.jsonl"
		done
		;;
	reps)
		# Wall time on a shared host swings with other workloads, so each runtime runs 3 times, round-robin, so that
		# every runtime sees the same stretches of load; the README reports the median. With the default capacity (one
		# CPU per core) the scheduler admits 16 x 250 milli-CPU at a time. Rerunning this step replaces its compares.
		awk '/^\$ .*compare .*\/rep-/ {skip = 1; next} skip {skip = 0; next} {print}' results/determinism.txt > results/determinism.txt.new
		mv results/determinism.txt.new results/determinism.txt
		for i in 1 2 3; do
			for rt in runc crun runsc; do
				run rep-$rt-$i -runtime "$rt" -mode replay
				compare results/determinism.txt "$record" "$R/rep-$rt-$i/episodes.jsonl"
			done
		done
		;;
	probe)
		mkdir -p results/probe
		cp /var/lib/envfarm/snapshots/fixtest/packages.txt results/snapshot-packages.txt
		for rt in runc crun runsc; do
			echo "== probe $rt"
			{
				echo "\$ sudo $B probe -runtime $rt"
				"$B" probe -runtime "$rt"
			} > "results/probe/$rt.txt" 2>&1
		done
		;;
	host)
		# From the host, as uid 10000, reach nothing of envfarm's during a live run; as root, reach it all.
		hack/host-reach.sh
		;;
	forge)
		# Each forge attack as a real episode on every runtime, against today's grader (results/grader-forge.txt).
		hack/grader-forge.sh
		;;
	startup)
		# Cold-start timing: the per-phase spans of a 16-slot and an all-at-once crun replay, as Perfetto traces
		# (ui.perfetto.dev reads them), plus each run's first-line and runtime-start distributions in summary.json.
		mkdir -p results/trace results/startup
		run replay-crun-16 -runtime crun -mode replay -slots 16
		"$B" trace "$R/replay-crun-16/episodes.jsonl" > results/trace/replay-crun-16.json
		run parallel-crun-200 -runtime crun -mode replay -slots "$N" -capacity-mem $((N * 64)) -capacity-cpu $((N * 250))
		"$B" trace "$R/parallel-crun-200/episodes.jsonl" > results/trace/parallel-crun-200.json
		;;
	shim)
		# The runtimes' own processes run outside the sandbox cgroups. Sample their RSS while 16 sandboxes run.
		mkdir -p results/shim
		out=results/shim/runtime-process-rss.txt
		echo "\$ ps -eo rss=,comm=   every 250 ms during: $B run -n 32 -tapes $TAPES -runtime RT -mode replay" > "$out"
		for rt in runc crun runsc; do
			samples=/tmp/envfarm-shim-$rt.samples
			(while :; do ps -eo rss=,comm= | awk -v r="$rt" 'index($2, r) == 1 {s += $1; n++} END {if (n) print n, s}'; sleep 0.25; done) > "$samples" &
			sampler=$!
			if ! "$B" run -n 32 -tapes "$TAPES" -runtime "$rt" -mode replay -out "/tmp/envfarm-shim-$rt" > "/tmp/envfarm-shim-$rt.log" 2>&1; then
				tail -5 "/tmp/envfarm-shim-$rt.log" >&2
				exit 1
			fi
			kill "$sampler"
			sampler=
			sort -n "$samples" | tail -1 |
				awk -v r="$rt" '{printf "%s: %d runtime processes at the busiest sample, %.0f MiB RSS in total, %.1f MiB per process\n", r, $1, $2 / 1024, $2 / 1024 / $1}' >> "$out"
			rm -rf "$samples" "/tmp/envfarm-shim-$rt" "/tmp/envfarm-shim-$rt.log"
		done
		cat "$out"
		;;
	*)
		echo "unknown step $step" >&2
		exit 2
		;;
	esac
done
