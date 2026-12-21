#!/usr/bin/env bash

# Runs the local test suites: of every module of the workspace but
# conformance, or of those of MODULES (see selected_modules of hack/lib.sh),
# the client's with the race detector, and the tutorials' with mentor verify,
# which checks each lesson's solution passes and generates its stub, and the
# stub fails as a learner starts it, but with SKIP_TUTORIAL_STUBS=1, which
# leaves the stubs alone. With COVERAGE=1, each module's tests
# write cover.out, of every package of the dies they cover, wherever it is.
# hack/conformance.sh runs the conformance suites, and hack/check.sh checks
# the modules are tidy and build on their own.

set -o errexit
set -o nounset
set -o pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
source hack/lib.sh

for dir in $(selected_modules); do
    if [ "$dir" = "./conformance" ]; then
        continue
    fi
    echo "== $dir"
    (
        cd "$dir"
        flags=("${TEST_FLAGS[@]}")
        if [ "$dir" = "./client" ]; then
            flags+=(-race)
        fi
        # shellcheck disable=SC2207
        flags+=($(cover_flags))
        flags+=(-tags="$(build_tags "$dir")")
        # shellcheck disable=SC2046
        go test "${flags[@]}" $(packages "$dir")
        if [ "$dir" = "./tutorials" ]; then
            # shellcheck disable=SC2046
            go run ./mentor verify $(mentor_stub_flags)
        fi
    )
done
