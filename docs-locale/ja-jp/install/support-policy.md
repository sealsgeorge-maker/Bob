---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: GitLab Runnerのサポートポリシー
---

GitLab Runnerのサポートポリシーは、オペレーティングシステムのライフサイクルポリシーによって決定されます。

## コンテナイメージのサポート {#container-images-support}

GitLab Runnerコンテナイメージの作成に使用されるベースディストリビューション（Ubuntu、Alpine、Red Hat Universal Base Image）のサポートライフサイクルに従います。

ベースディストリビューションの公開終了日は、必ずしもGitLabのメジャーリリースサイクルと一致するとは限りません。つまり、マイナーリリースでは、GitLab Runnerコンテナイメージのバージョンを公開しなくなります。これにより、アップストリームディストリビューションが更新しなくなったイメージを公開しないようにします。

### コンテナイメージと公開終了日 {#container-images-and-end-of-publishing-date}

| ベースコンテナ                 | ベースコンテナバージョン | ベンダーEOL日 | GitLab EOL日 |
|--------------------------------|------------------------|-----------------|-----------------|
| Ubuntu                         | 24.04                  | 2027-04-30      | 2027-05-20      |
| Ubuntu                         | 20.04                  | 2025-05-31      | 2025-06-19      |
| Alpine                         | 3.12                   | 2022-05-01      | 2023-05-22      |
| Alpine                         | 3.13                   | 2022-11-01      | 2023-05-22      |
| Alpine                         | 3.14                   | 2023-05-01      | 2023-05-22      |
| Alpine                         | 3.15                   | 2023-11-01      | 2024-01-18      |
| Alpine                         | 3.16                   | 2024-05-23      | 2024-06-22      |
| Alpine                         | 3.17                   | 2024‑11‑22      | 2024-12-22      |
| Alpine                         | 3.18                   | 2025‑05‑09      | 2025-05-22      |
| Alpine                         | 3.19                   | 2025‑11‑01      | 2025-11-22      |
| Alpine                         | latest                 |                 |                 |
| Red Hat Universal Base Image 9 | 9.5                    | 2025-04-31      | 2025-05-22      |

GitLab Runnerバージョン17.7以降では、特定のバージョンではなく、単一のAlpineバージョン（`latest`）のみをサポートします。Alpineバージョン3.18および3.19は、明記されたEOL日までサポートされます。対照的に、Ubuntu 20.04はLTSリリースとして、EOL日までサポートされ、その時点で最新のLTSリリースに移行します。

## Windowsバージョンのサポート {#windows-version-support}

GitLabは、Microsoft WindowsオペレーティングシステムのLTSバージョンを正式にサポートしているため、Microsoft [Servicing Channels](https://learn.microsoft.com/en-us/windows/deployment/update/waas-overview#servicing-channels)のライフサイクルポリシーに従います。

これは、以下をサポートすることを意味します。

- リリース日から5年間、[Long-Term Servicing Channel](https://learn.microsoft.com/en-us/windows/deployment/update/waas-overview#long-term-servicing-channel)バージョンをサポートします。

  5年後、Microsoftはさらに5年間の延長サポートを提供します。この延長期間中、可能な限りサポートを提供します。このサポートは、発表後、GitLabのメジャーリリースで終了する可能性があります。
- リリース日から18か月間、[Semi-Annual Channel](https://learn.microsoft.com/en-us/windows/deployment/update/waas-overview#semi-annual-channel)バージョンをサポートします。メインストリームサポートが終了すると、これらのバージョンはサポートされません。

このサポートポリシーは、配布する[Windowsバイナリ](windows.md#installation)と[Docker executor](../executors/docker.md#supported-windows-versions)に適用されます。

{{< alert type="note" >}}

Windowsコンテナ用Docker executorには厳密なバージョンのがあります。これは、コンテナがホストOSのバージョンと一致する必要があるためです。詳細については、[サポートされているWindowsコンテナの一覧](../executors/docker.md#supported-windows-versions)を参照してください。

{{< /alert >}}

信頼できる唯一の情報源として、<https://learn.microsoft.com/en-us/lifecycle/products/>を使用します。これには、リリース日、メインストリームサポート日、および延長サポート日が指定されています。

以下は、一般的に使用されるバージョンとそのサポート終了日の一覧です。

| オペレーティングシステム           | メインストリームサポート終了日 | 延長サポート終了日 |
|----------------------------|-----------------------------|---------------------------|
| Windows Server 2019 (1809) | 2024年1月                | 2029年1月              |
| Windows Server 2022 (21H2) | 2026年10月                | 2031年10月              |
| Windows Server 2025 (24H2) | 2029年10月                | 2034年10月              |

### 今後のリリース {#future-releases}

Microsoftは、[Semi-Annual Channel](https://learn.microsoft.com/en-us/windows-server/get-started/servicing-channels-comparison#semi-annual-channel)で年に2回新しいWindows Server製品をリリースし、2〜3年ごとにWindows Severの新しいメジャーバージョンが[Long-Term Servicing Channel (LTSC)](https://learn.microsoft.com/en-us/windows-server/get-started/servicing-channels-comparison#long-term-servicing-channel-ltsc)でリリースされます。

GitLabは、Google Cloud Platform上のMicrosoftの公式リリース日から1か月以内に、最新のWindows Serverバージョン（Semi-Annual Channel）を含む新しいGitLab Runnerヘルパーイメージをテストおよびリリースすることを目指しています。利用可能な日付については、[サービスオプションリスト別のWindows Serverの最新バージョン](https://learn.microsoft.com/en-us/windows/release-health/windows-server-release-info#windows-server-current-versions-by-servicing-option)を参照してください。
