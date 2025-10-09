---
stage: Verify
group: Runner Core
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: Parallels
---

The Parallels executor uses Parallels Desktop virtualization software to run CI/CD jobs in virtual machines on macOS.
Parallels Desktop is a virtualization solution for Mac that allows you to run Windows, Linux, and other operating systems alongside macOS.

The Parallels executor works similarly to the VirtualBox executor, creating and managing virtual machines to execute your GitLab CI/CD jobs.
Each job runs in a clean VM environment, providing isolation between builds.
For configuration information, see [VirtualBox executor](virtualbox.md).

{{< alert type="note" >}}

Parallels executors does not support the caching feature.

{{< /alert >}}
