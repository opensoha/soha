.DEFAULT_GOAL := help
# Component commands use the same Root source workspace; distribution checks are explicit.
LOCAL_VERIFY :=
LOCAL_DOCKER_BUILD := docker build
ifneq ($(GITHUB_ACTIONS),true)
ifneq ($(shell command -v opensoha-verify 2>/dev/null)$(OPENSOHA_LOCAL_VERIFY_REQUIRED),)
LOCAL_VERIFY := opensoha-verify run --
LOCAL_DOCKER_BUILD := opensoha-verify build-image --
endif
endif

IMAGE_REPOSITORY ?= ghcr.io/opensoha/soha-cli
COMPONENT_DIR := $(abspath $(dir $(lastword $(MAKEFILE_LIST))))
SOURCE_ROOT := $(abspath $(COMPONENT_DIR)/..)
SOURCE_GOWORK := $(SOURCE_ROOT)/go.work
SOURCE_COMMIT := $(shell git -C "$(SOURCE_ROOT)" rev-parse HEAD)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
VERSION ?=
BUILD_OUTPUT ?= bin/soha
INSTALL_BIN_DIR ?= $(HOME)/.local/bin
LOCAL_PROFILE ?= local
LOCAL_SERVER ?= http://127.0.0.1:8080
SMOKE_FLAGS ?=
IMAGE_METADATA = --build-arg COMMIT=$(SOURCE_COMMIT) --build-arg DATE=$(BUILD_DATE) $(if $(VERSION),--build-arg VERSION=$(VERSION))
IMAGE_TAG ?= local
IMAGE_PLATFORMS ?= linux/amd64,linux/arm64
GOPROXY ?= https://proxy.golang.org,direct
PUSH_LATEST ?= 0
BUILD_LDFLAGS = -X github.com/opensoha/soha/cli/internal/sohacli.commit=$(SOURCE_COMMIT) -X github.com/opensoha/soha/cli/internal/sohacli.date=$(BUILD_DATE) $(if $(VERSION),-X github.com/opensoha/soha/cli/internal/sohacli.version=$(VERSION))

IMAGE_BUILD_TAGS = -t $(IMAGE_REPOSITORY):$(IMAGE_TAG)
ifeq ($(PUSH_LATEST),1)
IMAGE_BUILD_TAGS += -t $(IMAGE_REPOSITORY):latest
endif

.PHONY: help build install-local smoke-local deploy-image deploy-image-push
.PHONY: test vet test-declared verify-image

test: ## Run isolated Go tests with local capacity checks.
	GOWORK=$(SOURCE_GOWORK) $(LOCAL_VERIFY) go test ./...

vet: ## Run Go vet with local capacity checks.
	GOWORK=$(SOURCE_GOWORK) $(LOCAL_VERIFY) go vet ./...

verify-image: ## Validate the tool image and remove this run's tag.
	opensoha-verify image -- --build-arg GOPROXY=$(GOPROXY) $(IMAGE_METADATA) -f $(COMPONENT_DIR)/Dockerfile $(SOURCE_ROOT)

test-declared: ## Check the declared external SDK separately from Root source mode.
	GOWORK=off $(LOCAL_VERIFY) go test ./...

help:
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make <target>\n\nTargets:\n"} /^[a-zA-Z0-9_.-]+:.*##/ {printf "  %-28s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build the soha CLI binary.
	GOWORK=$(SOURCE_GOWORK) CGO_ENABLED=0 $(LOCAL_VERIFY) go build -trimpath -ldflags="$(BUILD_LDFLAGS)" -o "$(BUILD_OUTPUT)" ./cmd/soha

install-local: test ## Test, build with release metadata, and install local soha CLI.
	@set -eu; \
	cli_version="$(VERSION)"; \
	if [ -z "$$cli_version" ]; then \
		cli_version="$$(git -C "$(SOURCE_ROOT)" describe --match 'cli/v*' --tags --always --dirty | sed 's#^cli/v##')"; \
	fi; \
	tmp_dir="$$(mktemp -d /tmp/opensoha-soha-cli.XXXXXX)"; \
	trap 'rm -rf "$$tmp_dir"' EXIT; \
	GOWORK="$(SOURCE_GOWORK)" CGO_ENABLED=0 $(LOCAL_VERIFY) go build -trimpath \
		-ldflags="-s -w -X github.com/opensoha/soha/cli/internal/sohacli.version=$$cli_version -X github.com/opensoha/soha/cli/internal/sohacli.commit=$(SOURCE_COMMIT) -X github.com/opensoha/soha/cli/internal/sohacli.date=$(BUILD_DATE)" \
		-o "$$tmp_dir/soha" ./cmd/soha; \
	install -d -m 0755 "$(INSTALL_BIN_DIR)"; \
	install -m 0755 "$$tmp_dir/soha" "$(INSTALL_BIN_DIR)/soha"; \
	"$(INSTALL_BIN_DIR)/soha" version --json

smoke-local: ## Run read-only local Soha CLI baseline diagnostics.
	python3 "$(COMPONENT_DIR)/scripts/smoke-local-cli.py" --repo-root "$(SOURCE_ROOT)" --soha-bin "$(INSTALL_BIN_DIR)/soha" --profile "$(LOCAL_PROFILE)" --server "$(LOCAL_SERVER)" $(SMOKE_FLAGS)

deploy-image: ## Build the soha-cli tool image.
	$(LOCAL_DOCKER_BUILD) --build-arg GOPROXY=$(GOPROXY) $(IMAGE_METADATA) -f $(COMPONENT_DIR)/Dockerfile $(IMAGE_BUILD_TAGS) $(SOURCE_ROOT)

deploy-image-push: ## Build and push the multi-arch soha-cli tool image.
	@test "$(IMAGE_TAG)" != "local" || (echo "Set IMAGE_TAG to a release version before pushing." >&2; exit 1)
	docker buildx build --platform $(IMAGE_PLATFORMS) --build-arg GOPROXY=$(GOPROXY) $(IMAGE_METADATA) -f $(COMPONENT_DIR)/Dockerfile $(IMAGE_BUILD_TAGS) --push $(SOURCE_ROOT)
