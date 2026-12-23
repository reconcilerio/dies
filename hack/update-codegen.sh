#!/usr/bin/env bash

# Generates the dies and the tutorials' stubs, and tidies every module, as
# CI checks they are; then hack/verify-versions.sh, hack/lint.sh and
# hack/test.sh check them. With SKIP_TUTORIAL_STUBS=1, the lessons' stubs,
# which a learner's fork has their work in, are left as they are.

set -o errexit
set -o nounset
set -o pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
source hack/lib.sh

# the die API's handle types, which every die uses
go generate ./die/fields
(cd apis && go generate ./...)
(cd examples && go generate ./...)
# the course's dies and each lesson's solution's, then each lesson's tests,
# copied to its solution, which tests them, and its stub, generated from its
# solution
# shellcheck disable=SC2046
(cd tutorials && go generate . && go run ./mentor sync $(mentor_stub_flags))
# each module tidied on its own, of its own requirements: go work sync would
# raise the released modules' to those of the unreleased ones, such as the
# examples' controller-runtime's
for dir in $(modules); do
    (cd "$dir" && GOWORK=off go mod tidy)
done
