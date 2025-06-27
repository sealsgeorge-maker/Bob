---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: VirtualBox
---

{{< details >}}

- プラン:Free, Premium, Ultimate
- 提供:GitLab.com、GitLab Self-Managed、GitLab Dedicated

{{< /details >}}

{{< alert type="note" >}}

Parallels executorは、VirtualBox executorと同じように動作します。現在、caching機能はサポートされていません。

{{< /alert >}}

VirtualBoxを使用すると、VirtualBoxの仮想化を使用して、ビルドごとにcleanなビルド環境を提供できます。このexecutorは、VirtualBoxで実行できるすべてのシステムをサポートします。唯一のrequirementは、仮想マシンがSSHサーバーを公開し、BashまたはPowerShellと互換性のあるShellを提供することです。

{{< alert type="note" >}}

GitLab RunnerがVirtualBox executorを使用するすべての仮想マシンで、[一般的な前提要件](_index.md#prerequisites-for-non-docker-executors)を満たしていることを確認してください。

{{< /alert >}}

## 概要 {#overview}

プロジェクトのソースCodeは、`~/builds/<namespace>/<project-name>`にチェックアウトされます。

場所:

- `<namespace>`は、プロジェクトがGitLabに保存されているnamespaceです
- `<project-name>`は、プロジェクトがGitLabに保存されているときのプロジェクトの名前です

`~/builds`ディレクトリを[オーバーライド](../configuration/advanced-configuration.md)するには、[`config.toml`](../configuration/advanced-configuration.md)の`[[runners]]`セクションで`builds_dir`オプションを指定します。

`GIT_CLONE_PATH`を使用して、ジョブごとに[カスタムbuild directory](https://docs.gitlab.com/ci/runners/configure_runners/#custom-build-directories)を定義することもできます。

## 新しいベース仮想マシンをCreateする {#create-a-new-base-virtual-machine}

1. [VirtualBox](https://www.virtualbox.org)をインストールします。
   - Windowsから実行していて、VirtualBoxがdefaultの場所（たとえば、`%PROGRAMFILES%\Oracle\VirtualBox`）にインストールされている場合、GitLab Runnerはそれを自動的に検出します。それ以外の場合は、インストールフォルダを`PATH` environment variableにportする必要があります`gitlab-runner`プロセス。
1. VirtualBoxで新しい仮想マシンをインポートまたはCreateします
1. Configureネットワーク構築アダプター1を「NAT」としてConfigureします（これは現在、GitLab RunnerがSSH経由でゲストに接続できる唯一の方法です）
1. （オプション）別のネットワーク構築アダプターを「ブリッジネットワーキング」としてConfigureして、ゲストからインターネットにアクセスできるようにします（たとえば）
1. 新しい仮想マシンにloginします
1. Windows VMの場合は、[Windows VMのchecklist](#checklist-for-windows-vms)を参照してください
1. OpenSSHサーバーをインストールする
1. ビルドに必要なその他すべてのdependenciesをインストールします
1. ジョブ アーティファクトをダウンロードまたはアップロードする場合は、VM内に`gitlab-runner`をインストールします
1. Log outして、仮想マシンをシャットダウンします

Vagrantのようなプロビジョニングツールを使用して仮想マシンをプロビジョニングしてもまったく問題ありません。

## 新しいRunnerをCreateする {#create-a-new-runner}

1. VirtualBoxを実行しているホストにGitLab Runnerをインストールします
1. `gitlab-runner register`を使用して新しいRunnerをregisterします
1. `virtualbox` executorを選択します
1. 以前に**Create**したベース仮想マシンの名前をportします（仮想マシンの設定の一般 &gt; Basic &gt; 名前の下にあります）
1. SSH `user`と`password`、または仮想マシンの`identity_file`へのパスをportします

## 仕組み {#how-it-works}

新しいビルドが開始されるとき:

1. 仮想マシンの一意の名前がgenerateされます：`runner-<short-token>-concurrent-<id>`
1. 仮想マシンが存在しない場合は、仮想マシンを複製したます
1. SSHサーバーにアクセスするために、ポート転送規則がCreateされます
1. GitLab Runnerは、仮想マシンのスナップショットを開始または復元します
1. GitLab Runnerは、SSHサーバーがアクセス可能になるのを待ちます
1. GitLab Runnerは、実行中の仮想マシンのスナップショットをCreateします（これは、次のビルドのスピードを上げるために行われます）
1. GitLab Runnerは仮想マシンに接続し、ビルドをビルドするます
1. 有効にすると、アーティファクトのアップロードは、`gitlab-runner`バイナリを使用して、*仮想マシン* insideで行われます。
1. GitLab Runnerは、仮想マシンを停止またはシャットダウンします

## Windows VMのchecklist {#checklist-for-windows-vms}

WindowsでVirtualBoxを使用するには、CygwinまたはPowerShellをインストールできます。

### Cygwinをutilityする {#use-cygwin}

- [Cygwin](https://cygwin.com/)をインストールします
- Cygwinから`sshd`とGitをインストールします（*Git for Windows*は使用しないでください。多くのパスのイシューが発生します！）
- Git LFSをインストールする
- `sshd`をConfigureし、サービスとしてセットアップします（[Cygwin Wiki](https://cygwin.fandom.com/wiki/Sshd)を参照）
- ポート22で受信TCPトラフィックを許可するように、WindowsファイアウォールルールをCreateします
- GitLabサーバーを`~/.ssh/known_hosts`に追加します
- CygwinとWindows間で[パスをportするには、`cygpath`ユーティリティ](https://cygwin.fandom.com/wiki/Cygpath_utility)を使用します

### ネイティブOpenSSHとPowerShellをutilityする {#use-native-openssh-and-powershell}

- [PowerShell](https://learn.microsoft.com/en-us/powershell/scripting/install/installing-powershell-on-windows?view=powershell-7.4)をインストールします
- [OpenSSH](https://learn.microsoft.com/en-us/windows-server/administration/openssh/openssh_install_firstuse?tabs=powershell#install-openssh-for-windows)をインストールしてConfigureする
- [Git for Windows](https://git-scm.com/)をインストールします
- [`pwsh`としてdefault ShellをConfigureする](https://learn.microsoft.com/en-us/windows-server/administration/OpenSSH/openssh-server-configuration#configuring-the-default-shell-for-openssh-in-windows)。正しいフル パスでExampleをアップデートします:

  ```powershell
  New-ItemProperty -Path "HKLM:\SOFTWARE\OpenSSH" -Name DefaultShell -Value "$PSHOME\pwsh.exe" -PropertyType String -Force
  ```

- `pwsh` Shellを[`config.toml`](../configuration/advanced-configuration.md)に追加します
