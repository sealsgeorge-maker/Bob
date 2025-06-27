---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: プロキシの背後でGitLab Runnerを実行する
---

{{< details >}}

- プラン:Free、Premium、Ultimate
- 提供:GitLab.com、GitLab Self-Managed、GitLab Dedicated

{{< /details >}}

このガイドは、プロキシの背後でDocker executorを使用してGitLab Runnerが動作するようにすることを目的としています。

続行する前に、同じマシンに[Docker](https://docs.docker.com/get-started/get-docker/)と[GitLab Runner](../install/_index.md)がインストールされていることを確認してください。

## `cntlm` {#configuring-cntlm}の設定

{{< alert type="note" >}}

認証なしでプロキシを既に使用している場合は、このセクションはオプションであり、すぐに[Dockerの設定](#configuring-docker-for-downloading-images)に進むことができます。`cntlm`の設定は、認証付きのプロキシの背後にいる場合にのみ必要ですが、いずれにしても使用することをお勧めします。

{{< /alert >}}

[`cntlm`](https://github.com/versat/cntlm)は、ローカルプロキシとして使用できるLinuxプロキシであり、プロキシの詳細を手動で追加するのに比べて、次の2つの大きな利点があります。

- 認証情報を変更する必要がある単一のソース
- 認証情報はDocker Runnerからアクセスできません

[`cntlm`をインストール済み](https://www.howtoforge.com/linux-ntlm-authentication-proxy-isa-server-with-cntlm)であると仮定して、最初にそれを設定する必要があります。

### `cntlm``docker0`インターフェースをリッスンするように {#make-cntlm-listen-to-the-docker0-interface}

セキュリティを強化し、インターネットから保護するために、`cntlm`を`docker0`インターフェースでリッスンするようにバインドします。これには、コンテナが到達できるIPアドレスがあります。Dockerホスト上の`cntlm`にこのアドレスのみにバインドするように指示すると、Dockerコンテナはそれに到達できますが、外部の世界はできません。

1. Dockerが使用しているIPを見つけます:

   ```shell
   ip -4 -oneline addr show dev docker0
   ```

   IPアドレスは通常`172.17.0.1`です。これを`docker0_interface_ip`と呼びましょう。

1. `cntlm`の設定ファイル(`/etc/cntlm.conf`)を開きます。ユーザー名、パスワード、ドメイン、プロキシホストを入力し、前の手順で見つけた`Listen` IPアドレスを設定します。次のようになります:

   ```plaintext
   Username     testuser
   Domain       corp-uk
   Password     password
   Proxy        10.0.0.41:8080
   Proxy        10.0.0.42:8080
   Listen       172.17.0.1:3128 # Change to your docker0 interface IP
   ```

1. 変更を保存して、サービスを再起動します:

   ```shell
   sudo systemctl restart cntlm
   ```

## イメージをダウンロードするためのDockerの設定 {#configuring-docker-for-downloading-images}

{{< alert type="note" >}}

以下は、systemdをサポートするOSに適用されます。

{{< /alert >}}

プロキシの使用方法については、[Dockerドキュメント](https://docs.docker.com/engine/daemon/proxy/)を参照してください。

サービスファイルは次のようになります:

```ini
[Service]
Environment="HTTP_PROXY=http://docker0_interface_ip:3128/"
Environment="HTTPS_PROXY=http://docker0_interface_ip:3128/"
```

## GitLab Runnerの設定へのプロキシ変数の追加 {#adding-proxy-variables-to-the-gitlab-runner-configuration}

プロキシ変数はGitLab Runnerの設定にも追加する必要があります。これにより、プロキシの背後からGitLab.comに接続できます。

この操作は、上記のプロキシをDockerサービスに追加するのと同じです:

1. `gitlab-runner`サービス用のsystemdドロップインディレクトリを作成します:

   ```shell
   mkdir /etc/systemd/system/gitlab-runner.service.d
   ```

1. `/etc/systemd/system/gitlab-runner.service.d/http-proxy.conf`環境変数を追加する`HTTP_PROXY`というファイルを作成します:

   ```ini
   [Service]
   Environment="HTTP_PROXY=http://docker0_interface_ip:3128/"
   Environment="HTTPS_PROXY=http://docker0_interface_ip:3128/"
   ```

   GitLab RunnerをGitLab Self-Managedインスタンスのような内部URLに接続するには、`NO_PROXY`環境変数の値を設定します。

   ```ini
   [Service]
   Environment="HTTP_PROXY=http://docker0_interface_ip:3128/"
   Environment="HTTPS_PROXY=http://docker0_interface_ip:3128/"
   Environment="NO_PROXY=gitlab.example.com"
   ```

1. ファイルを保存し、変更をフラッシュします:

   ```shell
   systemctl daemon-reload
   ```

1. GitLab Runnerを再起動します:

   ```shell
   sudo systemctl restart gitlab-runner
   ```

1. 設定が読み込まれたことを確認します:

   ```shell
   systemctl show --property=Environment gitlab-runner
   ```

   次のように表示されます:

   ```ini
   Environment=HTTP_PROXY=http://docker0_interface_ip:3128/ HTTPS_PROXY=http://docker0_interface_ip:3128/
   ```

## Dockerコンテナへのプロキシの追加 {#adding-the-proxy-to-the-docker-containers}

[Runnerを登録](../register/_index.md)した後、プロキシ設定をDockerコンテナに伝播させることができます (たとえば、`git clone`など)。

これを行うには、`/etc/gitlab-runner/config.toml`を編集し、次の内容を`[[runners]]`セクションに追加する必要があります:

```toml
pre_get_sources_script = "git config --global http.proxy $HTTP_PROXY; git config --global https.proxy $HTTPS_PROXY"
environment = ["https_proxy=http://docker0_interface_ip:3128", "http_proxy=http://docker0_interface_ip:3128", "HTTPS_PROXY=docker0_interface_ip:3128", "HTTP_PROXY=docker0_interface_ip:3128"]
```

ここで、`docker0_interface_ip`は`docker0`インターフェースのIPアドレスです。

{{< alert type="note" >}}

この例では、特定のプログラムが`HTTP_PROXY`を想定し、他のプログラムが`http_proxy`を想定しているため、小文字と大文字の両方の変数を設定しています。残念ながら、これらの種類の環境変数には[標準](https://unix.stackexchange.com/questions/212894/whats-the-right-format-for-the-http-proxy-environment-variable-caps-or-no-ca#212972)はありません。

{{< /alert >}}

## `dind`サービス使用時のプロキシ設定 {#proxy-settings-when-using-dind-service}

[Docker-in-Docker executor](https://docs.gitlab.com/ci/docker/using_docker_build/#use-docker-in-docker)(`dind`)を使用する場合、`NO_PROXY`環境変数で`docker:2375,docker:2376`を指定する必要がある場合があります。ポートは必須です。そうしないと、`docker push`がブロックされます。

`dind`からの`dockerd`とローカルの`docker`クライアント間の通信(<https://hub.docker.com/_/docker/>で説明されているように)は、rootのDocker設定に保持されているプロキシ変数を使用します。

これを設定するには、プロキシの完全な設定を含めるように`/root/.docker/config.json`を編集する必要があります。次に例を示します。

```json
{
    "proxies": {
        "default": {
            "httpProxy": "http://proxy:8080",
            "httpsProxy": "http://proxy:8080",
            "noProxy": "docker:2375,docker:2376"
        }
    }
}
```

設定をDocker executorのコンテナに渡すには、`$HOME/.docker/config.json`もコンテナ内に作成する必要があります。これは、たとえば、`.gitlab-ci.yml`の`before_script`としてスクリプト型にすることができます。

```yaml
before_script:
  - mkdir -p $HOME/.docker/
  - 'echo "{ \"proxies\": { \"default\": { \"httpProxy\": \"$HTTP_PROXY\", \"httpsProxy\": \"$HTTPS_PROXY\", \"noProxy\": \"$NO_PROXY\" } } }" > $HOME/.docker/config.json'
```

または、影響を受ける`gitlab-runner`の設定(`/etc/gitlab-runner/config.toml`)で、

```toml
[[runners]]
  pre_build_script = "mkdir -p $HOME/.docker/ && echo \"{ \\\"proxies\\\": { \\\"default\\\": { \\\"httpProxy\\\": \\\"$HTTP_PROXY\\\", \\\"httpsProxy\\\": \\\"$HTTPS_PROXY\\\", \\\"noProxy\\\": \\\"$NO_PROXY\\\" } } }\" > $HOME/.docker/config.json"
```

{{< alert type="note" >}}

TOMLファイル内の単一の文字列として指定されたShellでJSONファイルを作成するため、追加の`"`エスケープレベルが必要です。これはYAMLではないため、`:`をエスケープしないでください。

{{< /alert >}}

`NO_PROXY`リストを拡張する必要がある場合、ワイルドカード`*`はサフィックスに対してのみ機能し、プレフィックスまたはCIDR表記に対しては機能しません。詳細については、<https://github.com/moby/moby/issues/9145>と<https://unix.stackexchange.com/questions/23452/set-a-network-range-in-the-no-proxy-environment-variable>を参照してください。

## レート制限されたリクエストの処理 {#handling-rate-limited-requests}

GitLabインスタンスは、不正使用を防ぐために、APIリクエストに対するレート制限があるリバースプロキシの背後にある可能性があります。GitLab Runnerは複数のAPIリクエストを送信し、これらのレート制限を超える可能性があります。

その結果、GitLab Runnerは、次のロジックでレート制限されたシナリオを処理します:

1. **429 - TooManyRequests**のレスポンスコードが受信されました。
1. レスポンスヘッダーで`RateLimit-ResetTime`ヘッダーがチェックされます。`RateLimit-ResetTime`ヘッダーには、`Wed, 21 Oct 2015 07:28:00 GMT`のような有効な**HTTP Date (RFC1123)**である値が必要です。
   - ヘッダーが存在し、有効な値がある場合、Runnerは指定された時間まで待機し、別のリクエストを発行します。
   - ヘッダーが存在するが、有効な日付でない場合、**1分**のフォールバックが使用されます。
   - ヘッダーが存在しない場合、追加のアクションは実行されず、レスポンスエラーが返されます。
1. 上記のプロセスが5回繰り返され、`gave up due to rate limit`エラーが返されます。

{{< alert type="note" >}}

すべてのヘッダーキーは[`http.CanonicalHeaderKey`](https://pkg.go.dev/net/http#CanonicalHeaderKey)関数を通して実行されるため、ヘッダー`RateLimit-ResetTime`は大文字と小文字を区別しません。

{{< /alert >}}
