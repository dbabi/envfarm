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
		# A VM keeps the mounts it was created with. Refuse one that still has the checkout writable.
		mounts=$(limactl list "$NAME" --format '{{range .Config.Mounts}}{{.Location}}:{{.Writable}} {{end}}')
		case " $mounts " in
		*" $HERE:false "*) ;;
		*)
			echo "VM $NAME mounts $HERE writable (mounts: $mounts). Fix it, with the VM stopped:" >&2
			echo "  limactl edit $NAME --mount-only '$HERE,$HERE/results:w,$HERE/tasks/fixtest/tapes:w'" >&2
			exit 1
			;;
		esac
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
