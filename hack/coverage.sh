#!/usr/bin/env bash

# Runs every test suite, the local ones and the conformance ones, with
# coverage of every package of the dies, in any module. A suite's profile
# counts what it covers of every module's packages, not only its own module's.
# With MODULES (see selected_modules of hack/lib.sh), only the suites of those
# modules run, the conformance suites when it names ./conformance: CI runs its
# groups of modules in parallel, each uploading its own coverage, which Codecov
# merges.

set -o errexit
set -o nounset
set -o pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
source hack/lib.sh

find . -name 'cover*.out' -delete
COVERAGE=1 ./hack/test.sh
if selected ./conformance; then
    COVERAGE=1 ./hack/conformance.sh
fi
