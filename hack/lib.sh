# Shared by the hack scripts, which source it from the repository's root.

# The released modules, by their directory, each tagged at the same version:
# the core at vX, the others at <dir>/vX.
RELEASED_DIRS=(. apis client)
RELEASED_PATHS=(reconciler.io/dies/v2 reconciler.io/dies/apis/v2 reconciler.io/dies/client/v2)

# modules lists the directories of the workspace's modules, as go.work uses
# them, released or not.
modules() {
    go work edit -json | sed -n 's/^[[:space:]]*"DiskPath": "\(.*\)",\{0,1\}$/\1/p'
}

# selected_modules lists the modules of MODULES, by their directories, as
# go.work uses them ("." and "./apis"), separated by spaces, or every module
# when MODULES is empty. CI tests its groups of modules in parallel by it.
selected_modules() {
    if [ -n "${MODULES:-}" ]; then
        local m
        for m in ${MODULES}; do
            m=${m#./}
            m=${m%/}
            if [ "${m:-.}" = "." ]; then echo "."; else echo "./$m"; fi
        done
    else
        modules
    fi
}

# selected reports whether a module, by its directory as go.work uses it, is
# of selected_modules.
selected() {
    local m
    for m in $(selected_modules); do
        if [ "$m" = "$1" ]; then
            return 0
        fi
    done
    return 1
}

# tag_prefix returns the prefix of a released module's tags, by its
# directory: none for the core.
tag_prefix() {
    if [ "$1" = "." ]; then echo ""; else echo "$1/"; fi
}

# k8s_minor returns the minor of the Kubernetes API the generated dies are of,
# as apis/go.mod requires k8s.io/api: 38 of v0.38.0.
k8s_minor() {
    (cd apis && go mod edit -json) | sed -n '/"Path": "k8s.io\/api"/{n;s/.*"v0\.\([0-9]*\)\..*/\1/p;}'
}

# required returns the version a module, by its directory, requires of
# another, by its path, or nothing.
required() {
    (cd "$1" && go mod edit -json) | tr -d ' \n\t' | grep -o "{\"Path\":\"$2\",\"Version\":\"[^\"]*\"" | sed 's/.*"Version":"\(.*\)"/\1/' || true
}

# replaces reports whether a module, by its directory, replaces another, by
# its path.
replaces() {
    (cd "$1" && go mod edit -json) | tr -d ' \n\t' | grep -q "\"Old\":{\"Path\":\"$2\"}"
}

# cover_flags are the flags of go test that write a coverage profile,
# cover.out, of every package of the dies, in any module of the workspace,
# when COVERAGE=1; atomic, so that profiles merge by adding their counts.
cover_flags() {
    if [ "${COVERAGE:-}" = 1 ]; then
        echo "-covermode=atomic -coverpkg=reconciler.io/dies/... -coverprofile=${1:-cover.out}"
    fi
}

# released reports whether a module, by its directory, is released.
released() {
    local dir=${1#./}
    for r in "${RELEASED_DIRS[@]}"; do
        if [ "${dir:-.}" = "$r" ]; then
            return 0
        fi
    done
    return 1
}

# packages lists the packages of a module, by its directory, that build and
# pass: every package, but of the tutorials, the lessons' solutions rather
# than the lessons, whose stubs fail until a learner does them, as mentor
# verify checks they do, unless SKIP_TUTORIAL_STUBS=1. It runs within the
# module's directory.
packages() {
    if [ "$1" != "./tutorials" ]; then
        echo "./..."
        return
    fi
    local p
    for p in mentor internal course; do
        if [ -d "$p" ]; then
            echo "./$p/..."
        fi
    done
    echo "./lessons/.../solution/..."
}

# build_tags returns the build tags a module, by its directory, is tested
# and linted with: the tutorials' solutions' tests build only with the
# solution tag, so that a learner's go test ./... of a lesson doesn't run
# them.
build_tags() {
    if [ "$1" = "./tutorials" ]; then
        echo "solution"
    fi
}

# mentor_stub_flags are the flags of mentor sync and mentor verify that leave
# the lessons' stubs alone, when SKIP_TUTORIAL_STUBS=1: a learner's fork has
# their work in them, and CI tests only the solutions. Without it, mentor sync
# generates each stub from its solution, and mentor verify tests it.
mentor_stub_flags() {
    if [ "${SKIP_TUTORIAL_STUBS:-}" = 1 ]; then
        echo "--skip-stubs"
    fi
}

# TEST_FLAGS are the flags of every go test the scripts run: test binaries are
# linked without DWARF, which only a debugger reads, as linking the larger
# ones, of the client's tests, is most of the time they take to build.
TEST_FLAGS=(-ldflags=-w)
