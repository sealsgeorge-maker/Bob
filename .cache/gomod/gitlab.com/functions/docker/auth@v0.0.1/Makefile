
local := $(PWD)/.local
localBin := $(local)/bin
export PATH := $(localBin):$(PATH)
APP := docker-auth

GOIMPORTS := goimports
GOIMPORTS_VERSION := v0.23.0

GOLANGCI_LINT := $(localBin)/golangci-lint
GOLANGCI_LINT_VERSION := v2.10.1

# override BUILD_OS_ARCH to build for multiple platforms
BUILD_OS_ARCH ?= $(shell go env GOOS)/$(shell go env GOARCH)
PLATFORMS := $(foreach os_arch,$(BUILD_OS_ARCH),$(os_arch))
BIN_PATH := out/bin

.PHONY: $(PLATFORMS)
$(PLATFORMS): GOOS=$(firstword $(subst /, ,$@))
$(PLATFORMS): GOARCH=$(lastword $(subst /, ,$@))
$(PLATFORMS): BINARY=$(BIN_PATH)/$(APP)-$(subst /,-,$@)
$(PLATFORMS):
	@mkdir -p $(BIN_PATH)
	@CGO_ENABLED=0 GOOS="$(GOOS)" GOARCH="$(GOARCH)" go build -o "$(BINARY)" ./cmd/docker-auth
	@echo "✅ built $(BINARY)"

.PHONY: build
build: $(PLATFORMS)

.PHONY: $(GOIMPORTS)
$(GOIMPORTS):
	@go install golang.org/x/tools/cmd/goimports@$(GOIMPORTS_VERSION)

# go-fmt formats Go files known to git (avoids running on .local/downloaded Go files)
.PHONY: go-fmt
go-fmt: $(GOIMPORTS)
	@git ls-files "**/*.go" | xargs $(GOIMPORTS) -w -local gitlab.com/functions/docker/auth

$(GOLANGCI_LINT):
	@curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/HEAD/install.sh | sh -s -- -b $(localBin) $(GOLANGCI_LINT_VERSION)

.PHONY: go-lint
go-lint: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) run --timeout 5m ./...
.PHONY: test
test:
	@go test -v ./...
.PHONY: clean
clean:
	rm -fr $(BIN_PATH) 
