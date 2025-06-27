---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: GitLab Runnerのシステムサービス
---

{{< details >}}

- プラン:Free、Premium、Ultimate
- 提供:GitLab.com、GitLab Self-Managed、GitLab Dedicated

{{< /details >}}

GitLab Runnerは、基盤となるOSを検出し、最終的にinitシステムに基づいてサービスファイルをインストールするために、[Go `service`ライブラリ](https://github.com/kardianos/service)を使用します。

{{< alert type="note" >}}

パッケージ`service`は、プログラムをサービス(デーモン)としてインストール、アンインストール、開始、停止、および実行します。Windows XP+、Linux (systemd、Upstart、およびSystem V)、およびmacOS (`launchd`) がサポートされています。

{{< /alert >}}

GitLab Runner[をインストール](../install/_index.md)すると、サービスファイルが自動的に作成されます。

- **systemd**: `/etc/systemd/system/gitlab-runner.service`
- **Upstart**: `/etc/init/gitlab-runner`

## カスタム環境変数の設定 {#setting-custom-environment-variables}

カスタム環境変数を使用してGitLab Runnerを実行できます。たとえば、Runnerの環境で`GOOGLE_APPLICATION_CREDENTIALS`を定義するとします。この操作は、Runnerによって実行されるすべてのジョブに自動的に追加される変数を定義する[`environment`設定](advanced-configuration.md#the-runners-section)とは異なります。

### systemdのカスタマイズ {#customizing-systemd}

systemdを使用するRunnerの場合は、エクスポートする変数ごとに1つの`Environment=key=value`行を使用して`/etc/systemd/system/gitlab-runner.service.d/env.conf`を作成します。

以下に例を示します。

```toml
[Service]
Environment=GOOGLE_APPLICATION_CREDENTIALS=/etc/gitlab-runner/gce-credentials.json
```

次に、設定をリロードします。

```shell
systemctl daemon-reload
systemctl restart gitlab-runner.service
```

### Upstartのカスタマイズ {#customizing-upstart}

Upstartを使用するRunnerの場合は、`/etc/init/gitlab-runner.override`を作成し、必要な変数をエクスポートします。

以下に例を示します。

```shell
export GOOGLE_APPLICATION_CREDENTIALS="/etc/gitlab-runner/gce-credentials.json"
```

これを有効にするには、Runnerを再起動します。

## デフォルトの停止動作のオーバーライド {#overriding-default-stopping-behavior}

場合によっては、サービスのデフォルトの動作をオーバーライドしたいことがあります。

たとえば、GitLab Runnerをアップグレードする場合は、実行中のすべてのジョブが完了するまできちんと停止する必要があります。ただし、systemd、Upstart、またはその他のサービスは、気付かなくてもプロセスをすぐに再起動する可能性があります。

そのため、GitLab Runnerをアップグレードすると、インストールスクリプトは、おそらくその時点で新しいジョブを処理していたRunnerプロセスを強制終了して再起動します。

### systemdのオーバーライド {#overriding-systemd}

systemdを使用するRunnerの場合は、次の内容で`/etc/systemd/system/gitlab-runner.service.d/kill.conf`を作成します。

```toml
[Service]
TimeoutStopSec=7200
KillSignal=SIGQUIT
```

これらの2つの設定をsystemdユニット構成に追加したら、Runnerを停止できます。Runnerが停止すると、systemdは`SIGQUIT`を強制終了シグナルとして使用してプロセスを停止します。さらに、停止コマンドに2時間のタイムアウトが設定されています。このタイムアウト前にジョブが正常に終了しない場合、systemdは`SIGKILL`を使用してプロセスを強制終了します。

### Upstartのオーバーライド {#overriding-upstart}

Upstartを使用するRunnerの場合は、次の内容で`/etc/init/gitlab-runner.override`を作成します。

```shell
kill signal SIGQUIT
kill timeout 7200
```

これらの2つの設定をUpstartユニット構成に追加したら、Runnerを停止できます。Upstartは上記systemdと同じことを行います。
