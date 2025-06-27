---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: カスタムexecutor
---

{{< details >}}

- プラン:Free、Premium、Ultimate
- 提供:GitLab.com、GitLab Self-Managed、GitLab Dedicated

{{< /details >}}

GitLab Runnerは、ネイティブでサポートされていない環境向けにカスタムexecutorを提供します。例：`LXD`または`Libvirt`。

GitLab Runnerを設定して、実行可能ファイルを使用して環境をプロビジョニング、実行、およびクリーンアップすることで、独自のexecutorを作成できます。

カスタムexecutor用に設定したスクリプトは、`Drivers`と呼ばれます。たとえば、[`LXD`ドライバー](custom_examples/lxd.md)または[`Libvirt`ドライバー](custom_examples/libvirt.md)を作成できます。

## 設定 {#configuration}

いくつかの設定キーから選択できます。それらのいくつかはオプションです。

以下は、利用可能なすべての設定キーを使用したカスタムexecutorの設定例です。

```toml
[[runners]]
  name = "custom"
  url = "https://gitlab.com"
  token = "TOKEN"
  executor = "custom"
  builds_dir = "/builds"
  cache_dir = "/cache"
  shell = "bash"
  [runners.custom]
    config_exec = "/path/to/config.sh"
    config_args = [ "SomeArg" ]
    config_exec_timeout = 200

    prepare_exec = "/path/to/script.sh"
    prepare_args = [ "SomeArg" ]
    prepare_exec_timeout = 200

    run_exec = "/path/to/binary"
    run_args = [ "SomeArg" ]

    cleanup_exec = "/path/to/executable"
    cleanup_args = [ "SomeArg" ]
    cleanup_exec_timeout = 200

    graceful_kill_timeout = 200
    force_kill_timeout = 200
```

フィールド定義と必須フィールドについては、[`[runners.custom]`セクション](../configuration/advanced-configuration.md#the-runnerscustom-section)設定を参照してください。

さらに、[`[[runners]]`](../configuration/advanced-configuration.md#the-runners-section)内の`builds_dir`と`cache_dir`の両方が必須フィールドです。

## ジョブ実行の前提要件ソフトウェア {#prerequisite-software-for-running-a-job}

ユーザーは、`PATH`に存在する必要がある以下を含む環境を設定する必要があります。

- [Git](https://git-scm.com/download)と[Git LFS](https://git-lfs.com/)：[共通の前提条件](_index.md#prerequisites-for-non-docker-executors)を参照してください。
- [GitLab Runner](../install/_index.md):アーティファクトとキャッシュをダウンロードまたは更新するために使用されます。

## ステージ {#stages}

カスタムexecutorは、ジョブの詳細を設定し、環境を準備およびクリーンアップし、ジョブスクリプトをその中で実行するステージを提供します。各ステージは特定のことを担当し、留意すべき点が異なります。

カスタムexecutorによって実行される各ステージは、組み込みのGitLab Runner executorが実行するタイミングで実行されます。

実行される各ステップは、実行中のジョブに関する情報を提供する特定の環境変数にアクセスできます。すべてのステージで使用できる環境変数は次のとおりです。

- 標準のCI/CD[環境変数](https://docs.gitlab.com/ci/variables/)（[定義済み変数](https://docs.gitlab.com/ci/variables/predefined_variables/)を含む）。
- カスタムexecutor Runnerホストシステムによって提供されるすべての環境変数。
- すべてのサービスとその[利用可能な設定](https://docs.gitlab.com/ci/services/#available-settings-for-services)。`CUSTOM_ENV_CI_JOB_SERVICES`としてJSON形式で公開。

システム環境変数との競合を回避するために、CI/CD環境変数と定義済み変数の両方に`CUSTOM_ENV_`というプレフィックスが付きます。たとえば、`CI_BUILDS_DIR`は`CUSTOM_ENV_CI_BUILDS_DIR`として使用できます。

ステージは次の順序で実行されます。

1. `config_exec`
1. `prepare_exec`
1. `run_exec`
1. `cleanup_exec`

### サービス {#services}

[サービス](https://docs.gitlab.com/ci/services/)は、`CUSTOM_ENV_CI_JOB_SERVICES`としてJSON配列で公開されます。

例:

```yaml
custom:
  script:
    - echo $CUSTOM_ENV_CI_JOB_SERVICES
  services:
    - redis:latest
    - name: my-postgres:9.4
      alias: pg
      entrypoint: ["path", "to", "entrypoint"]
      command: ["path", "to", "cmd"]
```

上記の例では、`CUSTOM_ENV_CI_JOB_SERVICES`環境変数を次の値に設定します。

```json
[{"name":"redis:latest","alias":"","entrypoint":null,"command":null},{"name":"my-postgres:9.4","alias":"pg","entrypoint":["path","to","entrypoint"],"command":["path","to","cmd"]}]
```

### 設定 {#config}

Configステージは`config_exec`によって実行されます。

実行時にいくつかの設定を設定したい場合があります。たとえば、プロジェクトIDに応じてビルドディレクトリを設定します。`config_exec`はSTDOUTから読み取り、特定のキーを持つ有効なJSON文字列を予期します。

次に例を示します。

```shell
#!/usr/bin/env bash

cat << EOS
{
  "builds_dir": "/builds/${CUSTOM_ENV_CI_CONCURRENT_PROJECT_ID}/${CUSTOM_ENV_CI_PROJECT_PATH_SLUG}",
  "cache_dir": "/cache/${CUSTOM_ENV_CI_CONCURRENT_PROJECT_ID}/${CUSTOM_ENV_CI_PROJECT_PATH_SLUG}",
  "builds_dir_is_shared": true,
  "hostname": "custom-hostname",
  "driver": {
    "name": "test driver",
    "version": "v0.0.1"
  },
  "job_env" : {
    "CUSTOM_ENVIRONMENT": "example"
  },
  "shell": "bash"
}
EOS
```

JSON文字列内の追加のキーは無視されます。有効なJSON文字列でない場合、ステージは失敗し、さらに2回再試行されます。

| パラメータ              | 種類    | 必須 | 空き許可  | 説明 |
|------------------------|---------|----------|----------------|-------------|
| `builds_dir`           | 文字列  | ✗        | ✗              | ジョブの作業ディレクトリが作成されるベースディレクトリ。 |
| `cache_dir`            | 文字列  | ✗        | ✗              | ローカルキャッシュが保存されているベースディレクトリ。 |
| `builds_dir_is_shared` | ブール値 | ✗        | 該当なし | 環境が同時ジョブ間で共有されるかどうかを定義します。 |
| `hostname`             | 文字列  | ✗        | ✓              | Runnerによって保存されたジョブの「メタデータ」に関連付けるホスト名。未定義の場合、ホスト名は設定されません。 |
| `driver.name`          | 文字列  | ✗        | ✓              | ドライバーのユーザー定義名。`Using custom executor...`行に出力されます。未定義の場合、ドライバーに関する情報は出力されません。 |
| `driver.version`       | 文字列  | ✗        | ✓              | ドライブのユーザー定義バージョン。`Using custom executor...`行に出力されます。未定義の場合、名前情報のみが出力されます。 |
| `job_env`              | オブジェクト  | ✗        | ✓              | ジョブ実行の後続のすべてのステージで、環境変数で使用できる名前と値のペア。ジョブではなく、ドライバーで使用できます。詳細については、[`job_env`の使用法](#job_env-usage)を参照してください。 |
| `shell`                | 文字列  | ✗        | ✓              | ジョブスクリプトの実行に使用されるShell。 |

実行可能ファイルの`STDERR`は、ジョブログに出力されます。

[`config_exec_timeout`](../configuration/advanced-configuration.md#the-runnerscustom-section)を設定して、プロセスを終了する前にGitLab RunnerがJSON文字列を返すまで待機する締め切りを設定できます。

[`config_args`](../configuration/advanced-configuration.md#the-runnerscustom-section)を定義すると、定義したのと同じ順序で`config_exec`実行可能ファイルに追加されます。たとえば、この`config.toml`コンテンツを使用します。

```toml
...
[runners.custom]
  ...
  config_exec = "/path/to/config"
  config_args = [ "Arg1", "Arg2" ]
  ...
```

GitLab Runnerは、`/path/to/config Arg1 Arg2`として実行します。

#### `job_env`の使用法 {#job_env-usage}

`job_env`設定の主な目的は、ジョブ実行の後続のステージのために、**カスタムexecutorドライバー呼び出しのコンテキストに**変数を渡すことです。

たとえば、ジョブ実行環境との接続で、いくつかの認証情報を準備する必要があるドライバー。このオペレーションはコストがかかります。ドライバーは、環境に接続する前に、ローカルプロバイダーから一時的なSSH認証情報をリクエストする必要があります。

カスタムExecutor実行フローでは、各ジョブ実行[ステージ](#stages)（`prepare`、複数の`run`呼び出し、および`cleanup`）は、独自のコンテキストを持つ個別の実行として実行されます。認証情報解決の例では、認証情報プロバイダーへの接続を毎回行う必要があります。

このオペレーションが高価な場合は、ジョブ全体の実行に対して1回実行し、すべてのジョブ実行ステージで認証情報を再利用します。`job_env`はここで役立ちます。これにより、`config_exec`呼び出し中にプロバイダーと1回接続し、受信した認証情報を`job_env`で渡すことができます。次に、[`prepare_exec`](#prepare)、[`run_exec`](#run)、および[`cleanup_exec`](#cleanup)に対するカスタムexecutor呼び出しが受信している変数のリストに追加されます。これにより、ドライバーは認証情報プロバイダーに毎回接続する代わりに、変数を読み取って存在する認証情報を使用するだけですむようになります。

理解しておくべき重要なことは、**変数がジョブ自体で自動的に使用できるわけではない**ということです。カスタムExecutorドライバーがどのように実装されているかに完全に依存し、多くの場合、そこには存在しません。

`job_env`設定を使用して、特定のRunnerによって実行されるすべてのジョブに変数のセットを渡す方法については、[`environment`の`[[runners]]`設定](../configuration/advanced-configuration.md#the-runners-section)を参照してください。

変数がジョブ間で変わる可能性のある値を持つ動的な場合、ドライバーの実装で、`job_env`によって渡された変数を実行呼び出しに追加するようにしてください。

### 準備 {#prepare}

準備ステージは`prepare_exec`によって実行されます。

この時点で、GitLab Runnerはジョブに関するすべて（ジョブの場所と実行方法）を把握しています。残っているのは、ジョブを実行できるように環境をセットアップすることだけです。GitLab Runnerは、`prepare_exec`で指定された実行可能ファイルを実行します。

このアクションは、環境のセットアップ（たとえば、仮想マシンまたはコンテナ、サービスなどの作成）を担当します。これが完了すると、ジョブを実行する準備が環境で整っていることが期待されます。

このステージは、ジョブの実行で1回だけ実行されます。

[`prepare_exec_timeout`](../configuration/advanced-configuration.md#the-runnerscustom-section)を設定して、プロセスを終了する前に、GitLab Runnerが環境を準備するまで待機する締め切りを設定できます。

この実行可能ファイルから返された`STDOUT`と`STDERR`はジョブログに出力されます。

[`prepare_exec_args`](../configuration/advanced-configuration.md#the-runnerscustom-section)を定義すると、定義したのと同じ順序で`prepare_exec`実行可能ファイルに追加されます。たとえば、この`config.toml`コンテンツを使用します。

```toml
...
[runners.custom]
  ...
  prepare_exec = "/path/to/bin"
  prepare_args = [ "Arg1", "Arg2" ]
  ...
```

GitLab Runnerは、`/path/to/bin Arg1 Arg2`として実行します。

### 実行 {#run}

実行ステージは`run_exec`によって実行されます。

この実行可能ファイルから返された`STDOUT`と`STDERR`はジョブログに出力されます。

他のステージとは異なり、`run_exec`ステージは複数回実行されます。これは、次のサブステージに分割されているためです。

1. `prepare_script`
1. `get_sources`
1. `restore_cache`
1. `download_artifacts`
1. `step_*`
1. `build_script`
1. `step_*`
1. `after_script`
1. `archive_cache`または`archive_cache_on_failure`
1. `upload_artifacts_on_success`または`upload_artifacts_on_failure`
1. `cleanup_file_variables`

上記の各ステージについて、`run_exec`実行可能ファイルは次のように実行されます。

- 通常の環境変数。
- 2つの引数：
  - GitLab Runnerがカスタムexecutorを実行するために作成するスクリプトへのパス。
  - ステージの名前。

次に例を示します。

```shell
/path/to/run_exec.sh /path/to/tmp/script1 prepare_executor
/path/to/run_exec.sh /path/to/tmp/script1 prepare_script
/path/to/run_exec.sh /path/to/tmp/script1 get_sources
```

`run_args`を定義している場合、それらは`run_exec`実行可能ファイルに渡される最初の引数のセットであり、GitLab Runnerが追加されます。たとえば、次の`config.toml`があるとします。

```toml
...
[runners.custom]
  ...
  run_exec = "/path/to/run_exec.sh"
  run_args = [ "Arg1", "Arg2" ]
  ...
```

GitLab Runnerは、次の引数を使用して実行可能ファイルを実行します。

```shell
/path/to/run_exec.sh Arg1 Arg2 /path/to/tmp/script1 prepare_executor
/path/to/run_exec.sh Arg1 Arg2 /path/to/tmp/script1 prepare_script
/path/to/run_exec.sh Arg1 Arg2 /path/to/tmp/script1 get_sources
```

この実行可能ファイルは、最初の引数で指定されたスクリプトを実行する役割を担う必要があります。これらには、クローンを作成し、アーティファクトをダウンロードし、ユーザースクリプトを実行するために、GitLab Runner executorが実行するすべてのスクリプトと、以下に説明するその他すべてのステップが含まれます。スクリプトは、次のShellにすることができます。

- Bash
- PowerShell Desktop
- PowerShell Core
- Batch (非推奨)

[`[[runners]]`](../configuration/advanced-configuration.md#the-runners-section)内の`shell`で設定されたShellを使用してスクリプトを生成します。指定されていない場合、OSプラットフォームのデフォルトが使用されます。

次の表は、各スクリプトの動作と、そのスクリプトの主な目標の詳細な説明です。

| スクリプト名                   | スクリプトの内容 |
|-------------------------------|-----------------|
| `prepare_script`              | ジョブが実行されているマシンのデバッグ情報。 |
| `get_sources`                 | Gitの設定を準備し、リポジトリを複製または取得します。GitLabが提供するGit戦略のすべての利点を得られるため、これをそのままにしておくことをお勧めします。 |
| `restore_cache`               | キャッシュが定義されている場合は抽出します。これには、`$PATH`で`gitlab-runner`バイナリを使用できることが必要です。 |
| `download_artifacts`          | アーティファクトが定義されている場合はダウンロードします。これには、`$PATH`で`gitlab-runner`バイナリを使用できることが必要です。 |
| `step_*`                      | GitLabによって生成されます。実行するスクリプトのセット。カスタムexecutorに送信されない場合があります。`step_release`や`step_accessibility`などの複数のステップがある場合があります。これは、`.gitlab-ci.yml`ファイルの機能である可能性があります。 |
| `after_script`                | ジョブから定義された[`after_script`](https://docs.gitlab.com/ci/yaml/#before_script-and-after_script)。このスクリプトは、前のステップのいずれかが失敗した場合でも常に呼び出されます。 |
| `archive_cache`               | キャッシュが定義されている場合は、すべてのキャッシュのアーカイブを作成します。`build_script`が成功した場合にのみ実行されます。 |
| `archive_cache_on_failure`    | キャッシュが定義されている場合は、すべてのキャッシュのアーカイブを作成します。`build_script`が失敗した場合にのみ実行されます。 |
| `upload_artifacts_on_success` | 定義されているアーティファクトをアップロードします。`build_script`が成功した場合にのみ実行されます。 |
| `upload_artifacts_on_failure` | 定義されているアーティファクトをアップロードします。`build_script`が失敗した場合にのみ実行されます。 |
| `cleanup_file_variables`      | ディスクからすべての[ファイルベースの](https://docs.gitlab.com/ci/variables/#custom-environment-variables-of-type-file)変数を削除します。 |

### クリーンアップ {#cleanup}

クリーンアップステージは`cleanup_exec`によって実行されます。

この最後のステージは、前のステージのいずれかが失敗した場合でも実行されます。このステージの主な目標は、セットアップされた可能性のある環境をクリーンアップすることです。たとえば、VMをオフにしたり、コンテナを削除したりします。

`cleanup_exec`の結果はジョブの状態に影響しません。たとえば、次の場合でもジョブは成功としてマークされます。

- `prepare_exec`と`run_exec`の両方が成功します。
- `cleanup_exec`が失敗します。

[`cleanup_exec_timeout`](../configuration/advanced-configuration.md#the-runnerscustom-section)を設定して、プロセスを終了する前に、GitLab Runnerが環境をクリーンアップするまで待機する締め切りを設定できます。

この実行可能ファイルの`STDOUT`は、`DEBUG`レベルでGitLab Runnerログに出力されます。`STDERR`は、`WARN`レベルでログに出力されます。

[`cleanup_exec_args`](../configuration/advanced-configuration.md#the-runnerscustom-section)を定義すると、定義したのと同じ順序で`cleanup_exec`実行可能ファイルに追加されます。たとえば、この`config.toml`コンテンツを使用します。

```toml
...
[runners.custom]
  ...
  cleanup_exec = "/path/to/bin"
  cleanup_args = [ "Arg1", "Arg2" ]
  ...
```

GitLab Runnerは、`/path/to/bin Arg1 Arg2`として実行します。

## 実行可能ファイルの終了と強制終了 {#terminating-and-killing-executables}

GitLab Runnerは、次のいずれかの条件で、実行可能ファイルを正常に終了しようとします。

- `config_exec_timeout`、`prepare_exec_timeout`、または`cleanup_exec_timeout`が満たされた場合。
- ジョブが[タイムアウト](https://docs.gitlab.com/ci/pipelines/settings/#set-a-limit-for-how-long-jobs-can-run)します。
- ジョブがキャンセルされました。

タイムアウトに達すると、`SIGTERM`が実行可能ファイルに送信され、[`exec_terminate_timeout`](../configuration/advanced-configuration.md#the-runnerscustom-section)のカウントダウンが開始されます。実行可能ファイルは、このシグナルをリッスンして、リソースをクリーンアップしていることを確認する必要があります。`exec_terminate_timeout`が経過してもプロセスがまだ実行されている場合は、`SIGKILL`がプロセスを強制終了するために送信され、[`exec_force_kill_timeout`](../configuration/advanced-configuration.md#the-runnerscustom-section)が開始されます。`exec_force_kill_timeout`が完了した後もプロセスが実行されている場合、GitLab Runnerはプロセスを放棄し、停止または強制終了を試行しません。これらのタイムアウトの両方が`config_exec`、`prepare_exec`、または`run_exec`の間に発生した場合、ビルドは失敗としてマークされます。

ドライバーによって起動されたすべての子プロセスも、上記のUNIXベースのシステムで説明されている正常終了プロセスを受け取ります。これは、メインプロセスをすべての子プロセスが属する[プロセスグループ](https://man7.org/linux/man-pages/man2/setpgid.2.html)として設定することで実現されます。

## エラー処理 {#error-handling}

GitLab Runnerは、2種類のエラーを異なる方法で処理できます。これらのエラーは、`config_exec`、`prepare_exec`、`run_exec`、および`cleanup_exec`内の実行可能ファイルがこれらのコードで終了した場合にのみ処理されます。ユーザーがゼロ以外の終了コードで終了する場合、以下のいずれかのエラーコードとして伝播される必要があります。

ユーザースクリプトがこれらのコードのいずれかで終了する場合、実行可能ファイルの終了コードに伝播される必要があります。

### ビルドの失敗 {#build-failure}

GitLab Runnerは、実行可能ファイルがジョブの失敗を示す終了コードとして使用する必要がある`BUILD_FAILURE_EXIT_CODE`環境変数を提供します。実行可能ファイルが`BUILD_FAILURE_EXIT_CODE`のコードで終了すると、GitLab CIでビルドが適切に失敗としてマークされます。

`.gitlab-ci.yml`ファイル内でユーザーが定義したスクリプトがゼロ以外のコードで終了した場合、`run_exec`は`BUILD_FAILURE_EXIT_CODE`値で終了する必要があります。

{{< alert type="note" >}}

バイナリ/スクリプトを将来にわたって使用できるように、ハードコードされた値の代わりに`BUILD_FAILURE_EXIT_CODE`を使用して終了することを強くお勧めします。これは、リリースで変更される可能性があるためです。

{{< /alert >}}

### ビルド失敗終了コード {#build-failure-exit-code}

オプションで、ビルドが失敗した場合に終了code>を含むファイルを提供できます。ファイルの想定されるパスは、`BUILD_EXIT_CODE_FILE`環境変数を通じて提供されます。次に例を示します。

```shell
if [ $exit_code -ne 0 ]; then
  echo $exit_code > ${BUILD_EXIT_CODE_FILE}
  exit ${BUILD_FAILURE_EXIT_CODE}
fi
```

CI/CDジョブは、[`allow_failure`](https://docs.gitlab.com/ci/yaml/#allow_failure)の構文を活用するために、このメソッドを必要とします。

{{< alert type="note" >}}

このファイルには、整数の終了code>のみを保存します。追加情報があると、`unknown Custom executor executable exit code`エラーが発生する可能性があります。

{{< /alert >}}

### システム障害 {#system-failure}

`SYSTEM_FAILURE_EXIT_CODE`で指定されたエラー終了code>でプロセスを終了することにより、システム障害をGitLab Runnerに送信できます。このエラー終了code>が返された場合、GitLab Runnerは特定のステージをリトライします。リトライが成功しない場合、ジョブは失敗としてマークされます。

以下は、どのステージが何回リトライされるかのテーブルです。

| ステージ名           | 試行回数                                          | 各リトライ間の待機時間 |
|----------------------|-------------------------------------------------------------|-------------------------------------|
| `prepare_exec`       | 3                                                           | 3秒                           |
| `get_sources`        | `GET_SOURCES_ATTEMPTS`変数の値。（デフォルト1）       | 0秒                           |
| `restore_cache`      | `RESTORE_CACHE_ATTEMPTS`変数の値。（デフォルト1）     | 0秒                           |
| `download_artifacts` | `ARTIFACT_DOWNLOAD_ATTEMPTS`変数の値。（デフォルト1） | 0秒                           |

{{< alert type="note" >}}

バイナリ/スクリプトを将来も使用できるようにするには、ハードCodeされた値の代わりに、`SYSTEM_FAILURE_EXIT_CODE`を使用して終了することを強くお勧めします。これは、リリースしたバージョンで変更される可能性があるためです。

{{< /alert >}}

## ジョブ応答 {#job-response}

`CUSTOM_ENV_`変数は、[CI/CD変数の優先順位](https://docs.gitlab.com/ci/variables/#cicd-variable-precedence)に関するドキュメントに従って、ジョブレベルで変更できます。この機能は望ましいものですが、信頼できるジョブコンテキストが必要な場合は、完全なJSONジョブ応答が自動的に提供されます。Runnerは一時ファイルを生成します。これは、`JOB_RESPONSE_FILE`環境変数で参照されます。このファイルはすべてのステージに存在し、クリーンアップ中に自動的に削除されます。

```shell
$ cat ${JOB_RESPONSE_FILE}
{"id": 123456, "token": "jobT0ken",...}
```
