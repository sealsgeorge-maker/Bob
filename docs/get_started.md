---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: Get started with GitLab Runner
---

GitLab Runner is an application that works with GitLab CI/CD to run jobs in a continuous integration and continuous delivery (CI/CD) pipeline.
For beginners, the process involves installing the runner on a compute host and then registering it with a GitLab instance
or your GitLab project.

Runner administration encompasses the complete lifecycle of managing your CI/CD job execution infrastructure: deploying and registering runners, configuring executors for specific workloads, and scaling capacity to match organizational growth. You manage runner access through scopes and tags, monitor performance, and maintain the runner fleet.

## Step 1: Install runners

Install GitLab Runner to create the application that executes CI/CD jobs.

Installation involves downloading and setting up GitLab Runner on your target infrastructure.
The installation process varies depending on the target operating system. GitLab provides binaries
and installation instructions for Linux, Windows, macOS, z/OS. Choose your installation method
based on your platform and requirements. For more information, see [Install GitLab Runner](install/_index.md).

## Step 2: Register runners and define scope and access

Register your runners to establish authenticated communication between GitLab and your runner machines using registration tokens.
Registration connects individual runners to your GitLab instance using authentication tokens.
During registration, you specify the runner's scope, executor type, and other configuration
parameters that determine how the runner operates. For more information, see [Register a runner](register/_index.md).

Runner scope controls access through three types:

- By default, instance runners available to all projects in a GitLab instance
- Group runners for specific groups and subgroups
- Project runners dedicated to individual projects

Choose the scope during registration based on your access requirements.

**Migrate to the new runner registration workflow** to update configurations to follow current best practices.
For more information, see [Migrate to the new runner registration workflow](https://docs.gitlab.com/ci/runners/new_creation_workflow/).

**Use tags** to route jobs to appropriate runners. Assign meaningful tags during registration and reference them
in your `.gitlab-ci.yml` files to ensure jobs run on runners with the required capabilities.

## Step 3: Configure executors

GitLab Runner executors are the different environments and methods that GitLab Runner can use to execute CI/CD jobs.
They determine how and where your pipeline jobs actually run. Proper configuration ensures jobs run in appropriate
environments with correct security boundaries.

Executor selection must match your infrastructure and job requirements. For more information, see [Executors](executors/_index.md).

## Step 4: Configure runners

You can configure GitLab Runners by editing the `config.toml` file, which is automatically generated when you install and register a runner."
Configure it to set concurrency limits, logging levels, cache settings, and executor-specific parameters.
Use consistent configurations across your runner fleet.
For more information, see [Configure runners](configuration/advanced-configuration.md).

## Step 5: Implement autoscaling and performance optimization

Autoscaling adjusts runner capacity automatically based on job demand, while performance optimization ensures efficient resource utilization.
These capabilities help you handle variable workloads while controlling infrastructure costs.

- [Autoscale configuration](runner_autoscale/_index.md) sets up automatic runner creation and destruction using cloud providers or virtualization platforms.
  Configure scaling parameters, instance limits, and machine lifecycle policies to match your capacity needs.
- Cloud provider integration connects autoscaling with specific platforms.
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
- [Runner fleet configuration and best practices](https://docs.gitlab.com/topics/runner_fleet_design_guides/) help you design large-scale runner deployments
  with proper resource management, security policies, and operational procedures for production environments.
