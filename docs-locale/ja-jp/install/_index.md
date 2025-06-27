---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
description: CI/CDジョブのソフトウェア。
title: GitLab Runnerのインストール
---

{{< details >}}

- プラン:Free、Premium、Ultimate
- 提供:GitLab.com、GitLab Self-Managed、GitLab Dedicated

{{< /details >}}

[GitLab Runner](https://gitlab.com/gitlab-org/gitlab-runner)は、GitLabで定義されたCI/CDジョブを実行します。GitLab Runnerは、単一のバイナリとして実行でき、特定の言語要件はありません。

セキュリティとパフォーマンス上の理由から、GitLabインスタンスをホストするマシンとは別のマシンにGitLab Runnerをインストールしてください。

## サポートされているオペレーティングシステム {#supported-operating-systems}

GitLab Runnerは以下にインストールできます。

- [GitLabリポジトリ](linux-repository.md)または[手動](linux-manually.md)によるLinux
- [FreeBSD](freebsd.md)
- [macOS](osx.md)
- [Windows](windows.md)

[最新バイナリ](bleeding-edge.md)も利用できます。

別のオペレーティングシステムを使用するには、そのオペレーティングシステムがGo言語バイナリをコンパイルできることを確認してください。

## サポートされているコンテナ {#supported-containers}

GitLab Runnerは以下とともにインストールできます。

- [Docker](docker.md)
- [GitLab Helmチャート](kubernetes.md)
- [Kubernetes向けGitLabエージェント](kubernetes-agent.md)
- [GitLab Operator](operator.md)

## サポートされているアーキテクチャ {#supported-architectures}

GitLab Runnerは、次のアーキテクチャで使用できます。

- x86
- AMD64
- ARM64
- ARM
- s390x
- ppc64le
- riscv64

## システム要件 {#system-requirements}

GitLab Runnerのシステム要件は、以下によって異なります。

- CI/CDジョブの予想されるCPU負荷
- CI/CDジョブの予想されるメモリ使用量
- 同時CI/CDジョブの数
- アクティブな開発中のプロジェクト数
- 並行して作業することが予想されるデベロッパーの数

GitLab.comで使用できるマシンの種類について詳しくは、[GitLabホスト型Runner](https://docs.gitlab.com/ci/runners/)をご覧ください。

## FIPS準拠のGitLab Runner {#fips-compliant-gitlab-runner}

FIPS 140-2に準拠したGitLab Runnerバイナリは、Red Hat Enterprise Linux（RHEL）ディストリビューションおよびAMD64アーキテクチャで使用できます。他のディストリビューションとアーキテクチャのサポートは、[イシュー28814](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/28814)で提案されています。

このバイナリは、[Red Hat Goコンパイラ](https://developers.redhat.com/blog/2019/06/24/go-and-fips-140-2-on-red-hat-enterprise-linux)でビルドされ、FIPS 140-2検証済みの暗号学的ライブラリを呼び出します。[UBI-8 minimal image](https://docs.redhat.com/en/documentation/red_hat_enterprise_linux/8/html-single/building_running_and_managing_containers/index#con_understanding-the-ubi-minimal-images_assembly_types-of-container-images)は、GitLab Runner FIPSイメージを作成するためのベースとして使用されます。

RHELでFIPS準拠のGitLab Runnerを使用する方法について詳しくは、[RHELをFIPSモードに切り替える](https://docs.redhat.com/en/documentation/red_hat_enterprise_linux/8/html/security_hardening/switching-rhel-to-fips-mode_security-hardening)をご覧ください。
