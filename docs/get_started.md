---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: Get started with GitLab Runner
---

GitLab Runner administration encompasses the complete lifecycle of managing your CI/CD job execution infrastructure:
deploying and registering runners, configuring executors for specific workloads, and scaling capacity to match organizational growth.
You manage runner access through scopes and tags, monitor performance, and maintain the runner fleet.

## Step 1: Install runners

[Install GitLab Runner](install/_index.md) to create the application that executes CI/CD jobs.

Installation involves downloading and setting up GitLab Runner on your target infrastructure.
The installation process varies depending on the target operating system. GitLab provides binaries
and installation instructions for Linux, Windows, macOS, z/OS. Choose your installation method
based on your platform and requirements. For more information, see [Install GitLab Runner](install/_index.md).

## Step 2: Determine runner scope and access

Before you register a runner, you should determine if everyone in GitLab
should have access to it, or if you want to limit it to a specific GitLab group or project.
Self-managed runners can be configured with different access scopes:

- [Instance runners](https://docs.gitlab.com/ci/runners/runners_scope/#instance-runners): Available to all projects on your GitLab instance
- [Group runners](https://docs.gitlab.com/ci/runners/runners_scope/#group-runners): Available to all projects in a specific group and its subgroups
- [Project runners](https://docs.gitlab.com/ci/runners/runners_scope/#project-runners): Available only to a specific project

The scope of a runner is defined during the registration.
Runner knows which projects it's available for based on the scope.

## Step 3: Register runners

[Register](register/_index.md) your runners to establish authenticated communication between your
GitLab instance and the machine where GitLab Runner is installed.
Registration connects individual runners to your GitLab instance using authentication tokens.
During registration, you specify the runner's scope, executor type, and other configuration
parameters that determine how the runner operates.

[Migrate to the new runner registration workflow](https://docs.gitlab.com/ci/runners/new_creation_workflow/)
to update configurations to follow current best practices.

## Step 4: Add tags

When you register a runner, you can add [tags](https://docs.gitlab.com/ci/yaml/#tags) to it.
Use tags to route jobs to appropriate runners. Assign meaningful tags during registration and reference them
in your `.gitlab-ci.yml` files to ensure jobs run on runners with the required capabilities.

When a CI/CD job runs, it knows which runner to use by looking at the assigned tags.
Tags are the only way to filter the list of available runners for a job.

For example, if a runner has the `ruby` tag, you would add this code to
your project's `.gitlab-ci.yml` file:

```yaml
job:
  tags:
    - ruby
```

When the job runs, it uses the runner with the `ruby` tag.

## Step 5: Choose executors

GitLab Runner executors are the different environments and methods that GitLab Runner can use to execute CI/CD jobs.
They determine how and where your pipeline jobs actually run. Proper configuration ensures jobs run in appropriate
environments with correct security boundaries.

When you register a runner, you must choose an [executor](executors/_index.md).
GitLab Runner uses an executor system to determine where and how jobs run.
An executor determines the environment each job runs in.
Executor selection must match your infrastructure and job requirements.

For example:

- If you want your CI/CD job to run PowerShell commands, you might install GitLab
  Runner on a Windows server and then register a runner that uses the shell executor.
- If you want your CI/CD job to run commands in a custom Docker container,
  you might install GitLab Runner on a Linux server and register a runner that uses
  the Docker executor.

These examples are only a couple of possible configurations. You can install GitLab Runner
on a virtual machine and have it use another virtual machine as an executor.

## Step 6: Configure runners

You can [configure GitLab Runners](configuration/advanced-configuration.md) by editing the `config.toml` file,
which is automatically generated when you install and register a runner.
In this file you can edit settings for a specific runner, or for all runners.
Configure it to set concurrency limits, logging levels, cache settings, CPU limits, and executor-specific parameters.
Use consistent configurations across your runner fleet.

## Step 7: Implement autoscaling and performance optimization

Autoscaling adjusts runner capacity automatically based on job demand, while performance optimization ensures efficient resource utilization.
These capabilities help you handle variable workloads while controlling infrastructure costs.

- [Autoscale configuration](runner_autoscale/_index.md) sets up automatic runner creation and destruction using cloud providers or virtualization platforms.
  Configure scaling parameters, instance limits, and machine lifecycle policies to match your capacity needs.
- Cloud provider integration connects autoscaling with specific platforms.
  Configure provider-specific networking, security groups, and instance configurations.
- [Performance monitoring](monitoring/_index.md) tracks runner utilization, job execution times, and resource consumption using built-in Prometheus metrics.
  Use monitoring data to optimize configurations and identify capacity bottlenecks.

## Step 8: Scale and manage runner fleets

Fleet management provides centralized control and monitoring for multiple runners, enabling enterprise-scale runner deployments. Fleet scaling involves coordinating capacity across multiple runners and implementing operational best practices.

- [Fleet scaling](fleet_scaling/_index.md) coordinates multiple runners to provide adequate CI/CD capacity across your organization.
  Use the GitLab Runner Infrastructure Toolkit (GRIT) with Terraform modules to create and manage common runner configurations on cloud providers.
- [Runner fleet configuration and best practices](https://docs.gitlab.com/topics/runner_fleet_design_guides/) help you design large-scale runner deployments
  with proper resource management, security policies, and operational procedures for production environments.
- You can create and manage several common runner configurations by using the
  [GitLab Runner Infrastructure Toolkit (GRIT)](https://gitlab.com/gitlab-org/ci-cd/runner-tools/grit).
  GRIT is a library of Terraform modules used to create and manage many common runner configurations on
  public cloud providers. GRIT is created and maintained by the runner team.

## Step 9: Monitor runners

GitLab Runner provides built-in Prometheus metrics to help you monitor runner health and performance.
You can track key metrics like active job count, CPU utilization, memory usage, job success rates,
and queue lengths to ensure your runners operate efficiently.

- [Monitor runner performance](monitoring/_index.md) - Set up metrics collection and dashboards.
- [Runner fleet dashboard](https://docs.gitlab.com/ci/runners/runner_fleet_dashboard/) - Monitor multiple runners from a central view.

## Step 10: Use a runner to run jobs

After a runner is configured and available for your project, your
[CI/CD jobs](https://docs.gitlab.com/ci/jobs/) can use the runner.

Runners usually process jobs on the same machine where you installed GitLab Runner.
However, you can also have a runner process jobs in a container,
in a Kubernetes cluster, or in auto-scaled instances in the cloud.

## Step 11: Configure advanced features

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
  