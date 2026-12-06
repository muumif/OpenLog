#!/bin/sh
# Prints OpenLog's version (version.Number in internal/version/version.go)
# for the build scripts and the release workflow.
set -eu
cd "$(dirname "$0")/.."
v=$(sed -n 's/^const Number = "\(.*\)"$/\1/p' internal/version/version.go)
[ -n "$v" ] || { echo "version.Number not found in internal/version/version.go" >&2; exit 1; }
echo "$v"
