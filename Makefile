# Common build and maintenance tasks, for every module of the workspace:
# the released modules (the core, apis and client) and the unreleased ones
# beside them (examples, tests, conformance and tutorials). Each target runs
# a script of hack/, which CI runs through these targets too. test and
# coverage run every module's suites, or only those of MODULES, by their
# directories as go.work uses them: make coverage MODULES="./apis ./client".
# lint lints the released modules, or those of MODULES.

.DEFAULT_GOAL := help

# diegen's release binaries, by GOOS/GOARCH
DIST_PLATFORMS := linux/amd64 linux/arm64 darwin/arm64 windows/amd64 windows/arm64

.PHONY: help
help: ## Lists the targets
	@awk 'BEGIN { FS = ":.*## " } /^[a-z-]+:.*## / { printf "  %-20s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

.PHONY: test
test: check ## Runs the local test suites of every module, after checking each is tidy and builds on its own
	./hack/test.sh

.PHONY: check
check: ## Checks every module is tidy, and each released module builds, on its own, without the workspace
	./hack/check.sh

.PHONY: download
download: ## Downloads every module the workspace, and each of its modules on its own, needs
	./hack/download.sh

.PHONY: conformance
conformance: ## Runs the conformance suites against a control plane in Docker (and a cluster, with DIES_CLUSTER_CONTEXT)
	./hack/conformance.sh

.PHONY: conformance-cluster
conformance-cluster: ## Runs the cluster conformance suite against a kind cluster it makes, with an aggregated API
	./hack/conformance-cluster.sh

.PHONY: generate
generate: ## Regenerates the dies, and tidies every module
	./hack/update-codegen.sh

.PHONY: coverage
coverage: ## Runs every test suite, with coverage of every reconciler.io/dies package
	./hack/coverage.sh

.PHONY: lint
lint: ## Lints the released modules with golangci-lint, or those of MODULES
	./hack/lint.sh

.PHONY: verify
verify: ## Verifies generated code and tidy modules are committed, the released modules' versions are in sync, and each builds on its own
	./hack/update-codegen.sh
	git diff --exit-code
	./hack/verify-versions.sh
	./hack/check.sh

.PHONY: release
release: ## Releases the modules at VERSION, v2.<Kubernetes minor>.<patch>: one commit, three tags (DRY_RUN=1 to print)
	@test -n "$(VERSION)" || { echo "make release VERSION=v2.<minor>.<patch>"; exit 2; }
	./hack/release.sh $(if $(DRY_RUN),--dry-run) $(VERSION)

.PHONY: dist
dist: ## Builds diegen's release binaries into dist/
	@mkdir -p dist
	@for p in $(DIST_PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=$$([ $$os = windows ] && echo .exe); \
		echo "dist/diegen-$$os-$$arch$$ext"; \
		GOOS=$$os GOARCH=$$arch go build -o dist/diegen-$$os-$$arch$$ext ./diegen || exit 1; \
	done

.PHONY: clean
clean: ## Removes the coverage profiles and dist/
	find . -name 'cover.out' -delete
	rm -rf -- dist
