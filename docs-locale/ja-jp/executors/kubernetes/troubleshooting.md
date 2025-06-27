---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: Kubernetes executorのトラブルシューティング
---

以下に示すのは、Kubernetes executorを使用する際によく発生するエラーです。

## `Job failed (system failure): timed out waiting for pod to start` {#job-failed-system-failure-timed-out-waiting-for-pod-to-start}

クラスターが`poll_timeout`で定義された時間内にビルドポッドをスケジュールできない場合、ビルドポッドはエラーを返します。[Kubernetes Scheduler](https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/#pod-lifetime)はそれを削除できるはずです。

この問題を修正するには、`config.toml`ファイル内の`poll_timeout`の値を増やしてください。

## `context deadline exceeded` {#context-deadline-exceeded}

ジョブログの`context deadline exceeded`エラーは通常、Kubernetesクライアントが指定されたクラスターのに達したことを示します。

以下の兆候がないか、[`kube-apiserver`クラスターコンポーネント](https://kubernetes.io/docs/concepts/cluster-administration/system-metrics/)のメトリクス

- 応答の増加。
- ポッド、シークレット、ConfigMap、およびその他のコア(v1)リソースに対する一般的な作成または削除のエラー率。

`kube-apiserver`からの駆動型エラーのログは、次のように表示される場合があります。

```plaintext
Job failed (system failure): prepare environment: context deadline exceeded
Job failed (system failure): prepare environment: setting up build pod: context deadline exceeded
```

場合によっては、`kube-apiserver`エラー応答は、そのサブコンポーネントの失敗に関する追加の詳細（Kubernetesクラスターの`etcdserver`など）を提供する場合があります。

```plaintext
Job failed (system failure): prepare environment: etcdserver: request timed out
Job failed (system failure): prepare environment: etcdserver: leader changed
Job failed (system failure): prepare environment: Internal error occurred: resource quota evaluates timeout
```

これらの`kube-apiserver`サービス障害は、ビルドポッドの作成中、および完了後のアップ試行中に発生する可能性があります。

```plaintext
Error cleaning up secrets: etcdserver: request timed out
Error cleaning up secrets: etcdserver: leader changed

Error cleaning up pod: etcdserver: request timed out, possibly due to previous leader failure
Error cleaning up pod: etcdserver: request timed out
Error cleaning up pod: context deadline exceeded
```

## Dial tcp xxx.xx.x.x:xxx: i/o timeout {#dial-tcp-xxxxxxxxxx-io-timeout}

これは、通常、マネージャーがKubernetesサーバーに到達できないことを示すKubernetesエラーです。このを解決するには、次のようにします。

- ネットワークを使用する場合は、通常ポート443またはポート6443のいずれかで、Kubernetesへのアクセスを許可します。
- Kubernetesが実行されていることを確認します。

## Kubernetes  {#connection-refused-when-attempting-to-communicate-with-the-kubernetes-api} APIと通信しようとしたときに接続が拒否されました

GitLab [`kube-apiserver`](https://kubernetes.io/docs/concepts/overview/components/#kube-apiserver)がKubernetes APIにリクエストを送信して失敗した場合、[`kube-apiserver`](https://kubernetes.io/docs/concepts/overview/components/#kube-apiserver)がオーバーロードされており、APIリクエストを受信または処理できないことが原因である可能性があります。

## `Error cleaning up pod`と`Job failed (system failure): prepare environment: waiting for pod running` {#error-cleaning-up-pod-and-job-failed-system-failure-prepare-environment-waiting-for-pod-running}

Kubernetesがジョブポッドをタイムリーにスケジュールできない場合、次のエラーが発生します。はポッドが準備できるのを待ちますが、失敗すると、ポッドのアップを試みますが、これも失敗する可能性があります。

```plaintext
Error: Error cleaning up pod: Delete "https://xx.xx.xx.x:443/api/v1/namespaces/gitlab-runner/runner-0001": dial tcp xx.xx.xx.x:443 connect: connection refused

Error: Job failed (system failure): prepare environment: waiting for pod running: Get "https://xx.xx.xx.x:443/api/v1/namespaces/gitlab-runner/runner-0001": dial tcp xx.xx.xx.x:443 connect: connection refused
```

問題を解決するには、Kubernetesのプライマリノードと、[`kube-apiserver`](https://kubernetes.io/docs/concepts/overview/components/#kube-apiserver)インスタンスを実行するすべてのノードを確認します。それらが、クラスター上でスケールアップすることを希望するターゲットのポッドを管理するために必要なすべてのリソースを持っていることを確認します。

GitLab Runnerがポッドが`Ready`状態に達するまで待機する時間を変更するには、[`poll_timeout`](../kubernetes/_index.md#other-configtoml-settings)設定を使用します。

ポッドがどのようにスケジュールされるか、または時間どおりにスケジュールされない理由をより深く理解するには、[Kubernetes Schedulerについて読んでください](https://kubernetes.io/docs/concepts/scheduling-eviction/kube-scheduler/)。

## `request did not complete within requested timeout` {#request-did-not-complete-within-requested-timeout}

ビルドポッドの作成中に確認されたメッセージ`request did not complete within requested timeout`は、Kubernetesクラスターで設定された[アドミッションコントロール](https://kubernetes.io/docs/reference/access-authn-authz/extensible-admission-controllers/)がタイムアウトout>していることを示します。

アドミッションコントロールは、それらがスコープされているすべてのに対するクラスターレベルの管理コントローラーインターセプトであり、時間内に実行されない場合、障害を引き起こす可能性があります。

アドミッションコントロールは、傍受するとネームスペースソースを細かく制御できるフィルターをサポートします。GitLab RunnerからのKubernetes APIコールがアドミッションコントロール[Webhookのセレクター/フィルター設定](https://kubernetes.io/docs/reference/access-authn-authz/extensible-admission-controllers/#matching-requests-objectselector)をパスする必要がない場合は、GitLab Runnerのネームスペースを無視するか、[GitLab Runner `values.yaml` Helmチャート](https://gitlab.com/gitlab-org/charts/gitlab-runner/blob/57e026d7f43f63adc32cdd2b21e6d450abcf0686/values.yaml#L490-500)で`podAnnotations`または`podLabels`を設定することにより、GitLab Runnerポッドに除外ラベル/アノテーションを適用できます。

たとえば、[DataDog Admission Controllerがマネージャーポッドによって行われたを傍受しないようにするには、次を追加します。](https://docs.datadoghq.com/containers/cluster_agent/admission_controller/?tab=operator)

```yaml
podLabels:
  admission.datadoghq.com/enabled: false
```

Kubernetesクラスターのアドミッションコントロールをリストするには、次を実行します。

```shell
kubectl get validatingwebhookconfiguration -o yaml
kubectl get mutatingwebhookconfiguration -o yaml
```

アドミッションコントロールがタイムアウトout>すると、次の形式のログが確認できます。

```plaintext
Job failed (system failure): prepare environment: Timeout: request did not complete within requested timeout
Job failed (system failure): prepare environment: setting up credentials: Timeout: request did not complete within requested timeout
```

アドミッションコントロールからの障害は、代わりに次のように表示される場合があります。

```plaintext
Job failed (system failure): prepare environment: setting up credentials: Internal error occurred: failed calling webhook "example.webhook.service"
```

<!-- markdownlint-disable line-length -->

## `fatal: unable to access 'https://gitlab-ci-token:token@example.com/repo/proj.git/': Could not resolve host: example.com` {#fatal-unable-to-access-httpsgitlab-ci-tokentokenexamplecomrepoprojgit-could-not-resolve-host-examplecom}

[ヘルパーイメージimage>](../../configuration/advanced-configuration.md#helper-image)の`alpine`フレーバーを使用している場合、Alpineの`musl`のリゾルバーに関連する[DNS](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/4129)の問題が発生する可能性があります。

`helper_image_flavor = "ubuntu"`オプションを使用すると、これを解決できます。

<!-- markdownlint-enable line-length -->

## `docker: Cannot connect to the Docker daemon at tcp://docker:2375. Is the docker daemon running?` {#docker-cannot-connect-to-the-docker-daemon-at-tcpdocker2375-is-the-docker-daemon-running}

このエラーは、[Docker-in-Docker](../kubernetes/_index.md#using-dockerdind)を使用している場合に、DINDサービスが完全に起動する前にアクセスしようとすると発生する可能性があります。詳細については、[このをご覧ください](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/27215)。

## `curl: (35) OpenSSL SSL_connect: SSL_ERROR_SYSCALL in connection to github.com:443` {#curl-35-openssl-ssl_connect-ssl_error_syscall-in-connection-to-githubcom443}

このエラーは、DINDの最大伝送ユニット(MTU)がKubernetesオーバーレイネットワークよりも大きい場合に[Docker-in-Docker](../kubernetes/_index.md#using-dockerdind)を使用すると発生する可能性があります。DINDはデフォルトのMTUとして1500を使用しますが、これはデフォルトのオーバーレイネットワーク全体でルーティングするには大きすぎます。DIND MTUは、サービス定義内で変更できます。

```yaml
services:
  - name: docker:dind
    command: ["--mtu=1450"]
```

## `MountVolume.SetUp failed for volume "kube-api-access-xxxxx" : chown is not supported by windows` {#mountvolumesetup-failed-for-volume-kube-api-access-xxxxx--chown-is-not-supported-by-windows}

/CD>ジョブを実行すると、次のようなエラーが表示されることがあります。

```plaintext
MountVolume.SetUp failed for volume "kube-api-access-xxxxx" : chown c:\var\lib\kubelet\pods\xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx\volumes\kubernetes.io~projected\kube-api-access-xxxxx\..2022_07_07_20_52_19.102630072\token: not supported by windows
```

この問題は、[ノードセレクター](../kubernetes/_index.md#specify-the-node-to-execute-builds)を使用して、異なるオペレーティングシステムとアーキテクチャを持つノードで[ビルド](../kubernetes/_index.md#specify-the-node-to-execute-builds)を実行する場合に発生します。

この問題を修正するには、Runnerマネージャーのポッドが常にLinuxノードでスケジュールされるように、`nodeSelector`を設定します。たとえば、[`values.yaml`ファイル](https://gitlab.com/gitlab-org/charts/gitlab-runner/blob/main/values.yaml)には、以下が含まれている必要があります。

```yaml
nodeSelector:
  kubernetes.io/os: linux
```

## ビルドポッドには、Runner IAMロールではなく、ワーカーノードのIAMロールが割り当て済です {#build-pods-are-assigned-the-worker-nodes-iam-role-instead-of-runner-iam-role}

このは、ワーカーノードのロールに正しいロールを引き受ける権限がない場合に発生します。これを修正するには、`sts:AssumeRole`権限をワーカーノードのロールの信頼関係に追加します。

```json
{
    "Effect": "Allow",
    "Principal": {
        "AWS": "arn:aws:iam::<AWS_ACCOUNT_NUMBER>:role/<IAM_ROLE_NAME>"
    },
    "Action": "sts:AssumeRole"
}
```

<!-- markdownlint-disable line-length -->

## `Preparation failed: invalid pull policy for image 'image-name:latest': pull_policy ([Always]) defined in GitLab pipeline config is not one of the allowed_pull_policies ([])` {#preparation-failed-invalid-pull-policy-for-image-image-namelatest-pull_policy-always-defined-in-gitlab-pipeline-config-is-not-one-of-the-allowed_pull_policies-}

この問題は、`.gitlab-ci.yml`で`pull_policy`を指定したが、Runnerの設定ファイルにポリシーが設定されていない場合に発生します。これを修正するには、[Dockerプル ポリシーの制限](../kubernetes/_index.md#restrict-docker-pull-policies)」に従って、`allowed_pull_policies`を設定に追加します。

<!-- markdownlint-enable line-length -->

## バックグラウンドプロセスにより、ジョブがハングアップしてタイムアウトになる {#background-processes-cause-jobs-to-hang-and-timeout}

ジョブの実行中に開始されたバックグラウンドプロセスは、[ビルドジョブの終了を妨げる](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/2880)可能性があります。これを回避するには、次の手順を実行します。

- プロセスをダブルフォークします。たとえば、`command_to_run < /dev/null &> /dev/null &`などです。
- ジョブスクリプトを終了する前にプロセスを強制終了します。

## キャッシュに関連する`permission denied`エラー {#cache-related-permission-denied-errors}

ジョブで生成されるファイルとフォルダーには、特定のUNIX所有権と権限があります。ファイルとフォルダーがアーカイブまたは抽出されると、UNIXの詳細が保持されます。ただし、ファイルとフォルダーが[ヘルパーイメージimage>](../../configuration/advanced-configuration.md#helper-image)の`USER`設定と一致しない場合があります。

`Creating cache ...`ステップで権限関連のエラーが発生した場合は、次の手順を実行できます。

- 解決策として、ソースデータが変更されているかどうかを調査します。たとえば、キャッシュされたファイルを作成するジョブスクリプトなどです。
- 回避策として、一致する[chown](https://linux.die.net/man/1/chown)コマンドと[chmod](https://linux.die.net/man/1/chmod)コマンドを追加します。[(`before_`/`after_`)`script:`ディレクティブ](https://docs.gitlab.com/ci/yaml/#default)。

## init搭載のビルドコンテナ内の明らかに冗長なShellプロセス {#apparently-redundant-shell-process-in-build-container-with-init-system}

プロセスツリーには、次の場合にシェルプロセスが含まれる場合があります。

- `FF_USE_LEGACY_KUBERNETES_EXECUTION_STRATEGY`が`false`で、`FF_USE_DUMB_INIT_WITH_KUBERNETES_EXECUTOR`が`true`の場合。
- ビルドイメージの`ENTRYPOINT`が、initシステム（`tini-init`や`dumb-init`など）である。

```shell
UID    PID   PPID  C STIME TTY          TIME CMD
root     1      0  0 21:58 ?        00:00:00 /scripts-37474587-5556589047/dumb-init -- sh -c if [ -x /usr/local/bin/bash ]; then .exec /usr/local/bin/bash  elif [ -x /usr/bin/bash ]; then .exec /usr/bin/bash  elif [ -x /bin/bash ]; then .exec /bin/bash  elif [ -x /usr/local/bin/sh ]; then .exec /usr/local/bin/sh  elif [ -x /usr/bin/sh ]; then .exec /usr/bin/sh  elif [ -x /bin/sh ]; then .exec /bin/sh  elif [ -x /busybox/sh ]; then .exec /busybox/sh  else .echo shell not found .exit 1 fi
root     7      1  0 21:58 ?        00:00:00 /usr/bin/bash <---------------- WHAT IS THIS???
root    26      1  0 21:58 ?        00:00:00 sh -c (/scripts-37474587-5556589047/detect_shell_script /scripts-37474587-5556589047/step_script 2>&1 | tee -a /logs-37474587-5556589047/output.log) &
root    27     26  0 21:58 ?        00:00:00  \_ /usr/bin/bash /scripts-37474587-5556589047/step_script
root    32     27  0 21:58 ?        00:00:00  |   \_ /usr/bin/bash /scripts-37474587-5556589047/step_script
root    37     32  0 21:58 ?        00:00:00  |       \_ ps -ef --forest
root    28     26  0 21:58 ?        00:00:00  \_ tee -a /logs-37474587-5556589047/output.log
```

このシェルプロセスは、`sh`、`bash`、または`busybox`である可能性があり、`PPID`が1で、`PID`が6または7であり、initシステムによって実行されるシェル検出スクリプトによって開始されたシェルです（上記の`PID`1）。プロセスは冗長ではなく、initシステムでビルドコンテナを実行する場合の典型的な操作です。

## 登録が成功したにもかかわらず、ポッドがジョブ結果を実行できず、タイムアウトする {#runner-pod-fails-to-run-job-results-and-timesout-despite-successful-registration}

ポッドがにregisterすると、ジョブを実行しようとしますが、実行されず、ジョブは最終的にタイムアウトになります。次のエラーがレポートされます。

```plaintext
There has been a timeout failure or the job got stuck. Check your timeout limits or try again.

This job does not have a trace.
```

この場合、は次のエラーを受け取る可能性があります。

```plaintext
HTTP 204 No content response code when connecting to the `jobs/request` API.
```

このを解決するには、手動でにPOSTリクエストを送信して、TCP接続がハングしているかどうかを検証します。TCP接続がハングしている場合、はジョブ ペイロードをリクエストできない可能性があります。

## `gcs-fuse-csi-driver`を使用する場合のinit-権限コンテナの`failed to reserve container name` {#failed-to-reserve-container-name-for-init-permissions-container-when-gcs-fuse-csi-driver-is-used}

The `gcs-fuse-csi-driver` `csi`ドライバー[は、initコンテナのボリュームのマウントをサポートしていません](https://github.com/GoogleCloudPlatform/gcs-fuse-csi-driver/issues/38)。これにより、このドライバーを使用するときにinitコンテナの起動が失敗する可能性があります。[Kubernetes 1.28で導入された](https://kubernetes.io/blog/2023/08/25/native-sidecar-containers/)

## エラー:`only read-only root filesystem container is allowed` {#error-only-read-only-root-filesystem-container-is-allowed}

コンテナが読み取り専用マウントされたルートファイルシステム上で実行されるようにするアドミッションポリシーを持つクラスターでは、このエラーは次の場合に表示されることがあります。

- をインストールします。
- は、ビルドポッドをスケジュールしようとします。

これらのアドミッションポリシーは、通常、[Gatekeeper](https://open-policy-agent.github.io/gatekeeper/website/)または[Kyverno](https://kyverno.io/)などのアドミッションコントローラーによって適用されます。たとえば、コンテナが読み取り専用ルートファイルシステムで実行されるようにするポリシーは、[`readOnlyRootFilesystem`Gatekeeperポリシー](https://open-policy-agent.github.io/gatekeeper-library/website/validation/read-only-root-filesystem/)です。

このを解決するには、次のようにします。

- クラスターにデプロイされるすべてのポッドは、`securityContext.readOnlyRootFilesystem`を`true`に設定して、アドミッションコントローラーがポッドをブロックしないようにすることで、アドミッションポリシーを遵守する必要があります。
- ルートファイルシステムが読み取り専用でマウントされていても、コンテナは正常に実行され、ファイルシステムに書き込むことができる必要があります。

### GitLab Runner {#for-gitlab-runner}の場合

GitLab Runnerが[GitLab Runner Helmチャート](../../install/kubernetes.md)とともに[デプロイ](../../install/kubernetes.md)されている場合は、次の[値](../../install/kubernetes.md)を持つように[GitLabチャート](../../install/kubernetes.md)の[設定](../../install/kubernetes.md)を更新する必要があります。

- 適切な`securityContext`値。

  ```yaml
  <...>
  securityContext:
    readOnlyRootFilesystem: true
  <...>
  ```

- ポッドが書き込むことができる、書き込み可能なファイルシステムがマウントされている。

  ```yaml
  <...>
  volumeMounts:
  - name: tmp-dir
    mountPath: /tmp
  volumes:
  - name: tmp-dir
    emptyDir:
      medium: "Memory"
  <...>
  ```

### ビルドポッドの場合 {#for-the-build-pod}

ビルドポッドを読み取り専用ルートファイルシステムで実行するには、`config.toml`でさまざまなコンテナのを設定します。ビルド ポッドに渡す`runners.config`変数である`runners.config`を設定できます。

```yaml
runners:
  config: |
   <...>
   [[runners]]
     [runners.kubernetes.build_container_security_context]
       read_only_root_filesystem = true
     [runners.kubernetes.init_permissions_container_security_context]
       read_only_root_filesystem = true
     [runners.kubernetes.helper_container_security_context,omitempty]
       read_only_root_filesystem = true
     # This section is only needed if jobs with services are used
     [runners.kubernetes.service_container_security_context,omitempty]
       read_only_root_filesystem = true
   <...>
```

ビルドポッドとそのコンテナを読み取り専用ファイルシステム上で正常に実行するには、ビルドポッドが書き込むことができるディレクトリに、書き込み可能なファイルシステムが必要です。少なくとも、これらの場所はビルド ディレクトリとホームディレクトリです。必要に応じて、ビルドプロセスに他の場所への書き込みアクセス権限があることを確認してください。

通常、プログラムが設定や正常な実行に必要なその他のデータを保存できるように、ホームディレクトリは書き込み可能である必要があります。`git`バイナリは、ホームディレクトリに書き込むことができると予想されるプログラムの一例です。

異なるコンテナイメージimage>のパスに関係なく、ホームディレクトリを書き込み可能にするには、次のようにします。

1. （どのビルドイメージを使用するかに関係なく）安定したパスにボリュームをマウントします。
1. すべてのビルドに対して環境変数variable>`$HOME`をグローバルに設定して、ホームディレクトリを変更します。

`runners.config`変数の値を更新することにより、`config.toml`でビルドポッドとそのコンテナを設定できます。

```yaml
runners:
  config: |
   <...>
   [[runners]]
     environment = ["HOME=/build_home"]
     [[runners.kubernetes.volumes.empty_dir]]
       name = "repo"
       mount_path = "/builds"
     [[runners.kubernetes.volumes.empty_dir]]
       name = "build-home"
       mount_path = "/build_home"
   <...>
```

{{< alert type="note" >}}

`emptyDir`の代わりに、[でサポートされている他のボリュームタイプ](_index.md#configure-volume-types)を使用できます。明示的に処理され、ビルドアーティファクトとして保存されないすべてのファイルは通常一時的であるため、ほとんどの場合、`emptyDir`が機能します。

{{< /alert >}}

## ：エラー：ポッドのアップ：「ランナー\*\*」が見つからないか、状態が「失敗」です {#aws-eks-error-cleaning-up-pod-pods-runner--not-found-or-status-is-failed}

Amazonゾーン再分散機能は、グループのアベイラビリティーゾーンのバランスを取ります。この機能は、1つのアベイラビリティーゾーンでノードを停止し、別のアベイラビリティーゾーンで作成する可能性があります。

ジョブを停止して別のノードに移動することはできません。このエラーを解決するには、ジョブのこの機能を無効にします。
