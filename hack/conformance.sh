#!/usr/bin/env bash

# Runs the conformance suites, of the conformance module: against a control
# plane each runs in Docker (apiserver, client, crmanager), which are skipped
# without Docker, unless CI is set; and against a cluster (cluster), which
# runs only when DIES_CLUSTER_CONTEXT names its kubeconfig context, as
# hack/conformance-cluster.sh does for a kind cluster. With COVERAGE=1, they
# write conformance/cover.out. Arguments are passed to go test.

set -o errexit
set -o nounset
set -o pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
source hack/lib.sh

cd conformance
# shellcheck disable=SC2046
go test "${TEST_FLAGS[@]}" $(cover_flags) ./... "$@"
