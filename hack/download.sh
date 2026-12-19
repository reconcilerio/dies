#!/usr/bin/env bash

# Downloads every module any make target needs into the module cache: those
# the workspace builds, by loading each module's packages and their tests,
# and those each module needs on its own, without the workspace, whose
# versions differ, as hack/check.sh tidies each module and builds the
# released ones, by tidying it, as -diff, which downloads the modules of its
# dependencies' tests too. Neither writes anything, where go mod download
# would add to go.work.sum, and go mod download all to go.sum. CI saves the
# cache it fills, which every job restores.

set -o errexit
set -o nounset
set -o pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
source hack/lib.sh

for dir in $(modules); do
    echo "== $dir"
    (
        cd "$dir"
        go list -deps -test ./... >/dev/null
        GOWORK=off go mod tidy -diff >/dev/null
    )
done
