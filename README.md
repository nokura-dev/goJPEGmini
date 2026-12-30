# goJPEGmini

指定した最大長辺まで JPEG 画像を縮小し、人間の知覚画質を維持しながらファイル容量を最小化するオフラインのデスクトップアプリケーションです。

> **Status:** Phase 0〜5 実装・実機確認完了（`1.0-dev.4`）  
> 詳細は [SPEC.md](SPEC.md) および [PLAN.md](PLAN.md) を参照してください。

![goJPEGmini UI](docs/ui-light-color.png)

## 主な特徴

- **ドラッグ＆ドロップですぐ開始**: JPEG ファイル（`.jpg` / `.jpeg`）やフォルダをドロップ、またはファイル選択すると自動で最適化を開始します。フォルダはサブフォルダまで再帰的に探索します。
- **知覚画質ベースの自動最適化**: Google **Jpegli** でエンコードし、**SSIMULACRA2** で画質を評価しながら、目標画質を満たす最小容量の候補を自動で探索します。
- **シンプルなリサイズ**: アスペクト比を維持したまま最大長辺（既定 `1600 px`）以下へ縮小します。拡大・トリミングは行いません。
- **階層維持・安全な保存**: 入力フォルダの階層と元ファイル名を維持して指定フォルダへ出力します。元画像を保護しつつ、一時ファイル経由で安全に置換します。
- **メタデータ制御**: 設定画面（右下歯車アイコン）から `keep` / `remove_gps` / `strip` を切り替え可能です。
- **完全オフライン**: 必要なネイティブツールをアプリに同梱し、インターネット接続なしで動作します。

## 対象環境

- **Windows** x64 (`windows-amd64`)
- **macOS** Apple Silicon (`darwin-arm64`) ※ Intel 版は対象外

## 配布・インストール

ビルド済みアーカイブはリポジトリ直下の `macos/`・`windows/` フォルダに掲載しています（macOS 上でクロスビルドして ZIP 化）。

- **Windows (`windows/goJPEGmini-1.0-dev.4-windows-x64.zip`)**: インストーラーではなく、同梱の PowerShell スクリプト `install.ps1` を実行すると、ユーザープロファイル内のアプリフォルダへ配置しスタートメニューへ登録します（管理者権限不要）。アンインストールは `.\install.ps1 -Uninstall`。
- **macOS (`macos/goJPEGmini-1.0-dev.4-macos-arm64.zip`)**: 展開後、未署名（アドホック署名）のため初回起動時に Gatekeeper でブロックされる場合は `xattr -dr com.apple.quarantine <展開先>` を実行してください。
- **Windows SmartScreen**: 未署名のため警告が表示された場合は「詳細情報」→「実行」で起動できます。
- **エラーログ**: 変換エラー発生時のみ、以下に詳細を出力します（正常時は作成されません）。
  - Windows: `%APPDATA%\goJPEGmini\errors.log`
  - macOS: `~/Library/Application Support/goJPEGmini/errors.log`

## 技術構成

| 領域 | 技術 |
|---|---|
| 言語 / GUI | Go / Wails v3（フレームレスウィンドウ） |
| フロントエンド | Vanilla TypeScript / HTML / CSS / SVG / Vite |
| JPEG コーデック | Google Jpegli (`cjpegli` / `djpegli` + インメモリ `jpegmini-helper`) |
| 画質評価 | libjxl SSIMULACRA2 |
| 色管理 | Little CMS 2 |
| リサイズ | sRGB Lanczos3（16-bit 中間処理 + しきい値付きシャープネス `0.15`） |
| 配布ビルド | macOS 上でローカルビルド（`mingw-w64` + Go クロスビルド）→ `macos/`・`windows/` ZIP |

## 予定プロジェクト構成

```text
goJPEGmini/
├── main.go
├── cmd/
│   ├── gojpegmini-cli/   # 検証用 CLI
│   └── benchmark/        # 画質・容量ベンチマーク
├── internal/
│   ├── app/              # Wails bindings / events
│   ├── optimizer/        # 自動画質探索
│   ├── codec/            # Jpegli / SSIMULACRA2 / バイナリ解決・実行
│   ├── imageproc/        # Orientation / 色管理 / リサイズ
│   ├── metadata/         # EXIF / ICC / XMP / IPTC
│   ├── storage/          # パス解決・安全な保存
│   ├── jobs/             # 再帰探索・キュー・並列処理
│   ├── config/
│   └── stats/
├── frontend/             # UI (TypeScript / HTML / CSS / SVG)
├── bin/                  # OS/arch 別の同梱バイナリ
└── docs/
    └── ui-light-color.png # UI スクリーンショット（ライトテーマ）
```

## ロードマップ

- **Phase 0**: UI プロトタイプ・Wails v3 技術検証
- **Phase 1**: 圧縮エンジン（Jpegli / SSIMULACRA2）PoC・検証用 CLI・ベンチマーク
- **Phase 2**: フォルダ探索・ジョブキュー・並列処理・設定/統計基盤
- **Phase 3**: Wails GUI 統合
- **Phase 4**: クロスプラットフォーム品質検証
- **Phase 5**: OSS 公開・配布

各工程の詳細と完了条件は [PLAN.md](PLAN.md) をご覧ください。

## ドキュメント

- [SPEC.md](SPEC.md) — ソフトウェア仕様書
- [PLAN.md](PLAN.md) — 実装計画・ロードマップ

## ライセンス

**[MIT License](LICENSE)**  
同梱する外部ライブラリ（Jpegli、libjxl、Little CMS、Wails 等）のライセンス条件は `THIRD_PARTY_NOTICES` に表記する予定です。

> 本プロジェクトは独立した OSS であり、既存の商用製品 JPEGmini とは関係ありません。
