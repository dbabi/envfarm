#!/bin/sh
# results/host/reach.txt: during a live run, a host process running as a sandbox's uid (10000) must reach none of
# envfarm's directories, sockets or another sandbox's files; as root (the control) each read or connect succeeds.
#   limactl shell envfarm -- sudo hack/host-reach.sh        (or: sudo hack/bench.sh host)
# Needs bin/envfarm-linux-arm64 (make build) and the fixtest snapshot (hack/build-snapshot.sh).
set -eu
HERE=$(cd "$(dirname "$0")/.." && pwd)
cd "$HERE"
B=${ENVFARM_BIN:-./bin/envfarm-linux-arm64}
BASE=/var/lib/envfarm
SNAP=$BASE/snapshots/fixtest/rootfs
OUT=results/host
mkdir -p "$OUT"
: > "$OUT/reach.txt"
bad=0

# A live run with model latency keeps ~16 sandboxes and their tape sockets alive long enough to probe from the host.
"$B" run -runtime crun -mode live -n 16 -slots 16 -model-latency 3s -out /tmp/host-reach-run > /tmp/host-reach-run.log 2>&1 &
runpid=$!
trap 'kill "$runpid" 2>/dev/null || :; wait "$runpid" 2>/dev/null || :' EXIT

# Wait for the run to bring up sockets and sandboxes.
sock=
for _ in $(seq 1 60); do
	for f in /run/envfarm/s/*/model.sock; do
		[ -e "$f" ] && sock=$f && break
	done
	[ -n "$sock" ] && break
	sleep 0.25
done
[ -n "$sock" ] || { echo "no episode socket appeared; run log:" >&2; tail -5 /tmp/host-reach-run.log >&2; exit 1; }
# Root enumerates the live sandbox and its cgroup (both are 0700 root-owned; root ignores the mode).
sandbox=''
cg=''
for d in "$BASE"/sandboxes/*/; do [ -d "$d" ] && sandbox=$d && break; done
for d in /sys/fs/cgroup/envfarm/*/; do [ -d "$d" ] && cg=$d && break; done
[ -n "$sandbox" ] && [ -n "$cg" ] || { echo "live run brought up no sandbox or cgroup to probe" >&2; exit 1; }

# refused DESC OP PATH: OP (read|connect) must fail as uid 10000 and succeed as root.
refused() {
	desc=$1 op=$2 path=$3
	u_out=$(setpriv --reuid 10000 --regid 10000 --clear-groups "$B" reach "$op" "$path" 2>&1) && u_rc=0 || u_rc=$?
	r_out=$("$B" reach "$op" "$path" 2>&1) && r_rc=0 || r_rc=$?
	{
		echo "== $desc"
		echo "\$ setpriv --reuid 10000 --regid 10000 --clear-groups $B reach $op $path"
		echo "  rc=$u_rc${u_out:+  $u_out}"
		echo "\$ $B reach $op $path   # control, root"
		echo "  rc=$r_rc${r_out:+  $r_out}"
	} >> "$OUT/reach.txt"
	[ "$u_rc" -ne 0 ] || { echo "LEAK: uid 10000 reached $path" >&2; bad=1; }
	[ "$r_rc" -eq 0 ] || { echo "control failed: root could not reach $path" >&2; bad=1; }
}

{
	echo "During a live run of 16 crun episodes, a host process as uid 10000 tries each target; root is the control."
	echo "PASS means uid 10000 was refused (rc!=0) and root succeeded (rc=0)."
	echo
} >> "$OUT/reach.txt"

refused "snapshot rootfs"              read    "$SNAP/etc/os-release"
refused "another sandbox's upper layer" read   "${sandbox}layer/upper"
refused "runtime state"                read    "$BASE/state/crun"
refused "sandbox cgroup file"          read    "${cg}memory.current"
# Every live episode socket.
n=0
for s in /run/envfarm/s/*/model.sock; do
	[ -e "$s" ] || continue
	refused "episode socket" connect "$s"
	n=$((n + 1))
done
echo "probed $n live episode sockets" >> "$OUT/reach.txt"

if [ "$bad" -eq 0 ]; then
	echo "RESULT: every target refused uid 10000 and allowed root" >> "$OUT/reach.txt"
	echo "reach probe passed"
else
	echo "RESULT: FAILED, see LEAK/control lines above" >> "$OUT/reach.txt"
	exit 1
fi
