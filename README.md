# goJPEGmini

指定した最大長辺まで JPEG 画像を縮小し、人間の知覚画質を維持しながらファイル容量を最小化するオフラインのデスクトップアプリケーションです。

> **Status:** 開発前（仕様・UI 案 A 確定 / `1.0-dev.1`）  
> 実装はこれから着手します。詳細は [SPEC.md](SPEC.md) および [PLAN.md](PLAN.md) を参照してください。

![goJPEGmini UI Design (Concept A)](docs/ui-classic.png)

## 主な特徴

- **ドラッグ＆ドロップですぐ開始**: JPEG ファイル（`.jpg` / `.jpeg`）やフォルダをドロップ、またはファイル選択すると自動で最適化を開始します。フォルダはサブフォルダまで再帰的に探索します。
- **知覚画質ベースの自動最適化**: Google **Jpegli** でエンコードし、**SSIMULACRA2** で画質を評価しながら、目標画質を満たす最小容量の候補を自動で探索します。
- **シンプルなリサイズ**: アスペクト比を維持したまま最大長辺（既定 `1600 px`）以下へ縮小します。拡大・トリミングは行いません。
- **階層維持・安全な保存**: 入力フォルダの階層と元ファイル名を維持して指定フォルダへ出力します。元画像を保護しつつ、一時ファイル経由で安全に置換します。
- **メタデータ制御**: 設定画面（右上歯車アイコン）から `keep` / `remove_gps` / `strip` を切り替え可能です。
- **完全オフライン**: 必要なネイティブツールをアプリに同梱し、インターネット接続なしで動作します。

## 対象環境

- **Windows** x64
- **macOS** Intel (`amd64`) / Apple Silicon (`arm64`)

## 技術構成

| 領域 | 技術 |
|---|---|
| 言語 / GUI | Go / Wails v3（フレームレスウィンドウ） |
| フロントエンド | Vanilla TypeScript / HTML / CSS / SVG / Vite |
| JPEG コーデック | Google Jpegli (`cjpegli` / `djpegli`) |
| 画質評価 | libjxl SSIMULACRA2 |
| 色管理 | Little CMS 2 |
| リサイズ | Linear RGB Lanczos3 |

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
    └── ui-classic.png    # UI デザイン（案 A）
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
