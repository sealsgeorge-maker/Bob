---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: GitLab Runnerインフラストラクチャツールキット
---

{{< details >}}

- プラン:Free、Premium、Ultimate
- 提供:GitLab.com、GitLab Self-Managed、GitLab Dedicated
- ステータス:実験

{{< /details >}}

[GitLab Runnerインフラストラクチャツールキット(GRIT)](https://gitlab.com/gitlab-org/ci-cd/runner-tools/grit)は、パブリッククラウドプロバイダー上で一般的なRunnerの設定を作成および管理するために使用できるTerraformモジュールのライブラリです。

## GRITでRunnerを作成する {#create-a-runner-with-grit}

GRITを使用してAWSでLinux Dockerのオートスケールをデプロイするには:

1. GitLabとAWSへのアクセスを提供するために、以下の変数を設定します:

   - `GITLAB_TOKEN`
   - `AWS_REGION`
   - `AWS_SECRET_ACCESS_KEY`
   - `AWS_ACCESS_KEY_ID`

1. 最新の[GRITリリース](https://gitlab.com/gitlab-org/ci-cd/runner-tools/grit/-/releases)をダウンロードし、`.local/grit`に展開します。
1. `main.tf` Terraformモジュールを作成します:

   ```hcl
   module "runner" {
     source = ".local/grit/scenarios/aws/linux/docker-autoscaler-default"

     name               = "grit-runner"
     gitlab_project_id  = "39258790" # gitlab.com/josephburnett/hello-runner
     runner_description = "Autoscaling Linux Docker runner on AWS deployed with GRIT. "
     runner_tags        = ["aws", "linux"]
     max_instances      = 5
     min_support        = "experimental"
   }
   ```

1. モジュールを初期化して適用します:

   ```plaintext
   terraform init
   terraform apply
   ```

これらの手順では、GitLabプロジェクトに新しいRunnerが作成されます。Runnerマネージャーは、`docker-autoscaler` executorを使用して、`aws`および`linux`としてタグ付けされたジョブを実行します。Runnerは、ワークロードに基づいて、新しいオートスケールグループ(ASG)を通じて1～5個のVMをプロビジョニングします。ASGは、Runnerチームが所有するパブリックAMIを使用します。RunnerマネージャーとASGは両方とも、新しいVPCで動作します。すべてのリソースは、指定された値(`grit-runner`)に基づいて命名されます。これにより、単一のAWSプロジェクト内で、異なる名前を持つこのモジュールの複数のインスタンスを作成できます。

## サポートレベルと`min_support`パラメータ {#support-levels-and-the-min_support-parameter}

すべてのGRITモジュールに`min_support`の値を指定する必要があります。このパラメータは、オペレーターがデプロイメントに必要な最小サポートレベルを指定します。GRITモジュールは、`none`、`experimental`、`beta`、または`GA`のサポート指定に関連付けられています。目標は、すべてのモジュールが`GA`のステータスに到達することです。

`none`は特別なケースです。主にテストと開発を目的とした、サポート保証のないモジュール。

`experimental`、`beta`、および`ga`モジュールは、[GitLabの開発段階の定義](https://docs.gitlab.com/policy/development_stages_support/)に準拠しています。

### 責任共有モデル {#shared-responsibility-model}

GRITは、作成者(モジュールデベロッパー)とオペレーター(GRITを使用してデプロイするユーザー)間の責任共有モデルに基づいて動作します。各ロールの具体的な責任とサポートレベルの決定方法の詳細については、GORPドキュメントの[責任共有セクション](https://gitlab.com/gitlab-org/ci-cd/runner-tools/grit/-/blob/main/GORP.md#shared-responsibility)を参照してください。

## Runnerの状態を管理する {#manage-runner-state}

Runnerを保持するには:

1. モジュールをGitLabプロジェクトにチェックインします。
1. Terraformの状態をGitLab Terraform `backend.tf`に保存します:

   ```hcl
   terraform {
     backend "http" {}
   }
   ```

1. `.gitlab-ci.yml`を使用して変更を適用します:

   ```yaml
   terraform-apply:
     variables:
       TF_HTTP_LOCK_ADDRESS: "https://gitlab.com/api/v4/projects/${CI_PROJECT_ID}/terraform/state/${NAME}/lock"
       TF_HTTP_UNLOCK_ADDRESS: ${TF_HTTP_LOCK_ADDRESS}
       TF_HTTP_USERNAME: ${GITLAB_USER_LOGIN}
       TF_HTTP_PASSWORD: ${GITLAB_TOKEN}
       TF_HTTP_LOCK_METHOD: POST
       TF_HTTP_UNLOCK_METHOD: DELETE
     script:
       - terraform init
       - terraform apply -auto-approve
   ```

### Runnerを削除する {#delete-a-runner}

Runnerとそのインフラストラクチャを削除するには:

```plaintext
terrafrom destroy
```

## サポートされている設定 {#supported-configurations}

| プロバイダー     | サービス | アーチ   | OS    | executor         | 機能のサポート |
|--------------|---------|--------|-------|-------------------|-----------------|
| AWS          | EC2     | x86-64 | Linux | Dockerオートスケーラー | 実験    |
| AWS          | EC2     | Arm64  | Linux | Dockerオートスケーラー | 実験    |
| Google Cloud | GCE     | x86-64 | Linux | Dockerオートスケーラー | 実験    |
| Google Cloud | GKE     | x86-64 | Linux | Kubernetes        | 実験    |

## 高度な設定 {#advanced-configuration}

### トップレベルモジュール {#top-level-modules}

プロバイダーのトップレベルモジュールは、高度に分離された、またはオプションのRunnerの設定態様を表します。たとえば、`fleeting`と`runner`は、アクセス認証情報とインスタンスグループ名のみを共有するため、個別のモジュールです。`vpc`は、一部のユーザーが独自のVPCを提供するため、個別のモジュールです。既存のVPCを持つユーザーは、他のGRITモジュールに接続するために、一致するインプット構造を作成するだけで済みます。

たとえば、トップレベルのVPCモジュールを使用して、VPCを必要とするモジュールのVPCを作成できます:

   ```hcl
   module "runner" {
      source = ".local/grit/modules/aws/runner"
      
      vpc = {
         id         = module.vpc.id
         subnet_ids = module.vpc.subnet_ids
      }
   
      # ...additional config omitted
   }

   module "vpc" {
      source   = ".local/grit/modules/aws/vpc"
      
      zone = "us-east-1b"
      
      cidr        = "10.0.0.0/16"
      subnet_cidr = "10.0.0.0/24"
   }
   ```

ユーザーは独自のVPCを提供でき、GRITのVPCモジュールを使用する必要はありません:

   ```hcl
   module "runner" {
      source = ".local/grit/modules/aws/runner"
      
      vpc = {
         id         = PREEXISTING_VPC_ID
         subnet_ids = [PREEXISTING_SUBNET_ID]
      }
   
      # ...additional config omitted
   }
   ```

## GRITへのコントリビュート {#contributing-to-grit}

GRITは、コミュニティからのコントリビュートを歓迎します。コントリビュートする前に、次のリソースを確認してください:

### Developer Certificate of Originとライセンス {#developer-certificate-of-origin-and-license}

GRITへのすべてのコントリビュートには、[Developer Certificate of Originとライセンス](https://docs.gitlab.com/legal/developer_certificate_of_origin/)が適用されます。コントリビュートすることにより、GitLab Inc. に提出された現在および将来のコントリビュートについて、これらの利用規約に同意したことになります。

### 行動規範 {#code-of-conduct}

GRITはGitLabの行動規範に従います。これは、[コントリビューターの誓約](https://www.contributor-covenant.org)から採用されています。このプロジェクトは、バックグラウンドやアイデンティティに関係なく、誰もがハラスメントのない体験をできるように取り組んでいます。

### コントリビューションのガイドライン {#contribution-guidelines}

GRITにコントリビュートする場合は、次のガイドラインに従ってください:

- アーキテクチャ全体のデザインについては、[GORPガイドライン](https://gitlab.com/gitlab-org/ci-cd/runner-tools/grit/-/blob/main/GORP.md)を確認してください。
- [Terraformの使用に関するGoogleのベストプラクティス](https://cloud.google.com/docs/terraform/best-practices/general-style-structure)に従ってください。
- 再利用可能なモジュールアプローチに従って、複雑さと繰り返しを軽減します。
- コントリビュートに対して適切なGo言語テストを含めます。

### テストとLint {#testing-and-linting}

GRITは、品質を確保するために、いくつかのテストおよびLintツールを使用します:

- インテグレーションテスト:[Terratest](https://terratest.gruntwork.io/)を使用してTerraformプランを検証します。
- E2Eテスト:[E2Eディレクトリ](https://gitlab.com/gitlab-org/ci-cd/runner-tools/grit/-/blob/main/e2e/README.md)で利用できます。
- Terraform Lint:`tflint`、`terraform fmt`、および`terraform validate`を使用します。
- GoのLint:Goコード(主にテスト)には、[golangci-lint](https://golangci-lint.run/)を使用します。
- ドキュメント:[GitLabドキュメントスタイルガイド](https://docs.gitlab.com/development/documentation/styleguide/)に従い、`vale`と`markdownlint`を使用します。

開発環境のセットアップ、テストの実行、Lintの詳細な手順については、[CONTRIBUTING.md](https://gitlab.com/gitlab-org/ci-cd/runner-tools/grit/-/blob/main/CONTRIBUTING.md)を参照してください。

## GRITを使用するのは誰ですか? {#who-uses-grit}

GRITは、GitLabエコシステム内のさまざまなチームやサービスに採用されています:

- **[GitLab Dedicated](https://about.gitlab.com/dedicated/)**:[GitLab DedicatedのホストされたRunner](https://docs.gitlab.com/administration/dedicated/hosted_runners/)は、GRITを使用してRunnerインフラストラクチャをプロビジョニングおよび管理します。

- **GitLab Self-Managed**:GRITは、多くのGitLab Self-Managedの顧客から強く要望されています。一部の組織では、標準化された方法でRunnerのデプロイを管理するために、GRITの採用を開始しています。

組織でGRITを使用していて、このセクションで紹介したい場合は、マージリクエストを開いてください!
