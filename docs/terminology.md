---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: GitLab Runner Terminology
---

{{< details >}}

- Tier: Free, Premium, Ultimate
- Offering: GitLab.com, GitLab Self-Managed, GitLab Dedicated

{{< /details >}}

# GitLab Runner Terminology

This glossary provides clear definitions for terms commonly used in GitLab Runner documentation and interfaces. Understanding these terms will help you navigate configuration and troubleshooting more effectively.

## Core Concepts

| Term | Definition |
|------|------------|
| **GitLab Runner** | The application you install that executes GitLab CI/CD jobs on a target computing platform. This is the actual software/application that runs the pipeline jobs. |
| **runner** | The agent that runs the code on the host platform and appears in the GitLab UI. A runner represents the execution environment for your CI/CD jobs. If multiple runners are registered with the same token, they could collectively represent a group of runners and runner managers. |
| **runner manager** | A type of runner that can create multiple runner instances for autoscaling. Specific to certain executor types like Kubernetes or Docker Machine. A runner manager oversees the creation and teardown of job execution environments. |
| **executor** | The component in GitLab Runner that determines the environment where your CI/CD jobs run (such as Docker, Kubernetes, Shell, SSH, etc.). Different executors provide different capabilities and isolation levels. |
| **job** | A specific task defined in your `.gitlab-ci.yml` file that GitLab Runner executes. |

## Token Types

| Term | Definition |
|------|------------|
| **runner authentication token** | A token used to authenticate a runner with GitLab (prefixed with `glrt-`). This is the current, recommended way to authenticate runners. These tokens are created when you create a runner in the GitLab UI or API and are used for ongoing authentication of the runner. |
| **runner registration token** (deprecated) | A token previously used to register a new runner with GitLab. This method is deprecated and scheduled for removal in GitLab 20.0. |

## Scope Terms

| Term | Definition |
|------|------------|
| **instance runner** | A runner that is available to all projects and groups in a GitLab instance. |
| **group runner** | A runner that is available to all projects in a specific group and its subgroups. |
| **project runner** | A runner that is available to a specific project only. |

## Deployment Terms

| Term | Definition |
|------|------------|
| **Helm chart** | A collection of files that describe a related set of Kubernetes resources, used to deploy GitLab Runner in a Kubernetes cluster. |
| **Docker image** | A packaged version of GitLab Runner that can be run as a container. |

## Architecture Diagram

Below is a simplified diagram showing the relationship between the different components:

```
┌──────────────────────────────────┐
│ GitLab Instance                  │
│                                  │
│  ┌─────────────────────────────┐ │
│  │ Project, Group, or Instance │ │
│  │                             │ │
│  │  Creates and manages        │ │
│  └───────────┬─────────────────┘ │
│              │                   │
│  ┌───────────▼─────────────────┐ │
│  │ Runner Authentication Token │ │
│  │ (glrt-...)                  │ │
│  └───────────┬─────────────────┘ │
└──────────────┼──────────────────┘
               │
┌──────────────▼──────────────────┐
│ GitLab Runner (Application)     │
│                                 │
│ ┌─────────────────────────────┐ │
│ │ Runner Manager              │ │
│ │                             │ │
│ │ Manages configurations and  │ │
│ │ coordinates job execution   │ │
│ └──────────┬──────────────────┘ │
│            │                    │
│            │                    │
│ ┌──────────▼──────────────────┐ │
│ │ Executors                   │ │
│ │                             │ │
│ │ - Docker                    │ │
│ │ - Kubernetes                │ │
│ │ - Shell                     │ │
│ │ - SSH                       │ │
│ │ - Others...                 │ │
│ └──────────┬──────────────────┘ │
└────────────┼───────────────────┘
             │
┌────────────▼───────────────────┐
│ Job Execution Environment      │
│                                │
│ Where the actual CI/CD job is  │
│ executed, isolated from the    │
│ runner and determined by the   │
│ executor type                  │
└────────────────────────────────┘
```

### Helm Chart Relationship Diagram

When using Kubernetes and Helm charts for GitLab Runner deployment:

```
┌───────────────────────────────┐
│ GitLab UI or API              │
│                               │
│ Used to create a runner with  │
│ a runner authentication token │
└───────────────┬───────────────┘
                │
                │ Runner Authentication Token (glrt-...)
                │
┌───────────────▼───────────────┐
│ Kubernetes Secret              │
│                               │
│ Stores the token securely     │
└───────────────┬───────────────┘
                │
                │ Referenced by
                │
┌───────────────▼───────────────┐
│ Helm Chart values.yaml        │
│                               │
│ Contains runner configuration │
│ and references token secret   │
└───────────────┬───────────────┘
                │
                │ Deploys
                │
┌───────────────▼───────────────┐
│ GitLab Runner Pod              │
│                               │
│ Runner manager running in     │
│ Kubernetes using the          │
│ Kubernetes executor           │
└───────────────┬───────────────┘
                │
                │ Creates
                │
┌───────────────▼───────────────┐
│ Job Pods                      │
│                               │
│ Separate pods to execute      │
│ individual CI/CD jobs         │
└───────────────────────────────┘
```

This terminology guide should be referenced when reading documentation about GitLab Runner to ensure consistent understanding across different parts of the documentation.