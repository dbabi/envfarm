#!/bin/sh
# Builds the fixtest snapshot inside the envfarm VM: the Alpine minirootfs (pinned by sha256), python3 from the
# Alpine repository (not pinned; packages.txt records what was installed), an unprivileged "agent" user (uid 10000),
# the task repo in /work/repo and the policy and probe scripts in /opt/envfarm.
# Run as root: sudo hack/build-snapshot.sh [OUT]
set -eu

ALPINE_VERSION=3.23.8
ALPINE_SHA256=3f1bd6811370264cc363bb991ff15ac67621b239ea6e25ff2eb22af3d0641473
ARCH=$(uname -m)
# MIRROR picks the Alpine mirror; the default is kernel.org's.
MIRROR=${MIRROR:-https://mirrors.edge.kernel.org/alpine}
[ "$ARCH" = aarch64 ] || { echo "pinned checksum is for aarch64, not $ARCH" >&2; exit 1; }

HERE=$(cd "$(dirname "$0")/.." && pwd)
OUT=${1:-/var/lib/envfarm/snapshots/fixtest}
CACHE=/var/lib/envfarm/cache
TARBALL=$CACHE/alpine-minirootfs-$ALPINE_VERSION-$ARCH.tar.gz

mkdir -p "$CACHE"
if [ ! -f "$TARBALL" ]; then
	curl -fsSL --retry 3 --retry-all-errors -o "$TARBALL.tmp" "$MIRROR/v${ALPINE_VERSION%.*}/releases/$ARCH/alpine-minirootfs-$ALPINE_VERSION-$ARCH.tar.gz"
	# Check before caching, so a bad download is retried next time instead of failing every later build.
	echo "$ALPINE_SHA256  $TARBALL.tmp" | sha256sum -c - || { rm -f "$TARBALL.tmp"; exit 1; }
	mv "$TARBALL.tmp" "$TARBALL"
fi
echo "$ALPINE_SHA256  $TARBALL" | sha256sum -c -

ROOT=$OUT/rootfs
rm -rf "$OUT.new"
mkdir -p "$OUT.new/rootfs"
tar -xzf "$TARBALL" -C "$OUT.new/rootfs"
cp /etc/resolv.conf "$OUT.new/rootfs/etc/resolv.conf"
printf '%s/v%s/main\n%s/v%s/community\n' "$MIRROR" "${ALPINE_VERSION%.*}" "$MIRROR" "${ALPINE_VERSION%.*}" > "$OUT.new/rootfs/etc/apk/repositories"
# A mirror can fail for a moment; apk then reports the package as missing. Try three times.
tries=0
until chroot "$OUT.new/rootfs" /sbin/apk add --no-cache -q python3; do
	tries=$((tries + 1))
	[ "$tries" -lt 3 ] || exit 1
	sleep 5
done
chroot "$OUT.new/rootfs" /sbin/apk info -v 2>/dev/null | sort > "$OUT.new/packages.txt"
: > "$OUT.new/rootfs/etc/resolv.conf"
echo "agent:x:10000:10000:agent:/work:/sbin/nologin" >> "$OUT.new/rootfs/etc/passwd"
echo "agent:x:10000:" >> "$OUT.new/rootfs/etc/group"

mkdir -p "$OUT.new/rootfs/work/repo" "$OUT.new/rootfs/opt/envfarm"
cp "$HERE"/tasks/fixtest/repo/* "$OUT.new/rootfs/work/repo/"
cp "$HERE/tasks/fixtest/policy/policy.py" "$HERE/tasks/probe/probe.py" "$OUT.new/rootfs/opt/envfarm/"
chown -R 10000:10000 "$OUT.new/rootfs/work"
chmod 0755 "$OUT.new/rootfs/opt/envfarm"
chmod 0644 "$OUT.new/rootfs/opt/envfarm"/*
# apk leaves a cache and timestamps that differ per build; the snapshot digest pins what was built.
rm -rf "$OUT.new/rootfs/var/cache/apk"/* "$OUT.new/rootfs/lib/apk/db/lock"

rm -rf "$OUT"
mv "$OUT.new" "$OUT"
echo "snapshot $ROOT"
du -sh "$ROOT"
