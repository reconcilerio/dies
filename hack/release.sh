#!/usr/bin/env bash

# Releases the modules at a version, v2.<minor>.<patch>, where minor is the
# Kubernetes minor the generated dies are of: one commit, which requires the
# version of the released modules wherever they're required, and a tag of
# each released module on it, vX, apis/vX and client/vX, for pushing
# together. With --dry-run, it prints what it would do. See RELEASING.md.
#
#   hack/release.sh [--dry-run] v2.38.0

set -o errexit
set -o nounset
set -o pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
source hack/lib.sh

dry=false
if [ "${1:-}" = "--dry-run" ]; then
    dry=true
    shift
fi
if [ $# != 1 ]; then
    echo "usage: hack/release.sh [--dry-run] v2.<minor>.<patch>" >&2
    exit 2
fi
version=$1

run() {
    if $dry; then
        echo "+ $*"
    else
        "$@"
    fi
}

minor=$(k8s_minor)
if [[ ! "$version" =~ ^v2\.([0-9]+)\.([0-9]+)$ ]]; then
    echo "release: $version isn't v2.<minor>.<patch>" >&2
    exit 1
fi
if [ "${BASH_REMATCH[1]}" != "$minor" ]; then
    echo "release: $version is of Kubernetes minor ${BASH_REMATCH[1]}, but the dies are of k8s.io/api v0.$minor" >&2
    exit 1
fi
if ! $dry && [ -n "$(git status --porcelain)" ]; then
    echo "release: the working tree has changes" >&2
    exit 1
fi
for dir in "${RELEASED_DIRS[@]}"; do
    tag="$(tag_prefix "$dir")$version"
    if git rev-parse -q --verify "refs/tags/$tag" > /dev/null; then
        echo "release: $tag exists" >&2
        exit 1
    fi
done

for dir in $(modules); do
    for path in "${RELEASED_PATHS[@]}"; do
        if [ -n "$(required "$dir" "$path")" ]; then
            run go -C "$dir" mod edit -require="$path@$version"
        fi
    done
done
for dir in $(modules); do
    run env -C "$dir" GOWORK=off go mod tidy
done
run ./hack/verify-versions.sh
run git commit -am "Release $version"
tags=()
for dir in "${RELEASED_DIRS[@]}"; do
    tag="$(tag_prefix "$dir")$version"
    tags+=("$tag")
    run git tag -a "$tag" -m "Release $version"
done
echo "push the release, its tags together: git push origin HEAD ${tags[*]}"
