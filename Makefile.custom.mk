##@ Development

BINARY := workspace-manager

.PHONY: build-linux-amd64
build-linux-amd64: ## Build the linux/amd64 binary the Dockerfile expects; version and commit come from the Go build info (the tag at HEAD, else dev).
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o $(BINARY)-linux-amd64 .

.PHONY: docker-build
docker-build: build-linux-amd64 ## Build a local dev image (TAG=workspace-manager:dev).
	docker build --build-arg TARGETOS=linux --build-arg TARGETARCH=amd64 -t $(or $(TAG),workspace-manager:dev) .

.PHONY: tools-doc
tools-doc: ## Regenerate docs/tools.md from the registered tools (the test TestToolsDocIsCurrent keeps it current).
	TOOLS_DOC_UPDATE=1 go test -count=1 -run TestToolsDocIsCurrent ./internal/api

##@ Lint

# One golangci-lint for CI and every local run. The version is read from the
# pre-commit workflow's install step (the one CI runs, which Renovate bumps), so
# there is no second pin to drift. The release binary lands in .bin/, which
# leads PATH for every recipe: `make lint` and the pre-commit golangci-lint hook
# (`make pre-commit`) then run the same binary CI does.
GOLANGCI_LINT_WORKFLOW := .github/workflows/zz_generated.pre-commit.yaml
GOLANGCI_LINT_VERSION := $(shell sed -n '/binary: golangci-lint/{n;s/.*version: "\([^"]*\)".*/\1/p;}' $(GOLANGCI_LINT_WORKFLOW))
LOCAL_BIN := $(CURDIR)/.bin
GOLANGCI_LINT_BIN := $(LOCAL_BIN)/golangci-lint-$(GOLANGCI_LINT_VERSION)
export PATH := $(LOCAL_BIN):$(PATH)

$(GOLANGCI_LINT_BIN):
	@test -n "$(GOLANGCI_LINT_VERSION)" || { echo "no golangci-lint version in $(GOLANGCI_LINT_WORKFLOW)" >&2; exit 1; }
	@mkdir -p $(LOCAL_BIN)
	@tmp=$$(mktemp -d) && os=$$(uname -s | tr A-Z a-z) && arch=$$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/') \
	  && curl -fsSL https://github.com/golangci/golangci-lint/releases/download/v$(GOLANGCI_LINT_VERSION)/golangci-lint-$(GOLANGCI_LINT_VERSION)-$$os-$$arch.tar.gz | tar -xz -C $$tmp \
	  && mv $$tmp/golangci-lint-$(GOLANGCI_LINT_VERSION)-$$os-$$arch/golangci-lint $@ && rm -rf $$tmp
	@ln -sf $(notdir $@) $(LOCAL_BIN)/golangci-lint

.PHONY: golangci-lint
golangci-lint: $(GOLANGCI_LINT_BIN) ## Install the golangci-lint version CI runs into .bin/.

# The generated lint target runs the pinned binary through PATH.
lint: golangci-lint

.PHONY: pre-commit
pre-commit: golangci-lint ## Run every pre-commit hook on all files, with the CI golangci-lint version.
	pre-commit run --all-files

##@ Helm

HELM_UNITTEST_VERSION := 1.0.3

.PHONY: helm-test
helm-test: helm-lint helm-unittest ## Run every chart check (what the chart-test CI job runs).

.PHONY: helm-lint
helm-lint: helm-dependencies ## Lint the chart.
	helm lint helm/workspace-manager

.PHONY: helm-unittest
helm-unittest: helm-dependencies helm-plugin-unittest ## Run the helm-unittest suites in helm/workspace-manager/tests/.
	helm unittest helm/workspace-manager

.PHONY: helm-dependencies
helm-dependencies:
	helm dependency build --skip-refresh helm/workspace-manager

.PHONY: helm-plugin-unittest
helm-plugin-unittest:
	@helm plugin list | grep -q '^unittest' || helm plugin install https://github.com/helm-unittest/helm-unittest --version $(HELM_UNITTEST_VERSION)

##@ Testing

ENVTEST_K8S_VERSION := 1.37.0
SETUP_ENVTEST := go run sigs.k8s.io/controller-runtime/tools/setup-envtest@release-0.25

.PHONY: test-envtest
test-envtest: ## Run the tests that need a real API server (build tag envtest) against envtest's kube-apiserver and etcd.
	KUBEBUILDER_ASSETS="$$($(SETUP_ENVTEST) use $(ENVTEST_K8S_VERSION) -p path)" go test -race -count=1 -tags envtest ./...

.PHONY: envtest-assets
envtest-assets: ## Download envtest's kube-apiserver and etcd and print their directory, for KUBEBUILDER_ASSETS.
	@$(SETUP_ENVTEST) use $(ENVTEST_K8S_VERSION) -p path

##@ API

CONTROLLER_GEN := go run sigs.k8s.io/controller-tools/cmd/controller-gen@v0.22.0
GOIMPORTS := go run golang.org/x/tools/cmd/goimports@v0.51.0
CRD_DIR := helm/workspace-manager/files/crds

.PHONY: generate
generate: ## Generate the API's deepcopy functions and the CRD the chart ships from api/.
	$(CONTROLLER_GEN) object paths=./api/...
	$(GOIMPORTS) -w -local github.com/giantswarm/workspace-manager api
	$(CONTROLLER_GEN) crd paths=./api/... output:crd:artifacts:config=$(CRD_DIR)

.PHONY: verify-generate
verify-generate: generate ## Fail when the generated API files differ from api/.
	git diff --exit-code -- api $(CRD_DIR)

# Commit of giantswarm/kagent-upstream (tag v1.9.0) the kagent.api.v1alpha1
# protos under hack/kagent-proto/ are copied from. Bump it, run `make
# generate-kagent`, and commit hack/kagent-proto/ and internal/kagent/gen/
# together.
KAGENT_PROTO_REPO ?= https://github.com/giantswarm/kagent-upstream.git
KAGENT_PROTO_COMMIT ?= cee0d80d8c82013e2535caf9927182fa976419fa
KAGENT_PROTO_FILES := common runtime sessions

.PHONY: generate-kagent
generate-kagent: ## Refresh the kagent protos from KAGENT_PROTO_COMMIT and regenerate internal/kagent/gen.
	@tmp=$$(mktemp -d) && git clone -q --filter=blob:none --no-checkout $(KAGENT_PROTO_REPO) $$tmp \
	  && git -C $$tmp checkout -q $(KAGENT_PROTO_COMMIT) -- proto/kagent/api/v1alpha1 proto/buf.lock \
	  && for f in $(KAGENT_PROTO_FILES); do cp $$tmp/proto/kagent/api/v1alpha1/$$f.proto hack/kagent-proto/kagent/api/v1alpha1/; done \
	  && grep -A2 'bufbuild/protovalidate' $$tmp/proto/buf.lock | sed '1i # Generated by buf. DO NOT EDIT.\nversion: v2\ndeps:' > hack/kagent-proto/buf.lock \
	  && rm -rf $$tmp
	cd hack/kagent-proto && PATH="$$(go env GOPATH)/bin:$$PATH" buf generate
	# The repository formats every Go file with goimports; protoc-gen-go groups
	# imports differently, so the generated files are formatted once here.
	$(GOIMPORTS) -local github.com/giantswarm/workspace-manager -w internal/kagent/gen
	sed -i 's/^KAGENT_PROTO_COMMIT: .*/KAGENT_PROTO_COMMIT: $(KAGENT_PROTO_COMMIT)/' hack/kagent-proto/README.md
