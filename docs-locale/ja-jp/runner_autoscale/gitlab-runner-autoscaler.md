---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: GitLab Runnerインスタンスグループオートスケーラー
---

{{< details >}}

- プラン:Free、Premium、Ultimate
- 提供:GitLab.com、GitLab Self-Managed、GitLab Dedicated

{{< /details >}}

GitLab Runnerインスタンスグループオートスケーラーは、Docker Machineに基づくオートスケール技術の後継です。GitLab Runnerインスタンスグループのオートスケールソリューションのコンポーネントは次のとおりです。

- taskscaler:オートスケールのロジック、簿記を管理し、クラウドプロバイダーのインスタンスのオートスケールグループを使用するRunnerインスタンスのフリートを作成します。
- [フリート](../fleet_scaling/fleeting.md):クラウドプロバイダーの仮想マシンの抽象化。
- クラウドプロバイダープラグイン:ターゲットクラウドプラットフォームへのAPIコールを処理し、プラグイン開発フレームワークを使用して実装されます。

GitLab Runnerのインスタンスグループオートスケールは、次のように機能します。

1. Runnerマネージャーは、GitLabのジョブを継続的にポーリングします。
1. 応答として、GitLabはジョブのペイロードをRunnerマネージャーに送信します。
1. Runnerマネージャーはパブリッククラウドインフラストラクチャとやり取りして、ジョブを実行するための新しいインスタンスを作成します。
1. Runnerマネージャーは、これらのジョブをオートスケールプール内の利用可能なRunnerに分散します。

![GitLab Next Runnerオートスケールの概要](img/next-runner-autoscaling-overview.png)

## Runnerマネージャーを設定する {#configure-the-runner-manager}

GitLab Runnerインスタンスグループ[オートスケーラー](../runner_autoscale/_index.md#configure-the-runner-manager)を使用するには、[Runnerマネージャー](../runner_autoscale/_index.md#configure-the-runner-manager)を設定する必要があります。

1. Runnerマネージャーをホストするインスタンスを作成します。これは、スポットインスタンス（AWS）またはスポット仮想マシン（GCPまたはAzure）**であってはなりません**。
1. インスタンスに[GitLab Runner](../install/linux-repository.md)をインストールします。
1. クラウドプロバイダーの認証情報をRunnerマネージャーのホストマシンに追加します。

   {{< alert type="note" >}}

   コンテナ内でRunnerマネージャーをホストできます。GitLab.comおよびGitLab Dedicatedの[ホストされたRunner](https://docs.gitlab.com/ci/runners/)の場合、[Runner](https://docs.gitlab.com/ci/runners/)マネージャーは仮想マシンインスタンスでホストされます。

   {{< /alert >}}

### GitLab Runnerインスタンスグループオートスケーラーの認証情報設定の例 {#example-credentials-configuration-for-gitlab-runner-instance-group-autoscaler}

AWS環境の[Runner](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_use_switch-role-ec2_instance-profiles.html)マネージャーに、[AWSアイデンティティおよびアクセス管理](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_use_switch-role-ec2_instance-profiles.html)（IAM）インスタンスプロファイルを使用できます。AWSでRunnerマネージャーをホストしない場合は、認証情報ファイルを使用できます。

次に例を示します。

``` toml
## credentials_file

[default]
aws_access_key_id=__REDACTED__
aws_secret_access_key=__REDACTED__
```

認証情報ファイルはオプションです。

## サポートされているパブリッククラウドインスタンス {#supported-public-cloud-instances}

パブリッククラウドコンピューティングインスタンスでは、次のオートスケールオプションがサポートされています。

- Amazon Web Services EC2インスタンス
- Google Compute Engine
- Microsoft Azure Virtual Machines

これらのクラウドインスタンスは、GitLab Runner Docker Machineオートスケーラーでもサポートされています。

## サポートされているプラットフォーム {#supported-platforms}

| Executor                   | Linux                                | macOS                                | Windows                              |
|----------------------------|--------------------------------------|--------------------------------------|--------------------------------------|
| インスタンスexecutor          | {{< icon name="check-circle" >}}はい | {{< icon name="check-circle" >}}はい | {{< icon name="check-circle" >}}はい |
| Dockerオートスケーラーexecutor | {{< icon name="check-circle" >}}はい | {{< icon name="dotted-circle" >}}いいえ | {{< icon name="check-circle" >}}はい |
