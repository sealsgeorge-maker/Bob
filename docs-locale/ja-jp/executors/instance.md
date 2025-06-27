---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: インスタンスexecutor
---

{{< history >}}

- GitLab Runner 15.11.0で[実験](https://docs.gitlab.com/policy/development_stages_support/#experiment)として導入されました。
- GitLab Runner 16.6で[変更](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/29404)され、[ベータ](https://docs.gitlab.com/policy/development_stages_support/#beta)になりました。
- GitLab Runner 17.1で[一般提供](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/29221)。

{{< /history >}}

インスタンスexecutorは、Runnerマネージャーが処理するジョブの予想される量に対応するために、オンデマンドでインスタンスを作成するオートスケール対応のexecutorです。

ジョブがホストインスタンス、オペレーティングシステム、および接続されたデバイスへのフルアクセスを必要とする場合、インスタンスexecutorを使用できます。インスタンスexecutorは、さまざまなレベルの分離とセキュリティを備えたシングルテナントおよびマルチテナントジョブに対応するように設定することもできます。

## ネストされた仮想化 {#nested-virtualization}

インスタンスexecutorは、GitLab開発の[ネスティングデーモン](https://gitlab.com/gitlab-org/fleeting/nesting)によるネストされた仮想化をサポートします。ネスティングデーモンを使用すると、ジョブなどの分離された短期間のワークロードに使用されるホストシステム上で、事前構成された仮想マシンを作成および削除できます。ネスティングは、Apple Siliconインスタンスでのみサポートされます。

## オートスケール用の環境を準備する {#prepare-the-environment-for-autoscaling}

オートスケール用の環境を準備するには、次の手順を実行します。

1. Runnerマネージャーがインストールおよび設定されているターゲットプラットフォーム用の[フリートプラグインをインストール](../fleet_scaling/fleeting.md#install-a-fleeting-plugin)します。
1. 使用しているプラットフォームのVMイメージを作成します。イメージには、以下を含める必要があります。
   - Git
   - GitLab Runnerバイナリ

    {{< alert type="note" >}}

    ジョブアーティファクトとキャッシュを処理するには、仮想マシンにGitLab Runnerバイナリをインストールし、Runner実行可能ファイルをデフォルトパスに保持します。VMイメージは、GitLab Runnerを実行する必要はありません。VMイメージを使用して起動されたインスタンスは、GitLabでRunnerとして登録しないでください。

    {{< /alert >}}

   - 実行する予定のジョブに必要な依存関係

## オートスケールするようにexecutorを設定する {#configure-the-executor-to-autoscale}

前提要件:

- 管理者である必要があります。

オートスケールするようにインスタンスexecutorを設定するには、`config.toml`の次のセクションを更新します。

- [`[runners.autoscaler]`](../configuration/advanced-configuration.md#the-runnersautoscaler-section)
- [`[runners.instance]`](../configuration/advanced-configuration.md#the-runnersinstance-section)

## プリエンプティブモード {#preemptive-mode}

フリートおよびtaskscalerを使用:

- オンにすると、アイドル状態のインスタンスが使用可能になるまで、Runnerマネージャーは新しいCI/CDジョブをリクエストしません。このモードでは、CI/CDジョブはほぼ即座に実行されます。
- プリエンプティブモードがオフになっている場合、Runnerマネージャーは、それらのジョブを実行するためにアイドル状態のインスタンスが使用可能かどうかに関係なく、新しいCI/CDジョブをリクエストします。ジョブの数は、`max_instances`と`capacity_per_instance`に基づいています。このモードでは、CI/CDジョブの開始時間が遅くなります。新しいインスタンスをプロビジョニングできない可能性があり、CI/CDジョブが実行されない可能性があります。

## AWSオートスケーリンググループ設定の例 {#aws-autoscaling-group-configuration-examples}

### インスタンスごとのジョブ数: 1 {#one-job-per-instance}

前提要件:

- 少なくとも`git`とGitLab RunnerがインストールされたAMI。
- AWSオートスケーリンググループ。スケーリングポリシーには`none`を使用します。Runnerがスケーリングを処理します。
- [正しい権限](https://gitlab.com/gitlab-org/fleeting/plugins/aws#recommended-iam-policy)を持つIAMポリシー。

この設定は以下をサポートします。

- 各インスタンスの容量`1`。
- 使用回数`1`。
- アイドルスケール`5`。
- アイドル時間: 20分。
- インスタンスの最大数`10`。

容量と使用回数が`1`に設定されている場合、各ジョブには、他のジョブの影響を受けないセキュアな一時的なインスタンスが与えられます。ジョブが完了すると、ジョブが実行されたインスタンスはすぐに削除されます。

各インスタンスの容量が`1`で、アイドルスケールが`5`の場合、Runnerは将来の需要に備えて5つのインスタンス全体を使用可能な状態に保ちます。これらのインスタンスは、少なくとも20分間は残ります。

Runnerの`concurrent`フィールドは10 (インスタンスの最大数 * インスタンスあたりの容量) に設定されています。

```toml
concurrent = 10

[[runners]]
  name = "instance autoscaler example"
  url = "https://gitlab.com"
  token = "<token>"
  shell = "sh"

  executor = "instance"

  # Autoscaler config
  [runners.autoscaler]
    plugin = "aws" # in GitLab 16.11 and later, ensure you run `gitlab-runner fleeting install` to automatically install the plugin

    # in GitLab 16.10 and earlier, manually install the plugin and use:
    # plugin = "fleeting-plugin-aws"

    capacity_per_instance = 1
    max_use_count = 1
    max_instances = 10

    [runners.autoscaler.plugin_config] # plugin specific configuration (see plugin documentation)
      name             = "my-linux-asg"                # AWS Autoscaling Group name
      profile          = "default"                     # optional, default is 'default'
      config_file      = "/home/user/.aws/config"      # optional, default is '~/.aws/config'
      credentials_file = "/home/user/.aws/credentials" # optional, default is '~/.aws/credentials'

    [runners.autoscaler.connector_config]
      username          = "ec2-user"
      use_external_addr = true

    [[runners.autoscaler.policy]]
      idle_count = 5
      idle_time = "20m0s"
```

### インスタンスあたり5つのジョブと無制限の使用 {#five-jobs-per-instance-with-unlimited-uses}

前提要件:

- 少なくとも`git`とGitLab RunnerがインストールされたAMI。
- スケーリングポリシーが`none`に設定されたAWSオートスケーリンググループ。Runnerがスケーリングを処理します。
- [正しい権限](https://gitlab.com/gitlab-org/fleeting/plugins/aws#recommended-iam-policy)を持つIAMポリシー。

この設定は以下をサポートします。

- 各インスタンスの容量`5`。
- 無制限の使用回数。
- アイドルスケール`5`。
- アイドル時間: 20分。
- インスタンスの最大数`10`。

インスタンスあたりの容量を`5`に設定し、使用回数を無制限にすると、各インスタンスはインスタンスのライフタイムを通じて5つのジョブを同時に実行します。

アイドルスケールが`5`で、インスタンスのアイドル容量が`5`の場合、使用中の容量が5を下回るたびに、1つのアイドルインスタンスが作成されます。アイドルインスタンスは、少なくとも20分間は残ります。

これらの環境で実行されるジョブは、ジョブ間の分離がほとんどなく、各ジョブが別のジョブのパフォーマンスに影響を与える可能性があるため、**信頼**できる必要があります。

Runnerの`concurrent`フィールドは50 (インスタンスの最大数 * インスタンスあたりの容量) に設定されています。

```toml
concurrent = 50

[[runners]]
  name = "instance autoscaler example"
  url = "https://gitlab.com"
  token = "<token>"
  shell = "sh"

  executor = "instance"

  # Autoscaler config
  [runners.autoscaler]
    plugin = "aws" # in GitLab 16.11 and later, ensure you run `gitlab-runner fleeting install` to automatically install the plugin

    # in GitLab 16.10 and earlier, manually install the plugin and use:
    # plugin = "fleeting-plugin-aws"

    capacity_per_instance = 5
    max_use_count = 0
    max_instances = 10

    [runners.autoscaler.plugin_config] # plugin specific configuration (see plugin documentation)
      name             = "my-windows-asg"              # AWS Autoscaling Group name
      profile          = "default"                     # optional, default is 'default'
      config_file      = "/home/user/.aws/config"      # optional, default is '~/.aws/config'
      credentials_file = "/home/user/.aws/credentials" # optional, default is '~/.aws/credentials'

    [runners.autoscaler.connector_config]
      username          = "Administrator"
      timeout           = "5m0s"
      use_external_addr = true

    [[runners.autoscaler.policy]]
      idle_count = 5
      idle_time = "20m0s"
```

### インスタンスあたり2つのジョブ、無制限の使用、EC2 Macインスタンスでのネストされた仮想化 {#two-jobs-per-instance-unlimited-uses-nested-virtualization-on-ec2-mac-instances}

前提要件:

- [ネスティング](https://gitlab.com/gitlab-org/fleeting/nesting)と[Tart](https://github.com/cirruslabs/tart)がインストールされたApple Silicon AMI。
- Runnerが使用するTart VMイメージ。VMイメージは、ジョブの`image`キーワードによって指定されます。VMイメージには、少なくとも`git`とGitLab Runnerがインストールされている必要があります。
- AWSオートスケーリンググループ。スケーリングポリシーには`none`を使用します。Runnerがスケーリングを処理するためです。MacOSのASGを設定する方法については、[EC2 Macインスタンスのオートスケーリングの実装](https://aws.amazon.com/blogs/compute/implementing-autoscaling-for-ec2-mac-instances/)を参照してください。
- [正しい権限](https://gitlab.com/gitlab-org/fleeting/plugins/aws#recommended-iam-policy)を持つIAMポリシー。

この設定は以下をサポートします。

- 各インスタンスの容量`2`。
- 無制限の使用回数。
- 分離されたジョブをサポートするためのネストされた仮想化。ネストされた仮想化は、[ネスティング](https://gitlab.com/gitlab-org/fleeting/nesting)がインストールされたApple Siliconインスタンスでのみ使用できます。
- アイドルスケール`5`。
- アイドル時間: 20分。
- インスタンスの最大数`10`。

各インスタンスの容量が`2`で、使用回数が無制限の場合、各インスタンスはインスタンスのライフタイム中に2つのジョブを同時に実行します。

アイドルスケールが`2`の場合、使用中の容量が`2`を下回るたびに、1つのアイドルインスタンスが作成されます。アイドルインスタンスは、少なくとも24時間は残ります。この時間枠は、AWS MacOSインスタンスホストの24時間の最小割り当て期間によるものです。

この環境で実行されるジョブは、各ジョブのネストされた仮想化に[ネスティング](https://gitlab.com/gitlab-org/fleeting/nesting)が使用されるため、信頼する必要はありません。これは、Apple Siliconインスタンスでのみ機能します。

Runnerの`concurrent`フィールドは8 (インスタンスの最大数 * インスタンスあたりの容量) に設定されています。

```toml
concurrent = 8

[[runners]]
  name = "macos applesilicon autoscaler example"
  url = "https://gitlab.com"
  token = "<token>"
  executor = "instance"

  [runners.instance]
    allowed_images = ["*"] # allow any nesting image

  [runners.autoscaler]
    capacity_per_instance = 2 # AppleSilicon can only support 2 VMs per host
    max_use_count = 0
    max_instances = 4

    plugin = "aws" # in GitLab 16.11 and later, ensure you run `gitlab-runner fleeting install` to automatically install the plugin

    # in GitLab 16.10 and earlier, manually install the plugin and use:
    # plugin = "fleeting-plugin-aws"

    [[runners.autoscaler.policy]]
      idle_count = 2
      idle_time  = "24h" # AWS's MacOS instances

    [runners.autoscaler.connector_config]
      username = "ec2-user"
      key_path = "macos-key.pem"
      timeout  = "1h" # connecting to a MacOS instance can take some time, as they can be slow to provision

    [runners.autoscaler.plugin_config]
      name = "mac2metal"
      region = "us-west-2"

    [runners.autoscaler.vm_isolation]
      enabled = true
      nesting_host = "unix:///Users/ec2-user/Library/Application Support/nesting.sock"

    [runners.autoscaler.vm_isolation.connector_config]
      username = "nested-vm-username"
      password = "nested-vm-password"
      timeout  = "20m"
```

## Google Cloudインスタンスグループ設定の例 {#google-cloud-instance-group-configuration-examples}

### Google Cloudインスタンスグループを使用したインスタンスごとのジョブ数: 1 {#one-job-per-instance-using-a-google-cloud-instance-group}

前提要件:

- 少なくとも`git`とGitLab Runnerがインストールされたカスタムイメージ。
- オートスケールモードが`do not autoscale`に設定されているGoogle Cloudインスタンスグループ。Runnerがスケーリングを処理します。
- [正しい権限](https://gitlab.com/gitlab-org/fleeting/plugins/googlecloud#required-permissions)を持つIAMポリシー。GKEクラスターにRunnerをデプロイする場合は、KubernetesサービスアカウントとGCPサービスアカウントの間にIAMバインディングを追加できます。`credentials_file`を持つキーファイルを使用する代わりに、`iam.workloadIdentityUser`ロールでこのバインディングを追加して、GCPに認証できます。

この設定は以下をサポートします。

- インスタンスあたりの容量: 1
- 使用回数: 1
- アイドルスケール: 5
- アイドル時間: 20分
- インスタンスの最大数: 10

容量と使用回数が両方とも`1`に設定されている場合、各ジョブには、他のジョブの影響を受けないセキュアな一時的なインスタンスが与えられます。ジョブが完了すると、ジョブが実行されたインスタンスはすぐに削除されます。

アイドルスケールが`5`に設定されている場合、Runnerは将来の需要に備えて5つのインスタンスを使用可能な状態に保ちます (インスタンスあたりの容量が1であるため)。これらのインスタンスは、少なくとも20分間は保持されます。

Runnerの`concurrent`フィールドは10 (インスタンスの最大数 * インスタンスあたりの容量) に設定されます。

```toml
concurrent = 10

[[runners]]
  name = "instance autoscaler example"
  url = "https://gitlab.com"
  token = "<token>"
  shell = "sh"

  executor = "instance"

  # Autoscaler config
  [runners.autoscaler]
    plugin = "googlecloud" # for >= 16.11, ensure you run `gitlab-runner fleeting install` to automatically install the plugin

    # for versions < 17.0, manually install the plugin and use:
    # plugin = "fleeting-plugin-googlecompute"

    capacity_per_instance = 1
    max_use_count = 1
    max_instances = 10

    [runners.autoscaler.plugin_config] # plugin specific configuration (see plugin documentation)
      name             = "my-linux-instance-group" # Google Cloud Instance Group name
      project          = "my-gcp-project"
      zone             = "europe-west1-c"
      credentials_file = "/home/user/.config/gcloud/application_default_credentials.json" # optional, default is '~/.config/gcloud/application_default_credentials.json'

    [runners.autoscaler.connector_config]
      username          = "runner"
      use_external_addr = true

    [[runners.autoscaler.policy]]
      idle_count = 5
      idle_time = "20m0s"
```

### Google Cloudインスタンスグループを使用したインスタンスあたり5つのジョブ、無制限の使用 {#five-jobs-per-instance-unlimited-uses-using-google-cloud-instance-group}

前提要件:

- 少なくとも`git`とGitLab Runnerがインストールされたカスタムイメージ。
- インスタンスグループ。Runnerがスケーリングを処理するため、\[オートスケーリングモード] で \[オートスケールしない] を選択します。
- [正しい権限](https://gitlab.com/gitlab-org/fleeting/plugins/googlecloud#required-permissions)を持つIAMポリシー。

この設定は以下をサポートします。

- インスタンスあたりの容量: 5
- 無制限の使用回数
- アイドルスケール: 5
- アイドル時間: 20分
- インスタンスの最大数: 10

容量が`5`に設定され、使用回数が無制限の場合、各インスタンスはインスタンスのライフタイム中に5つのジョブを同時に実行します。

これらの環境で実行されるジョブは、ジョブ間の分離がほとんどなく、各ジョブが別のジョブのパフォーマンスに影響を与える可能性があるため、**信頼**できる必要があります。

アイドルスケールが`5`の場合、使用中の容量が`5`を下回るたびに、1つのアイドルインスタンスが作成されます。アイドルインスタンスは、少なくとも20分間は保持されます。

Runnerの`concurrent`フィールドは50 (インスタンスの最大数 * インスタンスあたりの容量) に設定されます。

```toml
concurrent = 50

[[runners]]
  name = "instance autoscaler example"
  url = "https://gitlab.com"
  token = "<token>"
  shell = "sh"

  executor = "instance"

  # Autoscaler config
  [runners.autoscaler]
    plugin = "googlecloud" # for >= 16.11, ensure you run `gitlab-runner fleeting install` to automatically install the plugin

    # for versions < 17.0, manually install the plugin and use:
    # plugin = "fleeting-plugin-googlecompute"

    capacity_per_instance = 5
    max_use_count = 0
    max_instances = 10

    [runners.autoscaler.plugin_config] # plugin specific configuration (see plugin documentation)
      name             = "my-windows-instance-group" # Google Cloud Instance Group name
      project          = "my-gcp-project"
      zone             = "europe-west1-c"
      credentials_file = "/home/user/.config/gcloud/application_default_credentials.json" # optional, default is '~/.config/gcloud/application_default_credentials.json'

    [runners.autoscaler.connector_config]
      username          = "Administrator"
      timeout           = "5m0s"
      use_external_addr = true

    [[runners.autoscaler.policy]]
      idle_count = 5
      idle_time = "20m0s"
```

## Azureスケールセット設定の例 {#azure-scale-set-configuration-examples}

### Azureスケールセットを使用したインスタンスごとのジョブ数: 1 {#one-job-per-instance-using-a-azure-scale-set}

前提要件:

- 少なくとも`git`とGitLab Runnerがインストールされたカスタムイメージ。
- オートスケールモードが`manual`に設定されているAzureスケールセット。Runnerがスケーリングを処理します。

この設定は以下をサポートします。

- インスタンスあたりの容量: 1
- 使用回数: 1
- アイドルスケール: 5
- アイドル時間: 20分
- インスタンスの最大数: 10

容量と使用回数が両方とも`1`に設定されている場合、各ジョブには、他のジョブの影響を受けないセキュアな一時的なインスタンスが与えられます。ジョブが完了すると、ジョブが実行されたインスタンスはすぐに削除されます。

アイドルスケールが`5`に設定されている場合、Runnerは将来の需要に備えて5つのインスタンスを使用可能な状態に保ちます (インスタンスあたりの容量が1であるため)。これらのインスタンスは、少なくとも20分間は保持されます。

Runnerの`concurrent`フィールドは10 (インスタンスの最大数 * インスタンスあたりの容量) に設定されます。

```toml
concurrent = 10

[[runners]]
  name = "instance autoscaler example"
  url = "https://gitlab.com"
  token = "<token>"
  shell = "sh"

  executor = "instance"

  # Autoscaler config
  [runners.autoscaler]
    plugin = "azure" # for >= 16.11, ensure you run `gitlab-runner fleeting install` to automatically install the plugin

    # for versions < 17.0, manually install the plugin and use:
    # plugin = "fleeting-plugin-azure"

    capacity_per_instance = 1
    max_use_count = 1
    max_instances = 10

    [runners.autoscaler.plugin_config] # plugin specific configuration (see plugin documentation)
      name                = "my-linux-scale-set" # Azure scale set name
      subscription_id     = "9b3c4602-cde2-4089-bed8-889e5a3e7102"
      resource_group_name = "my-resource-group"

    [runners.autoscaler.connector_config]
      username               = "runner"
      password               = "my-scale-set-static-password"
      use_static_credentials = true
      timeout                = "10m"
      use_external_addr      = true

    [[runners.autoscaler.policy]]
      idle_count = 5
      idle_time  = "20m0s"
```

### Google Cloudインスタンスグループを使用したインスタンスあたり5つのジョブ、無制限の使用 {#five-jobs-per-instance-unlimited-uses-using-google-cloud-instance-group-1}

前提要件:

- 少なくとも`git`とGitLab Runnerがインストールされたカスタムイメージ。
- オートスケールモードが`manual`に設定されているAzureスケールセット。Runnerがスケーリングを処理します。

この設定は以下をサポートします。

- インスタンスあたりの容量: 5
- 無制限の使用回数
- アイドルスケール: 5
- アイドル時間: 20分
- インスタンスの最大数: 10

容量が`5`に設定され、使用回数が無制限の場合、各インスタンスはインスタンスのライフタイム中に5つのジョブを同時に実行します。

これらの環境で実行されるジョブは、ジョブ間の分離がほとんどなく、各ジョブが別のジョブのパフォーマンスに影響を与える可能性があるため、**信頼**できる必要があります。

アイドルスケールが`2`の場合、使用中の容量が`5`を下回るたびに、1つのアイドルインスタンスが作成されます。アイドルインスタンスは、少なくとも20分間は保持されます。

Runnerの`concurrent`フィールドは50 (インスタンスの最大数 * インスタンスあたりの容量) に設定されます。

```toml
concurrent = 50

[[runners]]
  name = "instance autoscaler example"
  url = "https://gitlab.com"
  token = "<token>"
  shell = "sh"

  executor = "instance"

  # Autoscaler config
  [runners.autoscaler]
    plugin = "azure" # for >= 16.11, ensure you run `gitlab-runner fleeting install` to automatically install the plugin

    # for versions < 17.0, manually install the plugin and use:
    # plugin = "fleeting-plugin-azure"

    capacity_per_instance = 5
    max_use_count = 0
    max_instances = 10

    [runners.autoscaler.plugin_config] # plugin specific configuration (see plugin documentation)
      name                = "my-windows-scale-set" # Azure scale set name
      subscription_id     = "9b3c4602-cde2-4089-bed8-889e5a3e7102"
      resource_group_name = "my-resource-group"

    [runners.autoscaler.connector_config]
      username               = "Administrator"
      password               = "my-scale-set-static-password"
      use_static_credentials = true
      timeout                = "10m"
      use_external_addr      = true

    [[runners.autoscaler.policy]]
      idle_count = 5
      idle_time = "20m0s"
```

## トラブルシューティング {#troubleshooting}

インスタンスexecutorの操作中に、次の問題が発生する可能性があります。

### `sh: 1: eval: Running on ip-x.x.x.x via runner-host...n: not found` {#sh-1-eval-running-on-ip-xxxx-via-runner-hostn-not-found}

このエラーは通常、準備ステップで`eval`コマンドが失敗した場合に発生します。このエラーを解決するには、`bash` Shellに切り替え、[機能フラグ](../configuration/feature-flags.md) `FF_USE_NEW_BASH_EVAL_STRATEGY`を有効にします。
