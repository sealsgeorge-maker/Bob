# -------------------------------------------------------------------------------
# The following make file does two things:
#   1. Create binaries for the gitlab-runner-helper app which can be found in
#   `./apps/gitlab-runner-helper` for all the platforms we want to support.
#   2. Create Linux containers and extract their file system to be used later to
#   build/publish.
#
# If you want to add a new arch or OS you would need to add a new
# file path to the $BINARIES variables and a new GO_ARCH_{{arch}}-{{OS}}
# variable. Note that Linux is implied by default.
# ---------------------------------------------------------------------------

# Binaries that we support for the helper image. We are using the following
# pattern match:
# out/binaries/gitlab-runner-helper/gitlab-runner-helper.{{os}}-{{arch}}
BASE_BINARY_PATH := out/binaries/gitlab-runner-helper/gitlab-runner-helper
BINARIES := ${BASE_BINARY_PATH}.windows-amd64.exe
BINARIES += ${BASE_BINARY_PATH}.linux-amd64
BINARIES += ${BASE_BINARY_PATH}.linux-arm
BINARIES += ${BASE_BINARY_PATH}.linux-arm64
BINARIES += ${BASE_BINARY_PATH}.linux-s390x
BINARIES += ${BASE_BINARY_PATH}.linux-ppc64le
BINARIES += ${BASE_BINARY_PATH}.linux-riscv64
BINARIES += ${BASE_BINARY_PATH}.linux-loong64
BINARIES += ${BASE_BINARY_PATH}.linux-amd64-fips

# ArtifactFS binaries (Linux only — FUSE is not available on Windows).
ARTIFACT_FS_BASE := out/binaries/gitlab-runner-helper/artifact-fs
ARTIFACT_FS_MODULE := github.com/cloudflare/artifact-fs/cmd/artifact-fs
ARTIFACT_FS_VERSION := v0.0.0-20260416194337-a2f9374c34d9
ARTIFACT_FS_BINARIES := $(ARTIFACT_FS_BASE).linux-amd64
ARTIFACT_FS_BINARIES += $(ARTIFACT_FS_BASE).linux-arm
ARTIFACT_FS_BINARIES += $(ARTIFACT_FS_BASE).linux-arm64
ARTIFACT_FS_BINARIES += $(ARTIFACT_FS_BASE).linux-s390x
ARTIFACT_FS_BINARIES += $(ARTIFACT_FS_BASE).linux-ppc64le
ARTIFACT_FS_BINARIES += $(ARTIFACT_FS_BASE).linux-riscv64

# Go files that are used to create the helper binary.
HELPER_GO_FILES ?= $(shell find apps/gitlab-runner-helper commands common log network -name '*.go')

# Used in the helper-bin-linux target for building a
# local docker image. If set as a target-specific variable,
# it isn't in place to impact the name of the prerequisite,
# which results in a prereq of ${BASE_BINARY_PATH}.linux-
# which in turn gets interpretted as GOOS=linux, GOARCH=linux
LOCAL_ARCH ?= $(shell go env GOARCH)

# Build the Runner Helper binaries for the host platform.
.PHONY: helper-bin-host
helper-bin-host: ${BASE_BINARY_PATH}.$(shell go env GOOS)-$(shell go env GOARCH)

# Build the Runner Helper binaries for the linux OS and host architecture.
.PHONY: helper-bin-linux
helper-bin-linux: ${BASE_BINARY_PATH}.linux-$(LOCAL_ARCH)

# Build the Runner Helper binaries for all supported platforms.
.PHONY: helper-bin
helper-bin: $(BINARIES)

.PHONY: helper-bin-fips
helper-bin-fips: ${BASE_BINARY_PATH}.linux-amd64-fips

.PHONY: artifact-fs-bin
artifact-fs-bin: $(ARTIFACT_FS_BINARIES)

.PHONY: artifact-fs-bin-linux
artifact-fs-bin-linux: $(ARTIFACT_FS_BASE).linux-$(LOCAL_ARCH)

$(ARTIFACT_FS_BASE).linux-%:
	@mkdir -p $(dir $@)
	@tmpdir=$$(mktemp -d) && \
	cd $$tmpdir && \
	go mod init artifact-fs-build && \
	go get $(ARTIFACT_FS_MODULE)@$(ARTIFACT_FS_VERSION) && \
	GOOS=linux GOARCH=$* CGO_ENABLED=0 go build -trimpath -o $(CURDIR)/$@ $(ARTIFACT_FS_MODULE) && \
	rm -rf $$tmpdir

.PHONY: helper-images
helper-images: $(BINARIES) $(ARTIFACT_FS_BINARIES)
helper-images: out/helper-images

.PHONY: helper-local-image
helper-local-image: export LOCAL_ARCH ?= $(shell go env GOARCH)
helper-local-image: export LOCAL_FLAVOR ?= alpine-latest
helper-local-image: export RUNNER_IMAGES_VERSION ?= $(shell grep "RUNNER_IMAGES_VERSION:" .gitlab/ci/_common.gitlab-ci.yml | awk -F': ' '{ print $$2 }' | tr -d '"')
helper-local-image: helper-bin-linux artifact-fs-bin-linux
	cd dockerfiles/runner-helper && docker buildx bake --progress plain local-image local-image-concrete

# Make sure the fips target is first since it's less general
${BASE_BINARY_PATH}.linux-amd64-fips: GOOS=linux
${BASE_BINARY_PATH}.linux-amd64-fips: GOARCH=amd64
${BASE_BINARY_PATH}.linux-amd64-fips: APP_NAME := "gitlab-runner-helper"
${BASE_BINARY_PATH}.linux-amd64-fips: $(HELPER_GO_FILES)
	GOOS=$(GOOS) GOARCH=$(GOARCH) CGO_ENABLED=1 GOEXPERIMENT=boringcrypto go build -tags fips -trimpath -ldflags "$(GO_LDFLAGS)" -o $@ $(PKG)/apps/gitlab-runner-helper

$(BASE_BINARY_PATH)-%: GOOS=$(firstword $(subst -, ,$*))
$(BASE_BINARY_PATH)-%: GOARCH=$(lastword $(subst -, ,$(basename $*)))
$(BASE_BINARY_PATH)-%: APP_NAME := "gitlab-runner-helper"
${BASE_BINARY_PATH}.%: $(HELPER_GO_FILES)
	GOOS="$(GOOS)" GOARCH="$(GOARCH)" go build -trimpath -ldflags "$(GO_LDFLAGS)" -o $@ $(PKG)/apps/gitlab-runner-helper

out/helper-images: TARGETS ?= alpine alpine-pwsh ubuntu ubuntu-pwsh
out/helper-images:
	docker buildx create --name builder --use --driver docker-container default || true
	mkdir -p out/helper-images
	cd dockerfiles/runner-helper && docker buildx bake --progress plain $(TARGETS)

.PHONY: prebuilt-helper-images
prebuilt-helper-images: ALPINE_DEFAULT_VERSION="-latest"
prebuilt-helper-images:
	@find out/helper-images -maxdepth 1 -name "*.tar" | parallel -j$(shell nproc) './ci/prebuilt_helper_image {}'

	@for file in out/helper-images/prebuilt-alpine$(ALPINE_DEFAULT_VERSION)-*.tar.xz; do \
		if [ -e "$${file}" ]; then \
			target=$$(echo "$${file}" | sed -e 's/'$(ALPINE_DEFAULT_VERSION)'//'); \
			cp "$${file}" "$${target}"; \
		fi; \
	done
