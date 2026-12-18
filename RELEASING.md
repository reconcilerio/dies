# Releasing dies

Dies are three modules, released together at one version:

| Module | Directory | Tag |
|---|---|---|
| `reconciler.io/dies/v2` | `.` | `v2.X.Y` |
| `reconciler.io/dies/apis/v2` | `apis/` | `apis/v2.X.Y` |
| `reconciler.io/dies/client/v2` | `client/` | `client/v2.X.Y` |

`examples/`, `tests/`, `conformance/`, `tutorials/` and the modules within `examples/` are not released.

## Versions

A version is `v2.<Kubernetes minor>.<patch>`. `v2.38.x` is of Kubernetes 1.38: `k8s.io/api`, client-go and apimachinery `v0.38.x`.

- A patch has the dies' own fixes and features.
- A minor is a new Kubernetes minor, with whatever its APIs changed.
- A breaking change of the dies' own API is a new major version, `v3`, with new module paths.

## How the versions stay in sync

Each module that requires a released module requires it at the version being released, and replaces it with the directory beside it:

```
require reconciler.io/dies/v2 v2.38.0
replace reconciler.io/dies/v2 => ../
```

Consumers ignore `replace`, so they get the matching version. Within the repository, the module beside it is built, so the repository builds, tidies and tests before the version's tags exist. A release is then one commit, with all three tags on it.

`go.work` is only for development: one `go test` across modules, and editors. Consumers resolve versions from each published `go.mod` only, and `go mod tidy` and `GOWORK=off` ignore `go.work`. `hack/check.sh`, which `make test` and `make verify` run, checks each module is tidy without it, and builds each released module without it, so a published `go.mod` can't depend on the workspace.

`hack/verify-versions.sh`, which CI runs through `make verify`, checks that:

- every requirement of a released module, in every module, is of the same version;
- the version is `v2.<minor>.<patch>`, with minor the Kubernetes minor of `apis/go.mod`'s `k8s.io/api`;
- the version is no older than the latest release;
- the released modules require no unreleased module, and replace the released modules they require.

## Making a release

From a clean checkout of the commit to release:

```sh
make release VERSION=v2.38.1 DRY_RUN=1   # prints what it would do
make release VERSION=v2.38.1
git push origin HEAD v2.38.1 apis/v2.38.1 client/v2.38.1
```

`hack/release.sh`:

1. Refuses a version whose minor isn't `k8s.io/api`'s, a tag that exists, or a dirty working tree.
2. Requires the version of every released module, in every module that requires one.
3. Tidies each module on its own.
4. Runs `hack/verify-versions.sh`.
5. Commits, and tags `vX`, `apis/vX` and `client/vX` on the commit.

Push the tags together, so that no module's version is published without the others.

The `v2.X.Y` tag also triggers the Publish workflow, which drafts a GitHub release with diegen's binaries.

The release's version can be set earlier instead: for example, in the pull request that opens the release, by the same `go mod edit -require` edits. Then the release commit changes no `go.mod`, and only the tags are added.

## A new Kubernetes minor

On `main`:

1. Bump `k8s.io/*` in every module, and controller-runtime in `examples/clients` and `conformance`, to the new minor.
2. Regenerate (`make generate`), and adapt `client` to the new client-go.
3. Run `make lint`, `make test` and `make conformance`.
4. Release `v2.<new minor>.0`.

## Deferred: branches

No branches are maintained yet. When they are:

- **v1**: when v2 merges into `main`, v1 continues on `release-v0`, cut from `main`'s last v1 commit. Its tags, `v0.20.N` and `diegen/v0.20.N`, are made from that branch.
- **Older Kubernetes minors**: each maintained minor other than the newest has a `release-v2.<minor>` branch, with `k8s.io/*` and controller-runtime at that minor, and `apis` generated from its `k8s.io/api`.
  - The support window follows upstream's maintained minors.
  - Before `main` moves to a new minor, cut `release-v2.<current minor>` from it.
  - A fix or feature lands on `main` first. It's backported by cherry-picking the hand-written commits, then regenerating on the branch, as the generated code differs between minors.
  - Each branch releases its own patches with `hack/release.sh`, which checks the version's minor against the branch's `k8s.io/api`.
  - Patch numbers aren't aligned across branches.
- **Proving a branch can be made**: on a scratch `release-v2.<minor - 1>`, pin `k8s.io/*` to that minor, regenerate, and run the tests and conformance against that minor's kube-apiserver. Any client-go change `client` needs for that minor shows up here.
