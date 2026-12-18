#!/usr/bin/env bash

# Checks every module of the workspace is tidy on its own, without the
# workspace, and each released module builds on its own, as its published
# go.mod says, which consumers build by. Without the workspace, a module's
# dependencies are of its own go.mod's versions, not the workspace's, so the
# build compiles them all again: an unreleased module, only ever built in the
# workspace, isn't built on its own. Vetting is golangci-lint's (govet), of
# hack/lint.sh.

set -o errexit
set -o nounset
set -o pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
source hack/lib.sh

for dir in $(modules); do
    echo "== $dir"
    (
        cd "$dir"
        GOWORK=off go mod tidy -diff
        if released "$dir"; then
            GOWORK=off go build ./...
        fi
    )
done
