---
stage: Verify
group: Runner
info: このページに関連するステージ/グループに割り当てられた技術ライターを確認するには、https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments をご覧ください
title: パッケージイテレーション
---

`PACKAGES_ITERATION` 変数は `deb` および `rpm` パッケージのイテレーションを設定するために使用されます。`fpm` のヘルプによると：

> --iteration パッケージに与えるイテレーション。RPM ではこれを 'release' と呼びます。FreeBSD では 'PORTREVISION' と呼びます。Debian では 'Debian_revision' と呼びます。

`PACKAGES_ITERATION` 変数は、破損したパッケージがリリースされた場合に手動で増加させることを意図しています。
パッケージを削除して再リリースする代わりに、イテレーションを増加させて新しいパッケージをリリースすることができます。

mage ターゲット `package:verifyIterationVariable` は、`PACKAGES_ITERATION` 変数がブランチ間で正しく設定されていることを確認するために使用されます。
`PACKAGES_ITERATION` を管理するルールについては、`VerifyIterationVariable` 関数のドキュメントをお読みください。

ワークフローは以下の通りです：

- `main` では、`PACKAGES_ITERATION` の値は常に `1` です。
- 安定ブランチが作成されると、`PACKAGES_ITERATION` の値は `1` になります。
- 安定ブランチからタグが作成されると、`PACKAGES_ITERATION` の値は `1` になります。
- 新しいパッケージをリリースする必要がある場合
  - タグは削除されます
  - 安定ブランチで `PACKAGES_ITERATION` の値が増加されます
  - タグが再作成されます
  - 安定ブランチを main にマージする必要がある場合は、事前に `PACKAGES_ITERATION` の値を `1` に設定します。そうしないと、イテレーションチェックが失敗するため、`package` ジョブが失敗します

## 将来のイテレーション

パッケージクラウドパッケージをチェックすることでイテレーションチェックを自動化することもできますが、技術的には最高のイテレーションを確実に把握するためにすべてをチェックする必要があります。これにより、その値から増加させることができます。これは CI 時間の観点から時間がかかると思われます。現時点では手動アプローチを維持します。