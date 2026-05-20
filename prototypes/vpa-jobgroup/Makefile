# Single-command reproduce / verify / teardown for the VPA-JobGroup prototype.
#
# All targets are idempotent — re-running `make all` after a successful run is
# a fast no-op (terraform/helm/kubectl all do diff-and-apply).

SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c
.ONESHELL:
.SILENT:

ROOT := $(shell pwd)

.PHONY: all reconcile infra cluster gitlab runner-image runner project trigger verify teardown clean help

help: ## Show this help.
	awk 'BEGIN{FS=":.*##";printf "Targets:\n"} /^[a-zA-Z_-]+:.*##/ {printf "  \033[36m%-15s\033[0m %s\n",$$1,$$2}' $(MAKEFILE_LIST)

all: reconcile verify ## Stand up the whole stack from scratch and verify (one command).

reconcile: infra cluster runner-image gitlab project runner ## Idempotent re-run of every step (no trigger, no verify).

infra: ## Provision GCP resources (Artifact Registry, SA, IAM).
	bash scripts/10-tf-apply.sh

cluster: ## Cluster prerequisites: VPA addon, namespaces, RBAC.
	bash scripts/20-cluster-base.sh

gitlab: ## Install / update GitLab via Helm.
	bash scripts/30-gitlab.sh

runner-image: ## Build the patched gitlab-runner image and push to AR.
	bash scripts/35-runner-image.sh

project: ## Bootstrap the demo project + .gitlab-ci.yml + runner registration.
	bash scripts/40-bootstrap-project.sh

runner: ## Install / update the gitlab-runner Helm release with the patched image.
	bash scripts/50-runner.sh

trigger: ## Trigger one CI pipeline on the demo project.
	bash scripts/45-trigger-job.sh

verify: ## Assert the runtime invariants of the VPA-JobGroup integration.
	bash scripts/70-verify.sh

teardown: ## Remove everything we created (charts, namespaces, GCP resources).
	bash scripts/99-teardown.sh

clean: ## Local cleanup only: caches, build artifacts.
	rm -rf .cache/build-context
	@echo "Local caches cleared. Helm releases / cluster resources untouched."
