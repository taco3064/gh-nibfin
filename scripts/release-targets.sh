# shellcheck shell=bash disable=SC2034 # the scripts that source this read it
# The platforms (GOOS/GOARCH) gh nibfin releases an executable for. The release
# build (build-release.sh) and the dead code check (deadcode.sh, which CI runs)
# both read this list, so every release platform is compile-checked in CI.
release_targets=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64)
