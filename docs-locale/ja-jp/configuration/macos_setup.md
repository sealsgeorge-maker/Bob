---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: macOS Runnerのセットアップ
---

macOS RunnerでCI/CDジョブを実行するには、次の手順を順番に実行します。

完了すると、GitLab RunnerがmacOSマシン上で実行され、個々のRunnerがジョブを処理できるようになります。

- システムShellをBashに変更します。
- Homebrew、rbenv、GitLab Runnerをインストールします。
- rbenvを設定し、Rubyをインストールします。
- Xcodeをインストールします。
- Runnerを登録します。
- CI/CDを設定します。

## 前提要件 {#prerequisites}

はじめる前に:

- macOSの最新バージョンをインストールします。このガイドは11.4で開発されました。
- ターミナルまたはSSHでマシンにアクセスできることを確認してください。

## システムShellをBashに変更 {#change-the-system-shell-to-bash}

新しいバージョンのmacOSには、デフォルトのShellとしてZshが付属しています。Bashに変更する必要があります。

1. マシンに接続し、デフォルトのShellを確認します。

   ```shell
   echo $SHELL
   ```

1. 結果が`/bin/bash`でない場合は、次を実行してShellを変更します。

   ```shell
   chsh -s /bin/bash
   ```

1. パスワードを入力します。
1. ターミナルを再起動するか、SSHを使用して再接続します。
1. `echo $SHELL`を再度実行します。結果は`/bin/bash`になるはずです。

## Homebrew、rbenv、GitLab Runnerをインストール {#install-homebrew-rbenv-and-gitlab-runner}

Runnerがマシンに接続してジョブを実行するには、特定の環境オプションが必要です。

1. [Homebrew](https://brew.sh/) [パッケージ管理システム](https://brew.sh/)をインストールします。

   ```shell
   /bin/bash -c "$(curl "https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh")"
   ```

1. Ruby [バージョン](https://github.com/rbenv/rbenv) [管理](https://github.com/rbenv/rbenv)システムである[`rbenv`](https://github.com/rbenv/rbenv)とGitLab Runnerをセットアップします。

   ```shell
   brew install rbenv gitlab-runner
   brew services start gitlab-runner
   ```

## rbenvを設定し、Rubyをインストール {#configure-rbenv-and-install-ruby}

rbenvを設定し、Rubyをインストールします。

1. rbenvをBash環境に追加します。

   ```shell
   echo 'if which rbenv > /dev/null; then eval "$(rbenv init -)"; fi' >> ~/.bash_profile
   source ~/.bash_profile
   ```

1. Ruby 3.3.xをインストールし、マシンのグローバル デフォルトとして設定します。

   ```shell
   rbenv install 3.3.4
   rbenv global 3.3.4
   ```

## Xcodeをインストール {#install-xcode}

Xcodeをインストールして設定します。

1. 次のいずれかの場所に移動して、Xcodeをインストールします。

   - Apple App Store。
   - [Appleデベロッパーポータル](https://developer.apple.com/download/all/?q=xcode)。
   - [`xcode-install`](https://github.com/xcpretty/xcode-install)。このプロジェクトは、コマンドラインからさまざまなApple依存関係を簡単にダウンロードできるようにすることを目的としています。

1. ライセンスに同意し、推奨される追加コンポーネントをインストールします。これを行うには、Xcodeを開いてプロンプトに従うか、ターミナルで次のコマンドを実行します。

   ```shell
   sudo xcodebuild -runFirstLaunch
   ```

1. Xcodeがビルド中に適切なコマンドラインツールを読み込むように、アクティブなデベロッパー ディレクトリを更新します。

   ```shell
   sudo xcode-select -s /Applications/Xcode.app/Contents/Developer
   ```

### プロジェクトRunnerを作成して登録 {#create-and-register-a-project-runner}

[プロジェクト](https://docs.gitlab.com/ci/runners/runners_scope/#create-a-project-runner-with-a-runner-authentication-token)Runnerを[作成](https://docs.gitlab.com/ci/runners/runners_scope/#create-a-project-runner-with-a-runner-authentication-token)して[register](https://docs.gitlab.com/ci/runners/runners_scope/#create-a-project-runner-with-a-runner-authentication-token)します。

Runnerを作成してregisterするとき:

- GitLabで、`macos` tagを追加して、macOSジョブがこのmacOSマシンで実行されるようにします。
- コマンドラインで、`shell`を[executor](../executors/_index.md)として選択します。

Runnerをregisterすると、成功メッセージがコマンドラインに表示されます。

```shell
> Runner registered successfully. Feel free to start it, but if it's running already the config should be automatically reloaded!
```

Runnerを表示するには:

1. 左側のサイドバーで、**検索または移動先**を選択し、**プロジェクト**または**グループ**を見つけます。
1. **設定 &gt; CI/CD**を選択します。
1. **Runners**を**展開（する）**。

### CI/CDを設定 {#configure-cicd}

GitLabプロジェクトで、CI/CDを設定し、ビルドを開始します。このサンプル`.gitlab-ci.yml`ファイルを使用できます。tagが、Runnerをregisterするために使用したtagと一致することを確認します。

```yaml
stages:
  - build
  - test

variables:
  LANG: "en_US.UTF-8"

before_script:
  - gem install bundler
  - bundle install
  - gem install cocoapods
  - pod install

build:
  stage: build
  script:
    - bundle exec fastlane build
  tags:
    - macos

test:
  stage: test
  script:
    - bundle exec fastlane test
  tags:
    - macos
```

macOS Runnerがプロジェクトをビルドするようになりました。
