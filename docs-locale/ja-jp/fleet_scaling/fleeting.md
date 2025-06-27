---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: フリート
---

[フリート](https://gitlab.com/gitlab-org/fleeting/fleeting)は、クラウドプロバイダーのインスタンスグループのプラグインベースの抽象化を提供するためにGitLab Runnerが使用するライブラリです。

以下のexecutorは、Runnerをスケーリングするためにフリートを使用します。

- [Docker Autoscaler](../executors/docker_autoscaler.md)
- [インスタンス](../executors/instance.md)

GitLabは、以下の公式を保持しています。

| クラウドプロバイダー                                                             | ノート |
|----------------------------------------------------------------------------|-------|
| [Google Cloud](https://gitlab.com/gitlab-org/fleeting/plugins/googlecloud) | [Google Cloud instance groups](https://cloud.google.com/compute/docs/instance-groups)を使用します |
| [AWS](https://gitlab.com/gitlab-org/fleeting/plugins/aws)                  | [AWS Auto Scaling groups](https://docs.aws.amazon.com/autoscaling/ec2/userguide/auto-scaling-groups.html)を使用します |
| [Azure](https://gitlab.com/gitlab-org/fleeting/plugins/azure)              | Azure [Virtual Machine Scale Sets](https://learn.microsoft.com/en-us/azure/virtual-machine-scale-sets/overview)を使用します。[Uniform orchestration](https://learn.microsoft.com/en-us/azure/virtual-machine-scale-sets/virtual-machine-scale-sets-orchestration-modes#scale-sets-with-uniform-orchestration)モードのみがサポートされています。 |

フリートを設定するには、`config.toml`の[`[runners.autoscaler]`](../configuration/advanced-configuration.md#the-runnersautoscaler-section)セクションを使用します。

{{< alert type="note" >}}

各のREADME.mdファイルには、インストールとに関する重要な情報が記載されています。

{{< /alert >}}

## フリート {#install-a-fleeting-plugin}プラグインをインストールする

フリートをインストールするには、以下を使用します。

- OCIディストリビューション (推奨)
- 手動インストール

## OCIレジストリディストリビューション {#install-with-the-oci-registry-distribution}でインストールする

{{< history >}}

- [導入](https://gitlab.com/gitlab-org/gitlab-runner/-/merge_requests/4690) GitLab Runner 16.11のOCIレジストリディストリビューション

{{< /history >}}

プラグインはUNIXシステムでは`~/.config/fleeting/plugins`に、Windowsでは`%APPDATA%/fleeting/plugins`にインストールされます。プラグインのインストール場所をオーバーライドするには、環境変数`FLEETING_PLUGIN_PATH`を更新します。

フリートをインストールするには、以下の手順に従います。

1. `config.toml`の`[runners.autoscaler]`セクションで、フリートを追加します。

   {{< tabs >}}

   {{< tab title="AWS" >}}

   ```toml
   [[runners]]
     name = "my runner"
     url = "https://gitlab.com"
     token = "<token>"
     shell = "sh"

   executor = "instance"

   [runners.autoscaler]
     plugin = "aws:latest"
   ```

   {{< /tab >}}

   {{< tab title="Google Cloud" >}}

   ```toml
   [[runners]]
     name = "my runner"
     url = "https://gitlab.com"
     token = "<token>"
     shell = "sh"

   executor = "instance"

   [runners.autoscaler]
     plugin = "googlecloud:latest"
   ```

   {{< /tab >}}

   {{< tab title="Azure" >}}

   ```toml
   [[runners]]
     name = "my runner"
     url = "https://gitlab.com"
     token = "<token>"
     shell = "sh"

   executor = "instance"

   [runners.autoscaler]
     plugin = "azure:latest"
   ```

      {{< /tab >}}

   {{< /tabs >}}

1. `gitlab-runner fleeting install`を実行します。

### `plugin`の {#plugin-formats}形式

`plugin`パラメータは、次のをサポートしています。

- `<name>`
- `<name>:<version constraint>`
- `<repository>/<name>`
- `<repository>/<name>:<version constraint>`
- `<registry>/<repository>/<name>`
- `<registry>/<repository>/<name>:<version constraint>`

場所:

- `registry.gitlab.com`は、のです。
- `gitlab-org/fleeting/plugins`は、のです。
- `latest`は、のです。

### バージョンの制約 {#version-constraint-formats}形式

`gitlab-runner fleeting install`コマンドは、制約を使用して、内の一致する最新のを検索します。

GitLab Runnerの実行時、制約を使用して、ローカルにインストールされている一致する最新のを検索します。

次の制約を使用します。

|                     | 説明 |
|---------------------------|-------------|
| `latest`                  | 最新。 |
| `<MAJOR>`                 | メジャーを選択します。例: `1`は`1.*.*`に一致するを選択します。 |
| `<MAJOR>.<MINOR>`         | メジャーとマイナーを選択します。例: `1.5`は`1.5.*`に一致する最新のを選択します。 |
| `<MAJOR>.<MINOR>.<PATCH>` | メジャー、マイナー、を選択します。例：`1.5.1`は`1.5.1`バージョンを選択します。 |

## バイナリ {#install-binary-manually}を手動でインストールする

フリートを手動でインストールするには、以下の手順に従います。

1. システム用のフリートをダウンロードします。
   - [AWS](https://gitlab.com/gitlab-org/fleeting/plugins/aws/-/releases)。
   - [Google Cloud](https://gitlab.com/gitlab-org/fleeting/plugins/googlecloud/-/releases)
   - [Azure](https://gitlab.com/gitlab-org/fleeting/plugins/azure/-/releases)
1. バイナリの名前が`fleeting-plugin-<name>`の形式になっていることを確認します。例：`fleeting-plugin-aws`。
1. バイナリが`$PATH`から検出されることを確認します。たとえば、`/usr/local/bin`に移動します。
1. `config.toml`の`[runners.autoscaler]`セクションで、フリートを追加します。次に例を示します。

   {{< tabs >}}

   {{< tab title="AWS" >}}

   ```toml
   [[runners]]
     name = "my runner"
     url = "https://gitlab.com"
     token = "<token>"
     shell = "sh"

   executor = "instance"

   [runners.autoscaler]
     plugin = "fleeting-plugin-aws"
    ```

   {{< /tab >}}

   {{< tab title="Google Cloud" >}}

      ```toml
   [[runners]]
     name = "my runner"
     url = "https://gitlab.com"
     token = "<token>"
     shell = "sh"

   executor = "instance"

   [runners.autoscaler]
     plugin = "fleeting-plugin-googlecloud"
    ```

   {{< /tab >}}

   {{< tab title="Azure" >}}

     ```toml
   [[runners]]
     name = "my runner"
     url = "https://gitlab.com"
     token = "<token>"
     shell = "sh"

   executor = "instance"

   [runners.autoscaler]
     plugin = "fleeting-plugin-azure"
    ```

      {{< /tab >}}

   {{< /tabs >}}

## フリートプラグインの管理 {#fleeting-plugin-management}

次の`fleeting`を使用して、フリートをします。

| コマンド                          | 説明 |
|----------------------------------|-------------|
| `gitlab-runner fleeting install` | OCIディストリビューションからフリートをインストールします。 |
| `gitlab-runner fleeting list`    | 参照されていると使用されているを一覧表示します。 |
| `gitlab-runner fleeting login`   | プライベートにインします。 |
