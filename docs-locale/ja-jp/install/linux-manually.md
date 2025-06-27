---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: GNU/LinuxにGitLab Runnerを手動でインストールする
---

{{< details >}}

- プラン:Free、Premium、Ultimate
- 製品:GitLab.com、GitLab Self-Managed、GitLab Dedicated

{{< /details >}}

GitLab Runnerは、`deb`パッケージ、`rpm`パッケージ、またはバイナリファイルを使用して手動でインストールできます。この方法は、以下の状況で最後の手段として使用してください。

- GitLab Runnerをインストールするために[deb/rpmリポジトリ](linux-repository.md)を使用できない場合
- ご使用のGNU/Linux OSがサポートされていない場合

[Docker executor](../executors/docker.md)を使用する場合は、GitLab Runnerを使用する前に[Dockerをインストール](https://docs.docker.com/engine/install/centos/#install-docker-ce)する必要があります。

[FAQ](../faq/_index.md)セクションを参照してください。このセクションでは、GitLab Runnerでの最も一般的ないくつかの問題を説明しています。

## deb/rpmパッケージを使用する

`deb`パッケージまたは`rpm`パッケージを使用して、GitLab Runnerをダウンロードしてインストールできます。

### ダウンロード

システムに対応するパッケージをダウンロードするには、次の手順に従います。

1. 最新のファイル名とオプションを<https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/index.html>で確認します。
1. パッケージマネージャーまたはアーキテクチャに対応するRunner-helperバージョンをダウンロードします。
1. GitLab Runner breeding edgeリリースの[その他のタグ付きリリースのダウンロード](bleeding-edge.md#download-any-other-tagged-release)に関するドキュメントの説明に従って、バージョンを選択し、バイナリをダウンロードします。

たとえば、DebianまたはUbuntuの場合は次のようになります。

```shell
# Replace ${arch} with any of the supported architectures, e.g. amd64, arm, arm64
# A full list of architectures can be found here https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/index.html
curl -LJO "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/deb/gitlab-runner-helper-images.deb"
curl -LJO "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/deb/gitlab-runner_${arch}.deb"
```

たとえば、CentOSまたはRed Hat Enterprise Linuxの場合は次のようになります。

```shell
# Replace ${arch} with any of the supported architectures, e.g. amd64, arm, arm64
# A full list of architectures can be found here https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/index.html
curl -LJO "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/rpm/gitlab-runner-helper-images.rpm"
curl -LJO "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/rpm/gitlab-runner_${arch}.rpm"
```

たとえば、RHEL上の[FIPS準拠のGitLab Runner](_index.md#fips-compliant-gitlab-runner)の場合は次のようになります。

```shell
# Currently only amd64 is a supported arch
# The FIPS compliant GitLab Runner version continues to include the helper images in one package.
# A full list of architectures can be found here https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/index.html
curl -LJO "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/rpm/gitlab-runner_amd64-fips.rpm"
```

### インストール

1. ご使用のシステムに対応するパッケージを次のようにインストールします。

   たとえば、DebianまたはUbuntuの場合は次のようになります。

   ```shell
   dpkg -i gitlab-runner-helper-images.deb gitlab-runner_<arch>.deb
   ```

   たとえば、CentOSまたはRed Hat Enterprise Linuxの場合は次のようになります。

   ```shell
   dnf install -y gitlab-runner-helper-images.rpm gitlab-runner_<arch>.rpm
   ```

1. [Runnerを登録します](../register/_index.md)

### アップグレード

ご使用のシステムに対応する最新パッケージをダウンロードし、次のようにアップグレードします:

たとえば、DebianまたはUbuntuの場合は次のようになります。

```shell
dpkg -i gitlab-runner_<arch>.deb
```

たとえば、CentOSまたはRed Hat Enterprise Linuxの場合は次のようになります。

```shell
dnf install -y gitlab-runner-helper-images.rpm gitlab-runner_<arch>.rpm
```

## バイナリファイルを使用する

バイナリファイルを使用して、GitLab Runnerをダウンロードしてインストールできます。

### インストール

{{< alert type="warning" >}}

GitLab Runner 10でこの実行可能ファイルの名前が`gitlab-runner`に変更されました。

{{< /alert >}}

1. ご使用のシステムに対応するバイナリのいずれかをダウンロードします。

   ```shell
   # Linux x86-64
   sudo curl -L --output /usr/local/bin/gitlab-runner "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/binaries/gitlab-runner-linux-amd64"

   # Linux x86
   sudo curl -L --output /usr/local/bin/gitlab-runner "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/binaries/gitlab-runner-linux-386"

   # Linux arm
   sudo curl -L --output /usr/local/bin/gitlab-runner "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/binaries/gitlab-runner-linux-arm"

   # Linux arm64
   sudo curl -L --output /usr/local/bin/gitlab-runner "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/binaries/gitlab-runner-linux-arm64"

   # Linux s390x
   sudo curl -L --output /usr/local/bin/gitlab-runner "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/binaries/gitlab-runner-linux-s390x"

   # Linux ppc64le
   sudo curl -L --output /usr/local/bin/gitlab-runner "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/binaries/gitlab-runner-linux-ppc64le"

   # Linux riscv64
   sudo curl -L --output /usr/local/bin/gitlab-runner "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/binaries/gitlab-runner-linux-riscv64"

   # Linux x86-64 FIPS Compliant
   sudo curl -L --output /usr/local/bin/gitlab-runner "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/binaries/gitlab-runner-linux-amd64-fips"
   ```

   [Bleeding Edge - その他のタグ付きリリースをダウンロードする](bleeding-edge.md#download-any-other-tagged-release)の説明に従って、利用可能なすべてのバージョンのバイナリをダウンロードできます。

1. 実行のための権限を付与します。

   ```shell
   sudo chmod +x /usr/local/bin/gitlab-runner
   ```

1. GitLab CIユーザーを作成します。

   ```shell
   sudo useradd --comment 'GitLab Runner' --create-home gitlab-runner --shell /bin/bash
   ```

1. インストールしてサービスとして実行します。

   ```shell
   sudo gitlab-runner install --user=gitlab-runner --working-directory=/home/gitlab-runner
   sudo gitlab-runner start
   ```

   rootの`$PATH`に`/usr/local/bin/`があることを確認してください。ない場合は、`command not found`エラーが発生する可能性があります。または、`gitlab-runner`を`/usr/bin/`のような別の場所にインストールすることもできます。

1. [Runnerを登録します](../register/_index.md)

{{< alert type="note" >}}

`gitlab-runner`がインストールされ、サービスとして実行されている場合、これはrootとして実行されますが、`install`コマンドで指定されたユーザーとしてジョブを実行します。つまり、キャッシュやアーティファクトなどの一部のジョブ機能は`/usr/local/bin/gitlab-runner`コマンドを実行する必要があります。したがって、ジョブ実行ユーザーが実行可能ファイルにアクセスできる必要があります。

{{< /alert >}}

### アップグレード

1. サービスを停止します（以前と同様に、管理者権限でのコマンドプロンプトが必要です）。

   ```shell
   sudo gitlab-runner stop
   ```

1. GitLab Runner実行可能ファイルを置き換えるバイナリをダウンロードします。例:

   ```shell
   sudo curl -L --output /usr/local/bin/gitlab-runner "https://s3.dualstack.us-east-1.amazonaws.com/gitlab-runner-downloads/latest/binaries/gitlab-runner-linux-amd64"
   ```

   [Bleeding Edge - その他のタグ付きリリースをダウンロードする](bleeding-edge.md#download-any-other-tagged-release)の説明に従って、利用可能なすべてのバージョンのバイナリをダウンロードできます。

1. 実行のための権限を付与します。

   ```shell
   sudo chmod +x /usr/local/bin/gitlab-runner
   ```

1. サービスを開始します。

   ```shell
   sudo gitlab-runner start
   ```
