[English](README.md) | [简体中文](README_ZH.md) | 日本語 | [한국어](README_KO.md) | [Deutsch](README_DE.md) | [Français](README_FR.md)

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="MineDeck ロゴ">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">インストール不要・単一実行ファイルで動作する Minecraft: Java Edition サーバー構築・管理ツール</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest"><img alt="最新安定版" src="https://img.shields.io/github/v/release/Trasperioooooon/MineDeck"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/releases"><img alt="累計ダウンロード数" src="https://img.shields.io/github/downloads/Trasperioooooon/MineDeck/total"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/stargazers"><img alt="GitHub Stars" src="https://img.shields.io/github/stars/Trasperioooooon/MineDeck"></a>
  <a href="LICENSE"><img alt="ライセンス" src="https://img.shields.io/github/license/Trasperioooooon/MineDeck"></a>
</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest">ダウンロード</a> ·
  <a href="https://minedeck.cn/en/">公式サイト (英語)</a> ·
  <a href="https://minedeck.cn/en/docs/">ドキュメント (英語)</a>
</p>

MineDeck は、Windows 向けに設計されたポータブルな Minecraft: Java Edition サーバー構築・管理ツールです。単一の実行ファイル `MineDeck.exe` を配置するだけで、Java とサーバーコアの自動導入、MOD パックのインポート、トンネリングによるマルチプレイ公開、ローカル起動診断などをまとめて行えます。

> **UI 言語について**: 現在、アプリ本体の画面表示は **簡体字中国語のみ** に対応しています。

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="MineDeck サーバー一覧画面"></p>

## 主な特徴

- **単一ファイル・環境構築不要**: インストーラーも事前の Java 導入も不要です。設定・サーバー・バックアップはすべて実行フォルダ内に自己完結し、システムの環境変数を変更しません。
- **12 種類のサーバーコアと Java 自動準備**: Vanilla・Paper・Purpur・Leaves・Folia・Fabric・NeoForge・Forge・Mohist・Taiyitist（旧 Banner）・Velocity・Waterfall に対応（Minecraft 1.12.2〜最新正式版、26.x 含む）。バージョンに合ったポータブル Java を自動導入します。
- **MOD パック導入とサーバー移行**: Modrinth・CurseForge・配布用サーバーパックの直接インポート、既存ワールドからの新規作成や差し替え、既存サーバーフォルダの取り込み、`.mdpack` による別 PC への移行に対応しています。
- **日常運用と自動保護**: 色分けコンソール、`server.properties` やプロキシ設定の編集、オンラインバックアップ、スケジュール実行、クラッシュ時の自動再起動を標準搭載しています。
- **トンネリングとリモート管理**: OpenFrp・SakuraFrp・独自 `frps` を内蔵管理でき、LAN 公開、パスワード保護付きの LAN ブラウザ管理、ローカル HTTP API・Webhook にも対応します。
- **オフライン起動診断と任意導入の AI**: AI を使わずに 13 種類の代表的な起動エラーをローカルで診断できます。自身の API キーやローカル Ollama を設定した場合のみ、AI アシスタント・ゲーム内 `@AI`・AI コンパニオン・MCP 連携を利用できます。

## ダウンロードとクイックスタート

1. [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases/latest) から安定版（`Latest`）の `MineDeck.exe` をダウンロードし、専用の空フォルダに配置します。
2. `MineDeck.exe` を起動します。商用コード署名がないため Windows SmartScreen が表示された場合は、「詳細情報 → 実行」を選択するか、ソースコードからビルドしてください。
3. **新規サーバー作成**（`新建服务器`）からコア・Minecraft バージョン・ビルドを選び、Minecraft EULA に同意して作成します。Java とコアの準備完了後、**起動**（`启动`）を押すとサーバーが立ち上がります。
4. 同一 LAN 内なら `ローカルIP:ポート` で接続できます。外部からの接続には、作成ウィザードまたはサーバー詳細の **マルチプレイ**（`联机`）タブでトンネルを設定し、公開アドレスを共有してください。

## システム要件

- **対応 OS**: Windows 10 / 11（64-bit・安定版）。ホスト音声共有のプロセス単位キャプチャには Windows 11 が必要です（Windows 10 はシステム全体の音声のみ対応）。
- **動作環境**: Java の事前インストールは不要です。ウィンドウ表示には Microsoft Edge WebView2 を使用し、未導入環境では既定のブラウザで自動的に開きます。
- **UI 言語**: 簡体字中国語のみ。
- **ネットワーク・外部キー（任意）**: サーバーおよび Java のダウンロードにインターネット接続が必要です。CurseForge の自動ダウンロードには CurseForge API キー、AI 機能には各プロバイダの API キーまたはローカル Ollama が必要です。

## ドキュメント・関連リンク

- **完全版 README**: [English](README.md) / [简体中文](README_ZH.md)（詳細機能・ソースビルド手順・テスト版プレビューはこちら）
- **公式ドキュメント**: [minedeck.cn/en/docs/](https://minedeck.cn/en/docs/)（英語） / [minedeck.cn/docs/](https://minedeck.cn/docs/)（簡体字中国語）
- **リリース一覧**: [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases)（安定版 `Latest` およびテスト版 `Pre-release`）
- **不具合報告・要望**: [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues)（API キーやトークンなどの認証情報は絶対に貼り付けないでください）

## ライセンスと免責事項

- **本体（v3.2.5 以降）**: [GNU AGPL-3.0](LICENSE)（`AGPL-3.0-only`）。v3.2.4 以前のリリースは MIT ライセンス（[docs/许可/MIT-v3.2.4及以前.txt](docs/许可/MIT-v3.2.4及以前.txt)）が適用されます。
- **付属 MOD**: コンパニオン MOD（`companion/`、サードパーティ表記は [companion/LICENSE-NOTICE.md](companion/LICENSE-NOTICE.md)）および音声ブリッジ MOD（`bridge/voicechat/`）は MIT ライセンスです。
- **内蔵フォント**: 同梱の Geist・Geist Mono・Noto Sans SC サブセットは [SIL Open Font License 1.1](https://openfontlicense.org/)（[`internal/web/ui/fonts/`](internal/web/ui/fonts/)）に従います。
- **OpenFrp に関する表記**: OpenFrp 連携機能は [OpenFrp OPENAPI](https://github.com/ZGIT-Network/OPENFRP-APIDOC) を利用しています。本プロジェクトはコミュニティによって開発されており、OpenFrp 公式はノード障害以外の技術サポートを行いません。
