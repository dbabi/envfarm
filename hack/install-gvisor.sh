#!/bin/sh
# Installs gVisor release 20261123.2, checked against the sha512 pinned here for its arch: unpacks the release to
# PREFIX/lib/gvisor and links runsc into PREFIX/bin. CI's runtimes job runs it, and so does the README's VM setup.
# Run as root: sudo hack/install-gvisor.sh
# PREFIX defaults to /usr/local, and ARCH (aarch64 or x86_64) to `uname -m`. To download and check a release without
# root, on the Mac too: PREFIX=/tmp/envfarm-gvisor ARCH=x86_64 hack/install-gvisor.sh
# To move to another release, set VERSION and copy each arch's sum from the gvisor.tar.bz2.sha512 next to its tarball.
set -eu

VERSION=20261123.2
ARCH=${ARCH:-$(uname -m)}
case $ARCH in
aarch64) SHA512=d2dc0e7456f80d47e52fdc6f84b820fb50f3c44c137e9e48b37ed692680b6dddc3335e8cbf65b5bc5851aa75e9da410b7b1cd21a5be402714456a23d070bd757 ;;
x86_64) SHA512=bd0c27a0ad9489d5df82bce740512311db01755e2bc5be66564bbdf8febddf8eec46881a1d02fc79f7b2d167b6a320dc7596259df4d20f2e8dcf36db2273e967 ;;
*)
	echo "no pinned gVisor checksum for $ARCH (want aarch64 or x86_64)" >&2
	exit 1
	;;
esac
PREFIX=${PREFIX:-/usr/local}
DIR=$PREFIX/lib/gvisor

tmp=$(mktemp -d "${TMPDIR:-/tmp}/envfarm-gvisor.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
curl -fsSL --retry 3 --retry-all-errors -o "$tmp/gvisor.tar.bz2" \
	"https://storage.googleapis.com/gvisor/releases/release/$VERSION/$ARCH/gvisor.tar.bz2"
# Check before unpacking, so a bad download leaves the installed release as it was.
echo "$SHA512  $tmp/gvisor.tar.bz2" | sha512sum -c -

rm -rf "$DIR.new"
mkdir -p "$DIR.new" "$PREFIX/bin"
tar -xjf "$tmp/gvisor.tar.bz2" -C "$DIR.new"
rm -rf "$DIR"
mv "$DIR.new" "$DIR"
# A link, not a copy: runsc uses the helpers in the gvisor-bin/ directory it ships with.
ln -sfn "$DIR/runsc" "$PREFIX/bin/runsc"
echo "runsc release-$VERSION in $DIR, linked from $PREFIX/bin/runsc"
