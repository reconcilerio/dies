#!/usr/bin/env bash

# Verifies the released modules' versions are in sync: every module of the
# workspace that requires a released module requires the same version of it,
# v2.<minor>.<patch>, whose minor is the Kubernetes minor the generated dies
# are of, and not older than the latest release; that released modules
# require no unreleased module; and that the released modules replace those
# they require with the ones beside them, so that they're built together.
# See RELEASING.md.

set -o errexit
set -o nounset
set -o pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
source hack/lib.sh

failed=0
fail() {
    echo "verify-versions: $*" >&2
    failed=1
}

# each requirement of a released module, as "<version> <module> requires <path>"
requirements=()
for dir in $(modules); do
    for path in "${RELEASED_PATHS[@]}"; do
        v=$(required "$dir" "$path")
        [ -n "$v" ] && requirements+=("$v $dir requires $path")
    done
done
if [ ${#requirements[@]} = 0 ]; then
    fail "no module requires a released module"
    exit 1
fi
versions=$(printf '%s\n' "${requirements[@]}" | cut -d' ' -f1 | sort -u)
if [ "$(echo "$versions" | wc -l)" != 1 ]; then
    common=$(printf '%s\n' "${requirements[@]}" | cut -d' ' -f1 | sort | uniq -c | sort -rn | head -n 1 | awk '{print $2}')
    fail "the requirements of the released modules differ: most are of $common, but"
    printf '%s\n' "${requirements[@]}" | grep -v "^$common " | sed 's/^\(\S*\) \(.*\)$/  \2 \1/' >&2
fi
# the latest of them, for the checks below
version=$(echo "$versions" | sort -V | tail -n 1)

minor=$(k8s_minor)
if [[ ! "$version" =~ ^v2\.([0-9]+)\.([0-9]+)$ ]]; then
    fail "version $version isn't v2.<minor>.<patch>"
elif [ "${BASH_REMATCH[1]}" != "$minor" ]; then
    fail "version $version is of Kubernetes minor ${BASH_REMATCH[1]}, but the dies are of k8s.io/api v0.$minor"
fi

latest=$(git tag -l 'v2.*' | sort -V | tail -n 1)
if [ -n "$latest" ] && [ "$(printf '%s\n%s\n' "$latest" "$version" | sort -V | head -n 1)" != "$latest" ]; then
    fail "version $version is older than the latest release, $latest"
fi

for i in "${!RELEASED_DIRS[@]}"; do
    dir=${RELEASED_DIRS[$i]}
    for unreleased in reconciler.io/dies/examples reconciler.io/dies/tests reconciler.io/dies/conformance reconciler.io/dies/tutorials; do
        if [ -n "$(required "$dir" "$unreleased")" ]; then
            fail "released module ${RELEASED_PATHS[$i]} requires the unreleased $unreleased"
        fi
    done
    for path in "${RELEASED_PATHS[@]}"; do
        if [ -n "$(required "$dir" "$path")" ] && ! replaces "$dir" "$path"; then
            fail "released module ${RELEASED_PATHS[$i]} requires $path without replacing it with the one beside it"
        fi
    done
done

[ "$failed" = 0 ] && echo "verify-versions: in sync at $version"
exit "$failed"
