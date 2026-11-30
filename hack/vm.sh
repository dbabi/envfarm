#!/bin/sh
# Starts, stops or deletes the envfarm Lima VM (vz, 4 vCPU, 6 GiB) with this checkout mounted at the same path.
#   hack/vm.sh up | stop | delete
set -eu

HERE=$(cd "$(dirname "$0")/.." && pwd)
NAME=envfarm

case ${1:-} in
up)
	# macOS: refuse to start under memory pressure (memory_pressure prints "...free percentage: N%").
	if command -v memory_pressure >/dev/null; then
		free=$(memory_pressure -Q | sed -n 's/.*percentage: \([0-9]*\)%.*/\1/p')
		if [ "${free:-100}" -lt 25 ]; then
			echo "only ${free}% memory free; not starting a 6 GiB VM" >&2
			exit 1
		fi
	fi
	if limactl list -q 2>/dev/null | grep -qx "$NAME"; then
		limactl start "$NAME"
		exit
	fi
	cfg=$(mktemp -t envfarm-vm.XXXXXX)
	trap 'rm -f "$cfg"' EXIT
	sed "s|@ENVFARM_DIR@|$HERE|" "$HERE/hack/envfarm-vm.yaml.in" > "$cfg"
	limactl start --name="$NAME" --tty=false "$cfg"
	;;
stop) limactl stop "$NAME" ;;
delete)
	echo "deleting VM $NAME and its disk" >&2
	limactl delete --force "$NAME"
	;;
*)
	echo "usage: hack/vm.sh up|stop|delete" >&2
	exit 2
	;;
esac
