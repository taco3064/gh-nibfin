#!/usr/bin/env bash
# Builds the gh nibfin release executables: the Dashboard front end first, then
# one executable per platform in release-targets.sh, with the version and the
# Nibfin image digest fixed at build time. It only builds files; it creates no
# tag and publishes no Release (nibfin-e2e's release flow does, from the files
# here).
#
# Usage: scripts/build-release.sh <version> <image digest> <out dir>
#   version       vX.Y.Z
#   image digest  sha256:<64 lowercase hex>, the image the full e2e run verified
#   out dir       absent or empty; it receives only the built executables
#
# The executables are named gh-nibfin_<version>_<os>-<arch>[.exe]; gh picks a
# precompiled asset whose name ends in <os>-<arch>[.exe].
set -euo pipefail

usage() {
	echo "usage: scripts/build-release.sh <version vX.Y.Z> <image digest sha256:<64 hex>> <out dir>" >&2
	exit 2
}

[ "$#" -eq 3 ] || usage
version=$1
digest=$2
out=$3
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "bad version: $version" >&2; usage; }
[[ $digest =~ ^sha256:[0-9a-f]{64}$ ]] || { echo "bad image digest: $digest" >&2; usage; }
if [ -e "$out" ] && { [ ! -d "$out" ] || [ -n "$(ls -A "$out")" ]; }; then
	echo "out dir $out exists and is not empty" >&2
	exit 2
fi

cd "$(dirname "${BASH_SOURCE[0]}")/.."
case $out in /*) ;; *) out=$OLDPWD/$out ;; esac
source scripts/release-targets.sh

(cd dashboard && npm ci && npm run build)

mkdir -p "$out"
module=github.com/taco3064/gh-nibfin
ldflags="-s -w -X $module/internal/cmd.version=$version -X $module/internal/image.pinnedDigest=$digest"
for target in "${release_targets[@]}"; do
	goos=${target%/*}
	goarch=${target#*/}
	ext=
	[ "$goos" = windows ] && ext=.exe
	file="$out/gh-nibfin_${version}_${goos}-${goarch}${ext}"
	CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build -trimpath -ldflags "$ldflags" -o "$file" .
	echo "$file"
done
