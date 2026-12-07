#!/usr/bin/env bash
# Reports Go functions that no production code can reach, and fails if there
# are any.
#
# It runs the deadcode tool pinned in go.mod (go tool deadcode) in its default
# production mode: test files are not loaded, so a function that only tests
# call is reported too. Build tags are the defaults, as with go vet ./....
# It checks every release platform listed in release-targets.sh, because a file
# guarded by a build constraint is only seen on its own target. A compile error
# on any of those platforms fails the run too.
#
# deadcode exits 0 even when it reports findings, so this script fails on any
# output instead of relying on the tool's exit status.
#
# To fix a finding, delete the function, or move a helper that only tests use
# into a _test.go file of the same package.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

# Build the tool once for this machine; GOOS and GOARCH below only choose the
# packages it analyses, not the platform of the tool itself.
deadcode=$(go tool -n deadcode)

source scripts/release-targets.sh
found=0
for target in "${release_targets[@]}"; do
	export GOOS="${target%/*}" GOARCH="${target#*/}"
	# npm packages can ship .go files (for example under
	# dashboard/lint-ts/node_modules, which go.mod's ignore line does not
	# cover), so analyse only this module's own packages.
	pkgs=$(go list ./... | grep -v '/node_modules/')
	# shellcheck disable=SC2086 # one import path per word
	out=$("$deadcode" $pkgs)
	if [[ -n "$out" ]]; then
		printf '== unreachable Go code (%s) ==\n%s\n' "$target" "$out"
		found=1
	fi
done
exit "$found"
