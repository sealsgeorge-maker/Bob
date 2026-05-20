terraform {
  required_version = ">= 1.5"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
  }
  backend "local" {
    path = "terraform.tfstate"
  }
}

provider "google" {
  project = var.project
  region  = var.region
}

variable "project" {
  type    = string
  default = "iwiedler-027904eb"
}

variable "region" {
  type    = string
  default = "us-east1"
}

variable "prefix" {
  type        = string
  default     = "vpa-poc"
  description = "Prefix for all created resources"
}

# Artifact Registry repo for the patched gitlab-runner image.
resource "google_artifact_registry_repository" "runner" {
  location      = var.region
  repository_id = "${var.prefix}-runner"
  description   = "Patched gitlab-runner images for the VPA prototype"
  format        = "DOCKER"
}

# A service account the runner pods (or whoever pushes/pulls) can use.
resource "google_service_account" "runner" {
  account_id   = "${var.prefix}-runner"
  display_name = "VPA POC GitLab Runner"
}

# Artifact Registry reader, so kubelet on the GKE cluster can pull.
resource "google_artifact_registry_repository_iam_member" "runner_reader" {
  location   = google_artifact_registry_repository.runner.location
  repository = google_artifact_registry_repository.runner.name
  role       = "roles/artifactregistry.reader"

  # Default GKE node SA — already present in this project.
  member = "serviceAccount:${data.google_project.this.number}-compute@developer.gserviceaccount.com"
}

data "google_project" "this" {
  project_id = var.project
}

output "registry" {
  value = "${var.region}-docker.pkg.dev/${var.project}/${google_artifact_registry_repository.runner.repository_id}"
}

output "runner_image" {
  value = "${var.region}-docker.pkg.dev/${var.project}/${google_artifact_registry_repository.runner.repository_id}/gitlab-runner:vpa-poc"
}
