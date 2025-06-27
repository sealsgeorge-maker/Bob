---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: Self-Managed Runnerのセキュリティ
---

{{< details >}}

- プラン:Free、Premium、Ultimate
- 提供:GitLab.com、GitLab Self-Managed、GitLab Dedicated

{{< /details >}}

GitLab CI/CDパイプラインは、単純または複雑なDevOps自動化タスクに使用されるワークフロー自動化エンジンです。これらのパイプラインはリモートコード実行サービスを有効にするため、セキュリティリスクを軽減するために、次のプロセスを実装する必要があります。

- テクノロジースタック全体のセキュリティを設定するための体系的なアプローチ。
- プラットフォームの構成と使用に関する継続的かつ厳格なレビュー。

Self-Managed RunnerでGitLab CI/CDジョブを実行する予定がある場合、コンピューティングインフラストラクチャとネットワークにセキュリティリスクが存在します。

Runnerは、CI/CDジョブで定義されたコードを実行します。プロジェクトのリポジトリに対するDeveloperロールを持つすべてのユーザーは、意図的であるかどうかにかかわらず、Runnerをホストしている環境のセキュリティを侵害する可能性があります。

Self-Managed Runnerが一時的ではなく、複数のプロジェクトで使用されている場合、このリスクはさらに深刻になります。

- 悪意のあるコードが埋め込まれたリポジトリからのジョブは、一時的でないRunnerによってサービスされる他のリポジトリのセキュリティを侵害する可能性があります。
- executorによっては、ジョブはRunnerがホストされている仮想マシンに悪意のあるコードをインストールする可能性があります。
- 侵害された環境で実行されているジョブに公開されているシークレット変数は、`CI_JOB_TOKEN`を含みますが、これに限定されず、盗まれる可能性があります。
- Developerロールを持つユーザーは、プロジェクトに関連付けられたサブモジュールへのアクセス権を持っています。たとえサブモジュールのアップストリームプロジェクトへのアクセス権を持っていなくても同様です。

## executorごとのセキュリティリスク {#security-risks-for-different-executors}

使用しているexecutorによっては、さまざまなセキュリティリスクに直面する可能性があります。

### Shell executorの使用 {#usage-of-shell-executor}

**`shell` executorでビルドを実行すると、Runnerホストとネットワークに高いセキュリティリスクが存在します**。ジョブはGitLab Runnerのユーザーの権限で実行され、このサーバーで実行されている他のプロジェクトからコードを盗む可能性があります。信頼できるビルドを実行する場合にのみ使用してください。

### Docker executorの使用 {#usage-of-docker-executor}

**Dockerは、非特権モードで実行する場合は安全であると見なすことができます**。そのような設定をより安全にするには、`sudo`を無効にするか、`SETUID`および`SETGID`機能を削除したDockerコンテナ内で、非rootユーザーとしてジョブを実行します。

よりきめ細かい権限は、`cap_add`/`cap_drop`設定を介して非特権モードで構成できます。

{{< alert type="warning" >}}

Dockerの特権コンテナは、ホストVMのすべてのルート機能を備えています。詳細については、[ランタイム特権とLinux機能](https://docs.docker.com/engine/containers/run/#runtime-privilege-and-linux-capabilities)に関する公式Dockerドキュメントを確認してください

{{< /alert >}}

特権モードでコンテナを実行することは**推奨されません**。

特権モードが有効になっている場合、CI/CDジョブを実行しているユーザーは、Runnerのホストシステムへの完全なルートアクセス、ボリュームのマウントとデタッチの権限を取得し、ネストされたコンテナを実行できます。

特権モードを有効にすると、コンテナのすべてのセキュリティメカニズムが事実上無効になり、ホストが特権エスカレーションに公開され、コンテナのブレイクアウトにつながる可能性があります。

Docker Machine executorを使用する場合は、`MaxBuilds = 1`設定を使用することを強くお勧めします。これにより、(特権モードによって導入されたセキュリティの脆弱性により)侵害される可能性のある単一のオートスケールされたVMが、1つのジョブのみを処理するために使用されるようになります。

### `if-not-present`プルポリシーを使用したプライベートDockerイメージの使用 {#usage-of-private-docker-images-with-if-not-present-pull-policy}

[高度な構成: プライベートコンテナレジストリの使用](../configuration/advanced-configuration.md#use-a-private-container-registry)で説明されているプライベートDockerイメージのサポートを使用する場合は、`pull_policy`値として`always`を使用する必要があります。特に、DockerまたはKubernetes executorでパブリックインスタンスRunnerをホストしている場合は、`always`プルポリシーを使用する必要があります。

プルポリシーが`if-not-present`に設定されている例を考えてみましょう。

1. ユーザーAは`registry.example.com/image/name`にプライベートイメージを持っています。
1. ユーザーAがインスタンスRunnerでビルドを開始します:ビルドはレジストリ認証情報を受け取り、レジストリでの認証後にイメージをプルします。
1. イメージはインスタンスRunnerのホストに保存されます。
1. ユーザーBは`registry.example.com/image/name`のプライベートイメージへのアクセス権を持っていません。
1. ユーザーBが、ユーザーAと同じインスタンスRunnerでこのイメージを使用するビルドを開始します:Runnerは、イメージのローカルバージョンを見つけて使用します**認証情報がないためにイメージをプルできなかった場合でも**。

したがって、(プライベートとパブリックのアクセスレベルが混在する)異なるユーザーと異なるプロジェクトで使用できるRunnerをホストする場合は、プルポリシーの値として`if-not-present`を使用しないでください。代わりに、以下を使用します:

- `never` - ユーザーが事前にダウンロードしたイメージのみを使用するように制限する場合。
- `always` - ユーザーにあらゆるレジストリからイメージをダウンロードする可能性を与えたい場合。

`if-not-present`プルポリシーは、信頼できるビルドとユーザーが使用する特定のRunner **のみ**に使用する必要があります。

詳細については、[プルポリシーのドキュメント](../executors/docker.md#configure-how-runners-pull-images)をお読みください。

### SSH executorの使用 {#usage-of-ssh-executor}

**SSH executorは、`StrictHostKeyChecking`オプションがないため、MITM攻撃(中間者攻撃)を受けやすくなっています**。これは、今後のリリースで修正される予定です。

### Parallels executorの使用 {#usage-of-parallels-executor}

**Parallels executorは、システム全体の完全な仮想化を使用し、分離された仮想化で実行するように構成されたVMマシンと、分離されたモードで実行するように構成されたVMマシンを使用するため、可能な限り安全なオプションです**。すべての周辺機器および共有フォルダーへのアクセスをブロックします。

## Runnerのクローン作成 {#cloning-a-runner}

Runnerはトークンを使用してGitLabサーバーを識別します。Runnerを複製すると、複製されたRunnerがそのトークンに対して同じジョブを取得する可能性があります。これは、Runnerジョブを「盗む」ための可能な攻撃ベクトルです。

## 共有環境で`GIT_STRATEGY: fetch`を使用する場合のセキュリティリスク {#security-risks-when-using-git_strategy-fetch-on-shared-environments}

[`GIT_STRATEGY`](https://docs.gitlab.com/ci/runners/configure_runners/#git-strategy)を`fetch`に設定すると、RunnerはGitリポジトリのローカル実行コピーを再利用しようとします。

ローカルコピーを使用すると、CI/CDジョブのパフォーマンスを向上させることができます。ただし、その再利用可能なコピーにアクセスできるユーザーは、他のユーザーのパイプラインで実行されるコードを追加できます。

Gitは、サブモジュール (別のリポジトリ内に埋め込まれたリポジトリ) の内容を、親リポジトリのGit参照ログに格納します。その結果、プロジェクトのサブモジュールが最初に複製された後、後続のジョブは、スクリプトで`git submodule update`を実行することにより、サブモジュールの内容にアクセスできます。これは、サブモジュールが削除され、ジョブを開始したユーザーがサブモジュールプロジェクトへのアクセス権を持っていない場合でも適用されます。

共有環境へのアクセス権を持つすべてのユーザーを信頼する場合にのみ`GIT_STRATEGY: fetch`を使用してください。

## セキュリティ強化オプション {#security-hardening-options}

### 特権コンテナの使用によるセキュリティリスクの軽減 {#reduce-the-security-risk-of-using-privileged-containers}

Dockerの`--privileged`フラグの使用を必要とするCI/CDジョブを実行する必要がある場合は、次の手順を実行して、セキュリティリスクを軽減できます:

- `--privileged`フラグを有効にしたDockerコンテナは、分離された一時的な仮想マシンでのみ実行してください。
- Dockerの`--privileged`フラグの使用を必要とするジョブを実行するための専用のRunnerを構成します。次に、これらのRunnerが保護ブランチでのみジョブを実行するように構成します。

### ネットワークセグメンテーション {#network-segmentation}

GitLab Runnerは、ユーザーが制御するスクリプトを実行するように設計されています。ジョブが悪意のあるものである場合のアタックサーフェス（攻撃対象領域）を削減するために、独自のネットワークセグメントで実行することを検討できます。これにより、他のインフラストラクチャおよびサービスからネットワークを分離できます。

すべてのニーズは固有ですが、クラウド環境の場合、これには次のものが含まれる可能性があります:

- 独自のネットワークセグメントでのRunner仮想マシンの構成
- インターネットからRunner仮想マシンへのSSHアクセスのブロック
- Runner仮想マシン間のトラフィックの制限
- クラウドプロバイダーのメタデータエンドポイントへのアクセスをフィルターリングする

{{< alert type="note" >}}

すべてのRunnerは、GitLab.comまたはGitLabインスタンスへの送信ネットワーク接続を必要とします。ほとんどのジョブでは、依存関係をプルするためなどに、インターネットへの送信ネットワーク接続も必要になります。

{{< /alert >}}

### Runnerホストの保護 {#secure-the-runner-host}

Runnerに静的ホスト (ベアメタルまたは仮想マシン) を使用している場合は、ホストのオペレーティングシステムのセキュリティに関するベストプラクティスを実装する必要があります。

CIジョブのコンテキストで実行される悪意のあるコードはホストを侵害する可能性があるため、セキュリティプロトコルは影響を緩和するのに役立ちます。念頭に置いておくべきその他のポイントには、攻撃者が環境内の他のエンドポイントにアクセスできるようにする可能性のある、ホストシステムからのSSH鍵などのファイルの保護または削除が含まれます。

### 各ビルド後に`.git`フォルダーをクリーンアップする {#clean-up-the-git-folder-after-each-build}

Runnerに静的ホストを使用している場合は、`FF_ENABLE_JOB_CLEANUP` [機能フラグ](../configuration/feature-flags.md)を有効にすることで、セキュリティの追加レイヤーを実装できます。

`FF_ENABLE_JOB_CLEANUP`を有効にすると、ホスト上のRunnerが使用するビルドディレクトリが各ビルド後にクリーンアップされます。
