---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: Get started with GitLab Runner
---

GitLab Runner is an application that works with GitLab CI/CD to run jobs in a continuous integration and continuous delivery (CI/CD) pipeline.
For beginners, the process involves installing the runner on a compute host and then registering it with a GitLab instance
or your GitLab project.

Runner administration involves planning your runner infrastructure, installing and registering runners, configuring executors for different job types, and scaling your setup as your organization grows. You manage runner access through scopes and tags, monitor performance, and maintain the runner fleet.

## Step 1: Install runners

Install GitLab Runner to create the application that executes CI/CD jobs.

Installation involves downloading and setting up GitLab Runner on your target infrastructure.
The installation process varies depending on the target operating system. GitLab provides binaries
and installation instructions for Linux, Windows, macOS, z/OS. Choose your installation method
based on your platform and requirements. For more information, see [Install GitLab Runner](install/_index.md).

## Step 2: Register runners and define scope and access

Runner registration establishes communication between your GitLab instance and the runner machine.
Registration connects individual runners to your GitLab instance using registration tokens.
During registration, you specify the runner's scope, executor type, tags, and other configuration
parameters that determine how the runner operates. For more information, see [Register a runner](register/_index.md).

Runner scope controls access through three types:

- Instance runners available to all projects
- Group runners for specific groups and subgroups
- Project runners dedicated to individual projects

Choose the scope during registration based on your access requirements.

**Migrate to the new runner registration workflow** to update configurations to follow current best practices.
For more information, see [Migrate to the new runner registration workflow](https://docs.gitlab.com/ci/runners/new_creation_workflow/).

**Use tags** to route jobs to appropriate runners. Assign meaningful tags during registration and reference them
in your `.gitlab-ci.yml` files to ensure jobs run on runners with the required capabilities.

## Step 3: Configure executors

Executors determine the environment where each job runs, while access control defines which projects and users can use your runners.
Proper configuration ensures jobs run in appropriate environments with correct security boundaries.

Executor selection must match your infrastructure and job requirements. For more information, see [Executors](executors/_index.md).

## Step 4: Configure runners

You can configure runners by editing the `config.toml` file. The file is installed during runner installation.
Configure it to set concurrency limits, logging levels, cache settings, and executor-specific parameters.
Use consistent configurations across your runner fleet.
For more information, see [Configure runners](configuration/advanced-configuration.md).

## Step 5: Implement autoscaling and performance optimization

Autoscaling adjusts runner capacity automatically based on job demand, while performance optimization ensures efficient resource utilization.
These capabilities help you handle variable workloads while controlling infrastructure costs.

- [Autoscale configuration](runner_autoscale/_index.md) sets up automatic runner creation and destruction using cloud providers or virtualization platforms.
  Configure scaling parameters, instance limits, and machine lifecycle policies to match your capacity needs.
- [Docker Machine integration](executors/docker_machine.md) enables autoscaling across cloud providers like AWS, Google Cloud, and Azure.
  Set up Docker Machine drivers, configure instance templates, and manage the machine creation and cleanup process.
- Cloud provider integration connects autoscaling with specific platforms like [AWS EC2](configuration/runner_autoscale_aws/_index.md)
  for traditional instances or [AWS Fargate](configuration/runner_autoscale_aws_fargate/_index.md) for serverless containers.
  Configure provider-specific networking, security groups, and instance configurations.
- [Performance monitoring](monitoring/_index.md) tracks runner utilization, job execution times, and resource consumption using built-in Prometheus metrics.
  Use monitoring data to optimize configurations and identify capacity bottlenecks.

## Step 6: Configure advanced features

Advanced runner features improve job execution efficiency and provide specialized capabilities for complex CI/CD workflows.
These optimizations reduce job runtime and enhance the developer experience.

- [Long polling](https://docs.gitlab.com/ci/runners/long_polling/) improves job pickup performance by maintaining persistent connections between runners and GitLab,
  reducing latency and improving job queue responsiveness.
- Caching configuration speeds up job execution by preserving dependencies, build artifacts, and other reusable data between jobs.
  Configure cache storage backends and policies to optimize build performance.
- Concurrent job management allows multiple jobs to run simultaneously on a single runner.
  Configure concurrency limits based on your infrastructure capacity and job resource requirements.
- [Docker-in-Docker configuration](executors/docker.md) enables jobs that build Docker images by running Docker commands inside Docker containers.
  Configure this specialized setup for container-based CI/CD workflows.

## Step 7: Scale and manage runner fleets

Fleet management provides centralized control and monitoring for multiple runners, enabling enterprise-scale runner deployments. Fleet scaling involves coordinating capacity across multiple runners and implementing operational best practices.

- [Fleet scaling](fleet_scaling/_index.md) coordinates multiple runners to provide adequate CI/CD capacity across your organization.
  Use the GitLab Runner Infrastructure Toolkit (GRIT) with Terraform modules to create and manage common runner configurations on cloud providers.
- [Runner fleet dashboard](https://docs.gitlab.com/ci/runners/runner_fleet_dashboard/) provides visibility into runner health, utilization, and performance across your entire runner infrastructure.
  Use fleet dashboards to track metrics, identify issues, and optimize resource allocation.
- [Runner fleet configuration and best practices](https://docs.gitlab.com/topics/runner_fleet_design_guides/) help you design large-scale runner deployments
  with proper resource management, security policies, and operational procedures for production environments.
