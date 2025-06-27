---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: ジョブの実行を高速化
---

{{< details >}}

- プラン:Free、Premium、Ultimateプラン
- 提供:GitLab.com、GitLab Self-Managed、GitLab Dedicated

{{< /details >}}

イメージと依存関係をキャッシュすることで、ジョブのパフォーマンスを向上できます。

## コンテナのプロキシを使用する {#use-a-proxy-for-containers}

以下を使用すると、Dockerイメージをダウンロードする時間を短縮できます。

- GitLab依存プロキシ、または
- DockerHubレジストリのミラー
- その他のオープンソースソリューション

### GitLab依存プロキシ {#gitlab-dependency-proxy}

コンテナイメージへのアクセスをより迅速に行うために、[依存プロキシを使用](https://docs.gitlab.com/user/packages/dependency_proxy/)してコンテナイメージをプロキシできます。

### Docker Hubレジストリのミラー {#docker-hub-registry-mirror}

Docker Hubをミラーリングすることで、ジョブがコンテナイメージにアクセスする時間を短縮することもできます。これにより、[レジストリがプルスルーキャッシュ](https://docs.docker.com/docker-hub/image-library/mirror/)になります。ジョブの実行をスピードアップするだけでなく、ミラーリングにより、インフラストラクチャのDocker Hubの停止およびDocker Hubのレート制限に対する耐性を高めることができます。

Dockerデーモンが[ミラーを使用するように構成されている](https://docs.docker.com/docker-hub/image-library/mirror/#configure-the-docker-daemon)場合、ミラーの実行中のインスタンスでイメージが自動的にチェックされます。利用できない場合は、パブリックDockerレジストリからイメージをプルし、ローカルに保存してからユーザーに返します。

同じイメージに対する次のリクエストは、ローカルレジストリからプルされます。

その仕組みの詳細については、[こちら](https://docs.docker.com/docker-hub/image-library/mirror/#configure-the-docker-daemon)をご覧ください。

#### Docker Hubレジストリのミラーを使用する {#use-a-docker-hub-registry-mirror}

Docker Hubレジストリのミラーを作成するには:

1. プロキシコンテナレジストリが実行される専用マシンにログインします。
1. [Docker Engine](https://docs.docker.com/get-started/get-docker/)がそのマシンにインストールされていることを確認してください。
1. 新しいコンテナレジストリを作成します:

   ```shell
   docker run -d -p 6000:5000 \
       -e REGISTRY_PROXY_REMOTEURL=https://registry-1.docker.io \
       --restart always \
       --name registry registry:2
   ```

   ポート番号（`6000`）を変更して、別のポートでレジストリを公開できます。これにより、`http`でサーバーが起動します。TLS(`https`)を有効にする場合は、[公式ドキュメント](https://distribution.github.io/distribution/about/configuration/#tls)に従ってください。

1. サーバーのIPアドレスを確認します:

   ```shell
   hostname --ip-address
   ```

   プライベートネットワークのIPアドレスを選択する必要があります。通常、プライベートネットワークは、DigitalOcean、AWS、Azureなどの単一プロバイダー上のマシン間の内部通信に最適なソリューションです。通常、プライベートネットワークで転送されるデータは、月間帯域幅制限には適用されません。

Docker Hubレジストリは、`MY_REGISTRY_IP:6000`からアクセスできます。

新しいレジストリサーバーを使用するように[`config.toml`を設定](../configuration/autoscale.md#distributed-container-registry-mirroring)できるようになりました。

### その他のオープンソースソリューション {#other-open-source-solutions}

- [`rpardini/docker-registry-proxy`](https://github.com/rpardini/docker-registry-proxy)は、GitLabコンテナレジストリを含む、ほとんどのコンテナレジストリをローカルでプロキシできます。

## 分散キャッシュを使用する {#use-a-distributed-cache}

分散[キャッシュ](https://docs.gitlab.com/ci/yaml/#cache)を使用すると、言語の依存関係をダウンロードする時間を短縮できます。

分散キャッシュを指定するには、キャッシュサーバーを設定してから、[そのキャッシュサーバーを使用するようにRunnerを構成](../configuration/advanced-configuration.md#the-runnerscache-section)します。

オートスケールを使用している場合は、分散Runnerの[キャッシュ機能](../configuration/autoscale.md#distributed-runners-caching)について詳しくご覧ください。

次のキャッシュサーバーがサポートされています。

- [AWS S3](#use-aws-s3)
- [MinIO](#use-minio)、またはその他のS3互換キャッシュサーバー
- [Google Cloud Storage](#use-google-cloud-storage)
- [Azure Blob Storage](#use-azure-blob-storage)

GitLab CI/CDの[キャッシュの依存関係とベストプラクティス](https://docs.gitlab.com/ci/caching/)について詳しくご覧ください。

### AWS S3を使用する {#use-aws-s3}

分散キャッシュとしてAWS S3を使用するには、[S3の場所を指すようにRunnerの`config.toml`ファイルを編集](../configuration/advanced-configuration.md#the-runnerscaches3-section)し、接続するための認証情報を提供します。RunnerにS3エンドポイントへのネットワークパスがあることを確認してください。

NATゲートウェイを備えたプライベートサブネットを使用している場合は、データ転送のコストを削減するために、S3 VPCエンドポイントを有効にできます。

### MinIOを使用する {#use-minio}

AWS S3を使用する代わりに、独自のキャッシュストレージを作成できます。

1. キャッシュサーバーが実行される専用マシンにログインします。
1. [Docker Engine](https://docs.docker.com/get-started/get-docker/)がそのマシンにインストールされていることを確認してください。
1. [MinIO](https://min.io)を起動します。これは、Goで記述されたシンプルなS3互換サーバーです。

   ```shell
   docker run -d --restart always -p 9005:9000 \
           -v /.minio:/root/.minio -v /export:/export \
           -e "MINIO_ROOT_USER=<minio_root_username>" \
           -e "MINIO_ROOT_PASSWORD=<minio_root_password>" \
           --name minio \
           minio/minio:latest server /export
   ```

   ポート`9005`を変更して、別のポートでキャッシュサーバーを公開できます。

1. サーバーのIPアドレスを確認します:

   ```shell
   hostname --ip-address
   ```

1. キャッシュサーバーは`MY_CACHE_IP:9005`で利用可能になります。
1. Runnerで使用されるバケットを作成します:

   ```shell
   sudo mkdir /export/runner
   ```

   `runner`は、その場合のバケットの名前です。別のバケットを選択した場合は、異なります。すべてのキャッシュは`/export`ディレクトリに保存されます。

1. `MINIO_ROOT_USER`および`MINIO_ROOT_PASSWORD`の値（上記）を、Runnerを構成する際のアクセスキーおよびシークレットキーとして使用します。

新しいキャッシュサーバーを使用するように[`config.toml`を設定](../configuration/autoscale.md#distributed-runners-caching)できるようになりました。

### Google Cloud Storageを使用する {#use-google-cloud-storage}

分散キャッシュとしてGoogle Cloud Platformを使用するには、GCPの場所を指し、接続するための認証情報を提供するように、[Runnerの`config.toml`ファイルを編集](../configuration/advanced-configuration.md#the-runnerscachegcs-section)します。RunnerにGCSエンドポイントへのネットワークパスがあることを確認してください。

### Azure Blob Storageを使用する {#use-azure-blob-storage}

分散キャッシュとしてAzure Blob Storageを使用するには、Azureの場所を指し、接続するための認証情報を提供するように、[Runnerの`config.toml`ファイルを編集](../configuration/advanced-configuration.md#the-runnerscacheazure-section)します。RunnerにAzureエンドポイントへのネットワークパスがあることを確認してください。
