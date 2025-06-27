---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: AWS FargateでのGitLab CIのオートスケール
---

{{< details >}}

- プラン:Free、Premium、Ultimate
- 提供:GitLab.com、GitLab Self-Managed、GitLab Dedicated

{{< /details >}}

{{< alert type="warning" >}}

Fargateドライバーはコミュニティでサポートされています。GitLabサポートは問題のデバッグを試みますが、保証はしません。

{{< /alert >}}

[AWS Fargate](https://gitlab.com/gitlab-org/ci-cd/custom-executor-drivers/fargate)用のGitLabの[カスタムexecutor](../../executors/custom.md)ドライバーは、各GitLab CIジョブを実行するために、Amazon Elastic Container Service (ECS) 上のコンテナを自動的に起動します。

このドキュメントのタスクを完了すると、executorはGitLabから開始されたジョブを実行できます。GitLabでコミットが行われるたびに、GitLabインスタンスは新しいジョブが利用可能であることをRunnerに通知します。次に、Runnerは、AWS ECSで設定したタスク定義に基づいて、ターゲットECSクラスターで新しいタスクを開始します。任意のDockerイメージを使用するようにAWS ECSタスク定義を構成できます。このアプローチでは、AWS Fargateで実行できるビルドのタイプを完全に柔軟に選択できます。

![GitLab Runner Fargateドライバーのアーキテクチャ](../img/runner_fargate_driver_ssh.png)

このドキュメントでは、実装の初期理解を深めることを目的とした例を示します。これは本番環境での使用を目的としたものではなく、AWSで追加のセキュリティが必要です。

たとえば、2つのAWSセキュリティグループが必要になる場合があります。

- GitLab RunnerをホストするEC2インスタンスで使用され、制限された外部IP範囲 (管理アクセス用) からのSSH接続のみを受け入れるもの。
- Fargateタスクに適用され、EC2インスタンスからのみSSHトラフィックを許可するもの。

パブリック以外の[コンテナレジストリ](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/task_execution_IAM_role.html)の場合、ECS [タスク](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/private-auth.html)には、IAM権限 (AWS ECRのみ) または非ECRプライベートレジストリのタスクのプライベートレジストリ認証のいずれかが必要です。

CloudFormationまたはTerraformを使用して、AWSインフラストラクチャのプロビジョニングとセットアップを自動化できます。

{{< alert type="warning" >}}

CI/CDジョブは、`image:`ファイル内の`.gitlab-ci.yml`キーワードの値ではなく、ECSタスクで定義されたイメージを使用します。ECSでは、ECSタスクに使用されるイメージをオーバーライドすることはできません。

この制限を回避するには、次の方法があります。

- Runnerが使用されるすべてのプロジェクトのすべてのビルドの依存関係を含むイメージをECSタスク定義で作成して使用します。
- 異なるイメージを持つ複数のECSタスク定義を作成し、`FARGATE_TASK_DEFINITION` CI/CD変数でARNを指定します。
- 公式の[AWS EKS Blueprints](https://aws-ia.github.io/terraform-aws-eks-blueprints/)に従って、EKSクラスターを作成することを検討してください。

詳細については、[1時間とゼロコードでGitLab EKS Fargate Runnerを開始する](https://about.gitlab.com/blog/2023/05/24/eks-fargate-runner/)を参照してください。

{{< /alert >}}

{{< alert type="warning" >}}

Fargateはコンテナホストを抽象化するため、コンテナホストのプロパティの構成可能性が制限されます。これは、ディスクまたはネットワークへの高IOを必要とするRunnerワークロードに影響します。これらのプロパティは、Fargateでは構成可能性が制限されているか、またはまったく構成できないためです。FargateでGitLab Runnerを使用する前に、CPU、メモリ、ディスクIO、またはネットワークIOで高いコンピューティング特性を持つRunnerワークロードがFargateに適していることを確認してください。

{{< /alert >}}

## 前提要件 {#prerequisites}

始める前に、以下が必要です。

- EC2、ECS、およびECRリソースを作成および構成する権限を持つAWS IAMユーザー。
- AWS VPCとサブネット。
- 1つ以上のAWSセキュリティグループ。

## ステップ1:AWS Fargateタスクのコンテナイメージを準備する {#step-1-prepare-a-container-image-for-the-aws-fargate-task}

コンテナイメージを準備します。このイメージをレジストリにアップロードすると、GitLabジョブの実行時にコンテナの作成に使用できます。

1. イメージに、CIジョブのビルドに必要なツールがあることを確認してください。たとえば、Javaプロジェクトには`Java JDK`と、MavenやGradleなどのビルドツールが必要です。Node.jsプロジェクトには`node`と`npm`が必要です。
1. イメージに、アーティファクトとキャッシュを処理するGitLab Runnerがあることを確認してください。詳細については、カスタム[executor](../../executors/custom.md#run)のドキュメントの実行ステージ セクションを参照してください。
1. コンテナイメージが公開キー認証によるSSH接続を受け入れることができることを確認してください。Runnerはこの接続を使用して、`.gitlab-ci.yml`ファイルで定義されたビルドコマンドをAWS Fargate上のコンテナに送信します。SSHキーは、Fargateドライバーによって自動的に管理されます。コンテナは、`SSH_PUBLIC_KEY`環境変数からのキーを受け入れることができる必要があります。

GitLab Runnerと[SSH](https://gitlab.com/tmaczukin-test-projects/fargate-driver-debian)設定を含むDebianの例をご覧ください。[Node.jsの例](https://gitlab.com/aws-fargate-driver-demo/docker-nodejs-gitlab-ci-fargate)をご覧ください。

## ステップ2:コンテナイメージをレジストリにプッシュする {#step-2-push-the-container-image-to-a-registry}

イメージを作成したら、ECSタスク定義で使用するために、イメージをコンテナレジストリに公開します。

- [リポジトリ](https://docs.aws.amazon.com/AmazonECR/latest/userguide/Repositories.html)を作成し、イメージをECRにプッシュするには、Amazon ECRリポジトリ のドキュメントを参照してください。
- [AWS CLI](https://docs.aws.amazon.com/AmazonECR/latest/userguide/getting-started-cli.html)を使用してイメージをECRにプッシュするには、AWS CLIを使用したAmazon ECRの開始方法 のドキュメントに従ってください。
- GitLab [コンテナレジストリ](https://docs.gitlab.com/user/packages/container_registry/)を使用するには、[Debian](https://gitlab.com/tmaczukin-test-projects/fargate-driver-debian)または[NodeJS](https://gitlab.com/aws-fargate-driver-demo/docker-nodejs-gitlab-ci-fargate)の例を使用できます。Debianイメージは`registry.gitlab.com/tmaczukin-test-projects/fargate-driver-debian:latest`に公開されます。NodeJSの例のイメージは`registry.gitlab.com/aws-fargate-driver-demo/docker-nodejs-gitlab-ci-fargate:latest`に公開されます。

## ステップ3:GitLab Runner用のEC2インスタンスを作成する {#step-3-create-an-ec2-instance-for-gitlab-runner}

ここで、AWS EC2インスタンスを作成します。次のステップでは、GitLab Runnerをインストールします。

1. [https://console.aws.amazon.com/ec2/v2/home#LaunchInstanceWizard](https://console.aws.amazon.com/ec2/v2/home#LaunchInstanceWizard)にアクセスします。
1. インスタンスの場合は、Ubuntu Server 18.04 LTS AMIを選択します。選択したAWSリージョンによっては、名前が異なる場合があります。
1. インスタンスタイプの場合は、t2.microを選択します。**次へ:インスタンスの詳細の設定**。
1. **インスタンス数**はデフォルトのままにします。
1. **ネットワーク**の場合は、VPCを選択します。
1. **パブリック**IP**の自動割り当て**を有効に設定します。
1. **IAM** **ロール**で、新しいIAMロールの作成を選択します。このロールはテストのみを目的としており、安全ではありません。
   1. **ロールを作成する**を選択します。
   1. **AWSサービス**を選択し、**一般的なユースケース**で**EC2**を選択します。次に、**次へ:権限**。
   1. **AmazonECS_FullAccess**ポリシーのチェックボックスをオンにします。**次へ:タグ**。
   1. **次へ:レビュー**。
   1. IAM **ロール**の名前 (たとえば、`fargate-test-instance`) を入力し、ロールを作成するを選択します。
1. インスタンスを作成しているブラウザータブに戻ります。
1. **新しいIAMロールの作成**の左側にある更新ボタンを選択します。`fargate-test-instance`ロールを選択します。**次へ:ストレージの追加**。
1. **次へ:タグの追加**。
1. **次へ:セキュリティグループの設定**。
1. **新しいセキュリティグループを作成**し、`fargate-test`という名前を付けて、SSHのルールが定義されていることを確認します(`Type: SSH, Protocol: TCP, Port Range: 22`)。受信および送信ルールのIP範囲を指定する必要があります。
1. **レビュー**して起動を選択します。
1. **起動**を選択します。
1. 任意。**新しいキーペアを作成**し、`fargate-runner-manager`という名前を付けて、**キーペアのダウンロード**を選択します。SSHの秘密キーがコンピューターにダウンロードされます (ブラウザーで構成されたディレクトリを確認してください)。
1. **インスタンス**の起動を選択します。
1. **インスタンス**の表示
1. インスタンスが起動するまで待ちます。`IPv4 Public IP`アドレスを書き留めます。

## ステップ4:EC2インスタンスにGitLab Runnerをインストールして構成する {#step-4-install-and-configure-gitlab-runner-on-the-ec2-instance}

UbuntuインスタンスにGitLab Runnerをインストールします。

1. GitLabプロジェクトの\[**設定** > CI/CD]に移動し、\[Runner]セクションを展開（する）します。**特定Runnerを手動で設定**で、登録トークンを書き留めます。
1. `chmod 400 path/to/downloaded/key/file`を実行して、キーファイルに適切な権限があることを確認してください。
1. 次のコマンドを使用して、作成したEC2インスタンスにSSHで接続します。

   ```shell
   ssh ubuntu@[ip_address] -i path/to/downloaded/key/file
   ```

1. 接続が成功したら、次のコマンドを実行します。

   ```shell
   sudo mkdir -p /opt/gitlab-runner/{metadata,builds,cache}
   curl -s "https://packages.gitlab.com/install/repositories/runner/gitlab-runner/script.deb.sh" | sudo bash
   sudo apt install gitlab-runner
   ```

1. ステップ1でメモしたGitLabのURLと登録トークンを使用して、このコマンドを実行します。

   ```shell
   sudo gitlab-runner register --url "https://gitlab.com/" --registration-token TOKEN_HERE --name fargate-test-runner --run-untagged --executor custom -n
   ```

1. `sudo vim /etc/gitlab-runner/config.toml`を実行し、次のコンテンツを追加します。

   ```toml
   concurrent = 1
   check_interval = 0

   [session_server]
     session_timeout = 1800

   [[runners]]
     name = "fargate-test"
     url = "https://gitlab.com/"
     token = "__REDACTED__"
     executor = "custom"
     builds_dir = "/opt/gitlab-runner/builds"
     cache_dir = "/opt/gitlab-runner/cache"
     [runners.custom]
       volumes = ["/cache", "/path/to-ca-cert-dir/ca.crt:/etc/gitlab-runner/certs/ca.crt:ro"]
       config_exec = "/opt/gitlab-runner/fargate"
       config_args = ["--config", "/etc/gitlab-runner/fargate.toml", "custom", "config"]
       prepare_exec = "/opt/gitlab-runner/fargate"
       prepare_args = ["--config", "/etc/gitlab-runner/fargate.toml", "custom", "prepare"]
       run_exec = "/opt/gitlab-runner/fargate"
       run_args = ["--config", "/etc/gitlab-runner/fargate.toml", "custom", "run"]
       cleanup_exec = "/opt/gitlab-runner/fargate"
       cleanup_args = ["--config", "/etc/gitlab-runner/fargate.toml", "custom", "cleanup"]
   ```

1. プライベート認証局（CA）を持つGitLab Self-Managedインスタンスがある場合は、次の行を追加します。

   ```toml
          volumes = ["/cache", "/path/to-ca-cert-dir/ca.crt:/etc/gitlab-runner/certs/ca.crt:ro"]
   ```

   [証明書を信頼する方法の詳細](../tls-self-signed.md#trusting-the-certificate-for-the-other-cicd-stages)。

   以下に示す`config.toml`ファイルのセクションは、登録コマンドによって作成されます。変更しないでください。

   ```toml
   concurrent = 1
   check_interval = 0

   [session_server]
     session_timeout = 1800

   name = "fargate-test"
   url = "https://gitlab.com/"
   token = "__REDACTED__"
   executor = "custom"
   ```

1. `sudo vim /etc/gitlab-runner/fargate.toml`を実行し、次のコンテンツを追加します。

   ```toml
   LogLevel = "info"
   LogFormat = "text"

   [Fargate]
     Cluster = "test-cluster"
     Region = "us-east-2"
     Subnet = "subnet-xxxxxx"
     SecurityGroup = "sg-xxxxxxxxxxxxx"
     TaskDefinition = "test-task:1"
     EnablePublicIP = true

   [TaskMetadata]
     Directory = "/opt/gitlab-runner/metadata"

   [SSH]
     Username = "root"
     Port = 22
   ```

   - `Cluster`の値と`TaskDefinition`の名前をメモします。この例では、リビジョン番号として`test-task`が`:1`と表示されています。リビジョン番号が指定されていない場合は、最新の**アクティブ**なリビジョンが使用されます。
   - リージョンを選択します。Runnerマネージャーインスタンスから`Subnet`値を取得します。
   - セキュリティグループIDを見つけるには:

     1. AWSのインスタンスのリストで、作成したEC2インスタンスを選択します。詳細が表示されます。
     1. \[**セキュリティグループ**]で、作成したグループの名前を選択します。
     1. \[セキュリティグループ**ID**]をコピーします。

     [本番環境](https://docs.aws.amazon.com/vpc/latest/userguide/vpc-security-groups.html)では、セキュリティグループの設定と使用に関するAWSガイドラインに従ってください。

   - `EnablePublicIP`がtrueに設定されている場合、タスク コンテナのパブリックIPが収集され、SSH接続が実行されます。
   - `EnablePublicIP`がfalseに設定されている場合:
     - Fargateドライバーは、タスク コンテナのプライベートIPを使用します。`false`に設定されている場合に接続を設定するには、VPCセキュリティグループにポート22 (SSH) の受信ルールがあり、ソースがVPC CIDRである必要があります。
     - 外部依存関係を取得するには、プロビジョニングされたAWS Fargateコンテナがパブリックインターネットにアクセスできる必要があります。AWS Fargateコンテナにパブリックインターネットアクセスを提供するには、VPCでNATゲートウェイを使用できます。

   - SSHサーバーのポート番号はオプションです。省略した場合、デフォルトのSSHポート (22) が使用されます。
   - セクション[設定](https://gitlab.com/gitlab-org/ci-cd/custom-executor-drivers/fargate/-/tree/master/docs#configuration)の詳細については、Fargateドライバーのドキュメントを参照してください。

1. Fargateドライバーをインストールします:

   ```shell
   sudo curl -Lo /opt/gitlab-runner/fargate "https://gitlab-runner-custom-fargate-downloads.s3.amazonaws.com/latest/fargate-linux-amd64"
   sudo chmod +x /opt/gitlab-runner/fargate
   ```

## ステップ5:ECS Fargateクラスターを作成する {#step-5-create-an-ecs-fargate-cluster}

Amazon ECSクラスターは、ECSコンテナ インスタンスのグループ化です。

1. [`https://console.aws.amazon.com/ecs/home#/clusters`](https://console.aws.amazon.com/ecs/home#/clusters)にアクセスします。
1. **クラスター**の作成
1. \[**ネットワーキング**のみ]タイプを選択します。**次のステップ**を選択します。
1. 名前を`test-cluster`にします ( `fargate.toml`と同じ)。
1. **作成**を選択します。
1. **クラスター**の表示`Cluster ARN`値から、リージョンとアカウントIDのポイントをメモします。
1. **クラスター**の更新を選択します。
1. `Default capacity provider strategy`の横にある [別のプロバイダーの**追加**]を選択し、`FARGATE`を選択します。**更新**を選択します。

[ECS](https://docs.aws.amazon.com/AmazonECS/latest/userguide/create_cluster.html) Fargateでのクラスターのセットアップと操作の詳細な手順については、AWSのドキュメントを参照してください。

## ステップ6:ECSタスク定義を作成する {#step-6-create-an-ecs-task-definition}

この手順では、`Fargate`タイプのタスク定義を作成し、CIビルドに使用するコンテナイメージを参照します。

1. [`https://console.aws.amazon.com/ecs/home#/taskDefinitions`](https://console.aws.amazon.com/ecs/home#/taskDefinitions)にアクセスします。
1. **新しいタスク定義の作成**を選択します。
1. **FARGATE**を選択し、**次のステップ**を選択します。
1. `test-task`という名前を付けます。（注:名前は`fargate.toml`ファイルで定義されているのと同じ値ですが、`:1`はありません）。
1. **タスクメモリ (GB)**と**タスクCPU (vCPU)**の値を選択します。
1. **コンテナの追加**を選択します。次に:
   1. `ci-coordinator`という名前を付け、Fargateドライバーが`SSH_PUBLIC_KEY`環境変数を挿入できるようにします。
   1. イメージを定義します（例：`registry.gitlab.com/tmaczukin-test-projects/fargate-driver-debian:latest`）。
   1. 22/TCPのポートマッピングを定義します。
   1. **追加**を選択します。
1. **作成**を選択します。
1. **タスク定義の表示**を選択します。

{{< alert type="warning" >}}

単一のFargateタスクで、1つ以上のコンテナを起動できます。Fargateドライバーは、`ci-coordinator`という名前のコンテナにのみ`SSH_PUBLIC_KEY`環境変数を挿入します。Fargateドライバーで使用されるすべてのタスク定義で、この名前のコンテナが必要です。この名前のコンテナは、上記で説明したように、SSHサーバーとすべてのGitLab Runnerの要件がインストールされているコンテナである必要があります。

{{< /alert >}}

タスク定義の設定と操作の詳細な手順については、AWSの[ドキュメント](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/create-task-definition.html)を参照してください。

AWS ECRからイメージを起動するために必要なAmazon ECSサービス権限については、[Amazon ECSタスク実行IAMロール](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/task_execution_IAM_role.html)を参照してください。

GitLabインスタンスでホストされているものを含む、プライベートレジストリへのECS認証については、[タスクのプライベートレジストリ認証](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/private-auth.html)を参照してください。

この時点で、RunnerマネージャーとFargateドライバーが設定され、AWS Fargateでジョブの実行を開始する準備ができました。

## ステップ7:設定のテスト {#step-7-test-the-configuration}

これで設定を使用する準備ができました。

1. GitLabプロジェクトで、`.gitlab-ci.yml`ファイルを作成します:

   ```yaml
   test:
     script:
       - echo "It works!"
       - for i in $(seq 1 30); do echo "."; sleep 1; done
   ```

1. プロジェクトの**CI/CD &gt; パイプライン**に移動します。
1. **パイプラインの実行**を選択します。
1. ブランチと変数を更新して、**パイプラインの実行**を選択します。

{{< alert type="note" >}}

`.gitlab-ci.yml`ファイル内の`image`および`service`キーワードは無視されます。Runnerは、タスク定義で指定された値のみを使用します。

{{< /alert >}}

## クリーンアップ {#clean-up}

AWS Fargateでカスタムexecutorをテストした後でクリーンアップを実行する場合は、次のオブジェクトを削除します:

- [ステップ3](#step-3-create-an-ec2-instance-for-gitlab-runner)で作成されたEC2インスタンス、キーペア、IAMロール、およびセキュリティグループ。
- [ステップ5](#step-5-create-an-ecs-fargate-cluster)で作成されたECS Fargateクラスター。
- [ステップ6](#step-6-create-an-ecs-task-definition)で作成されたECSタスク定義。

## プライベートAWS Fargateタスクの設定 {#configure-a-private-aws-fargate-task}

高レベルのセキュリティを確保するには、[プライベートAWS Fargateタスク](https://repost.aws/knowledge-center/ecs-fargate-tasks-private-subnet)を設定します。この設定では、executorは内部AWS IPアドレスのみを使用します。CI/CDジョブがプライベートAWS Fargateインスタンスで実行されるように、AWSからの送信トラフィックのみを許可します。

プライベートAWS Fargateタスクを設定するには、次の手順に従ってAWSを設定し、プライベートサブネットでAWS Fargateタスクを実行します:

1. 既存のパブリックサブネットがVPCアドレス範囲内のすべてのIPアドレスを予約していないことを確認します。VPCとサブネットの`cird`アドレス範囲を検査します。サブネット`cird`アドレス範囲がVPC `cird`アドレス範囲のサブセットである場合は、手順2と4をスキップします。それ以外の場合、VPCには空きアドレス範囲がないため、VPCとパブリックサブネットを削除して再作成する必要があります:
   1. 既存のサブネットとVPCを削除します。
   1. 削除したVPCと同じ構成で[VPCを作成](https://docs.aws.amazon.com/vpc/latest/privatelink/create-interface-endpoint.html#create-interface-endpoint)し、`cird`アドレス（例：`10.0.0.0/23`）を更新します。
   1. 削除したサブネットと同じ構成で[パブリックサブネットを作成](https://docs.aws.amazon.com/vpc/latest/privatelink/interface-endpoints.html)します。VPCアドレス範囲のサブセットである`cird`アドレス（例：`10.0.0.0/24`）を使用します。
1. パブリックサブネットと同じ構成で[プライベートサブネットを作成](https://docs.aws.amazon.com/vpc/latest/userguide/working-with-subnets.html#create-subnets)します。パブリックサブネット範囲とオーバーラップしない`cird`アドレス範囲（例：`10.0.1.0/24`）を使用します。
1. [NATゲートウェイを作成](https://docs.aws.amazon.com/vpc/latest/userguide/vpc-nat-gateway.html)し、パブリックサブネット内に配置します。
1. 宛先`0.0.0.0/0`がNATゲートウェイを指すように、プライベートサブネットルーティングテーブルを変更します。
1. `farget.toml`設定を更新します:

   ```toml
   Subnet = "private-subnet-id"
   EnablePublicIP = false
   UsePublicIP = false
   ```

1. Fargateタスクに関連付けられているIAMロールに次のインラインポリシーを追加します（Fargateタスクに関連付けられているIAMロールは、通常`ecsTaskExecutionRole`という名前で、すでに存在しているはずです）。

   ```json
   {
       "Statement": [
           {
               "Sid": "VisualEditor0",
               "Effect": "Allow",
               "Action": [
                   "secretsmanager:GetSecretValue",
                   "kms:Decrypt",
                   "ssm:GetParameters"
               ],
               "Resource": [
                   "arn:aws:secretsmanager:*:<account-id>:secret:*",
                   "arn:aws:kms:*:<account-id>:key/*"
               ]
           }
       ]
   }
   ```

1. セキュリティグループの「受信ルール」を変更して、セキュリティグループ自体を参照するようにします。AWS設定ダイアログで:
   - `Type`を`ssh`に設定します。
   - `Source`を`Custom`に設定します。
   - セキュリティグループを選択します。
   - 任意のホストからのSSHアクセスを許可する既存の受信ルールを削除します。

{{< alert type="warning" >}}

既存の受信ルールを削除すると、Amazon Elastic Compute Cloudインスタンスへの接続にSSHを使用できなくなります。

{{< /alert >}}

詳細については、次のAWSドキュメントを参照してください:

- [Amazon ECSタスク実行IAMロール](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/task_execution_IAM_role.html)
- [Amazon ECRインターフェイスVPCエンドポイント（AWS PrivateLink）](https://docs.aws.amazon.com/AmazonECR/latest/userguide/vpc-endpoints.html)
- [Amazon ECSインターフェイスVPCエンドポイント](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/vpc-endpoints.html)
- [パブリックおよびプライベートサブネットを持つVPC](https://docs.aws.amazon.com/vpc/latest/userguide/VPC_Scenario2.html)

## トラブルシューティング {#troubleshooting}

### 設定のテスト時の`No Container Instances were found in your cluster`エラー {#no-container-instances-were-found-in-your-cluster-error-when-testing-the-configuration}

`error="starting new Fargate task: running new task on Fargate: error starting AWS Fargate Task: InvalidParameterException: No Container Instances were found in your cluster."`

AWS Fargateドライバーでは、ECSクラスターが[デフォルトのキャパシティープロバイダー戦略](#step-5-create-an-ecs-fargate-cluster)で構成されている必要があります。

詳細情報:

- デフォルトの[キャパシティープロバイダー戦略](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/cluster-capacity-providers.html)は、各Amazon ECSクラスターに関連付けられています。他のキャパシティープロバイダー戦略または起動タイプが指定されていない場合、タスクの実行またはサービスの作成時に、クラスターはこの戦略を使用します。
- [`capacityProviderStrategy`](https://docs.aws.amazon.com/AmazonECS/latest/APIReference/API_RunTask.html#ECS-RunTask-request-capacityProviderStrategy)が指定されている場合、`launchType`パラメータは省略する必要があります。`capacityProviderStrategy`または`launchType`が指定されていない場合、クラスターの`defaultCapacityProviderStrategy`が使用されます。

### ジョブの実行時のメタデータ`file does not exist`エラー {#metadata-file-does-not-exist-error-when-running-jobs}

`Application execution failed PID=xxxxx error="obtaining information about the running task: trying to access file \"/opt/gitlab-runner/metadata/<runner_token>-xxxxx.json\": file does not exist" cleanup_std=err job=xxxxx project=xx runner=<runner_token>`

IAMロールポリシーが正しく構成されており、`/opt/gitlab-runner/metadata/`にメタデータJSONファイルを作成する書き込みオペレーションを実行できることを確認します。本番環境以外の環境でテストするには、AmazonECS_FullAccessポリシーを使用します。組織のセキュリティ要件に従って、IAMロールポリシーを確認します。

### ジョブの実行時の`connection timed out` {#connection-timed-out-when-running-jobs}

`Application execution failed PID=xxxx error="executing the script on the remote host: executing script on container with IP \"172.x.x.x\": connecting to server: connecting to server \"172.x.x.x:22\" as user \"root\": dial tcp 172.x.x.x:22: connect: connection timed out"`

`EnablePublicIP`がfalseに構成されている場合は、VPCセキュリティグループにSSH接続を許可する受信ルールがあることを確認してください。AWS Fargateタスクコンテナは、GitLab Runner EC2インスタンスからのSSHトラフィックを受け入れる必要があります。

### ジョブの実行時の`connection refused` {#connection-refused-when-running-jobs}

`Application execution failed PID=xxxx error="executing the script on the remote host: executing script on container with IP \"10.x.x.x\": connecting to server: connecting to server \"10.x.x.x:22\" as user \"root\": dial tcp 10.x.x.x:22: connect: connection refused"`

タスクコンテナのポート22が公開され、[の手順に基づいてポートマッピングが構成されていることを確認します。ステップ6:ECSタスク定義を作成する](#step-6-create-an-ecs-task-definition)。ポートが公開され、コンテナが構成されている場合:

1. **Amazon ECS &gt; クラスター &gt; タスク定義の選択 &gt; タスク**で、コンテナのエラーがないか確認します。
1. `Stopped`のステータスを持つタスクを表示し、失敗した最新のタスクを確認します。コンテナの障害がある場合、**ログ**タブには詳細が表示されます。

または、Dockerコンテナをローカルで実行できることを確認します。

<!-- markdownlint-disable line-length -->

### ジョブの実行時の`ssh: handshake failed: ssh: unable to authenticate, attempted methods [none publickey], no supported methods remain` {#ssh-handshake-failed-ssh-unable-to-authenticate-attempted-methods-none-publickey-no-supported-methods-remain-when-running-jobs}

サポートされていないキータイプが、古いバージョンのAWS Fargateドライバーが原因で使用されている場合、次のエラーが発生します。

`Application execution failed PID=xxxx error="executing the script on the remote host: executing script on container with IP \"172.x.x.x\": connecting to server: connecting to server \"172.x.x.x:22\" as user \"root\": ssh: handshake failed: ssh: unable to authenticate, attempted methods [none publickey], no supported methods remain"`

この問題を解決するには、GitLab Runner EC2インスタンスに最新のAWS Fargateドライバーをインストールします:

```shell
sudo curl -Lo /opt/gitlab-runner/fargate "https://gitlab-runner-custom-fargate-downloads.s3.amazonaws.com/latest/fargate-linux-amd64"
sudo chmod +x /opt/gitlab-runner/fargate
```

<!-- markdownlint-enable line-length -->
