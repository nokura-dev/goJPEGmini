# goJPEGmini — Software Specification

- Version: 0.6
- Date: 2026-12-31
- Status: Phase 0〜5実装・macOS/Windows実機確認完了

## 1. 目的

JPEG画像を指定した最大長辺まで縮小し、人間の知覚画質をできるだけ維持しながらファイル容量を最小化する、オフラインのデスクトップアプリケーションを開発する。既存のJPEGminiの簡潔な操作性とダークUIを参考にするが、独立したOSSとして実装する。

## 2. 確定仕様

| 項目 | 仕様 |
|---|---|
| アプリ名 | goJPEGmini |
| 対象OS | Windows、macOS |
| 開発言語・GUI | Go / Wails |
| UI言語 | 英語 |
| 入出力 | JPEG (.jpg / .jpeg、大文字小文字不問) |
| 入力方法 | ファイル・フォルダのドラッグ＆ドロップ、複数ファイル選択 |
| フォルダ探索 | サブフォルダを含め常に再帰探索 |
| 処理開始 | ドロップまたはファイル選択後に自動開始 |
| リサイズ | 常に有効、最大長辺を単一のpx値で指定 |
| アスペクト比 | 維持。拡大・トリミングなし |
| 画質 | 画像単位の知覚画質評価に基づく自動最適化 |
| 優先順位 | 画質・圧縮効率を優先（速度は二次的） |
| 出力先 | ユーザー指定フォルダ |
| 出力階層 | 入力フォルダ階層を維持 |
| 出力名 | 元ファイル名・拡張子を維持 |
| 同名出力 | 常に上書き（元画像保護を優先） |
| 容量増加時 | 元画像より大きくなっても変換結果を保存 |
| メタデータ | 設定で保持・GPS除去・削除を切り替え |
| プレビュー | 不要 |
| 通信 | 処理にインターネット接続不要 |
| 公開 | OSS |

## 3. UI設計（案A）

参考デザイン: [docs/ui-classic.png](docs/ui-classic.png)（案A画像。元のルート配置 `design.png` から移動）。

JPEGmini風のチャコールグレーの背景、ターコイズのアクセント、重ねた写真フレームを採用する。写真フレームは装飾であり、入力画像のプレビューではない。初期ウィンドウサイズは800 × 650 logical pxを暫定値とし、文字の重なりがない最小サイズを実機確認で決定する。

### 3.1 メイン画面

| 領域 | 表示・操作 |
|---|---|
| タイトルバー | フレームレス（goJPEGmini、OSのウィンドウ操作、上部領域と一体化） |
| 右下 | 控えめな歯車アイコン（メタデータ設定、統計リセット等の補助設定） |
| 上部 | 累計削減容量、`TOTAL SPACE SAVED` |
| 中央 | 重ねた写真フレーム、`DROP JPEG FILES / FOLDERS HERE`、補助文 `Optimize your photos automatically` |
| 下部左・上段 | `MAX LONG EDGE`、数値入力、`px` |
| 下部左・下段 | `QUALITY TARGET`、ドロップダウン、`SSIMULACRA2 (perceptual quality)` |
| 下部中央 | 円形プログレスバー、処理枚数 `PHOTOS`、削減率 `REDUCED`、削減容量 `MB SAVED`、＋ボタン |
| 下部右 | `OUTPUT FOLDER`、フォルダパス（初期値は空欄）、`Browse...` ボタン |

最大長辺・画質・出力先は設定ダイアログを開かず直接変更できる。画質のUIプリセットは High (85) / Excellent (88) / Maximum (90) の3段階（既定88）。これらはSSIMULACRA2目標値であり、JPEG品質パラメータやパーセントではない。

メタデータ設定、統計リセット等はウィンドウ右下の控えめな歯車アイコンから補助設定画面を開いて操作する。

### 3.2 コンポーネントと実装

| コンポーネント | 方式 |
|---|---|
| 数値入力 | HTML input type=number、正整数バリデーション |
| 画質選択 | HTML select、CSSによるダークスタイル |
| フォルダパス | 読み取り専用テキスト、長いパスは省略・ツールチップ |
| Browse | Wailsのネイティブディレクトリ選択ダイアログ |
| ＋ | Wailsのネイティブ複数ファイル選択ダイアログ |
| ファイルドロップ | WailsのOSファイルドロップ機構（実パス取得） |
| 円形メーター | SVG stroke-dasharray / stroke-dashoffset、CSS |
| 写真フレーム | HTML / CSS transform、shadow |
| レイアウト | CSS Grid / Flexbox、HiDPI対応 |
| タイトルバー | Wails frameless window |
| 進捗通知 | Wails Go bindings / events |

Vanilla TypeScript + HTML + CSS + SVGを採用し、React/Vueは不要とする。OSごとのWebView差異、キーボードフォーカス、アクセシビリティを確認する。正確なWails APIは採用バージョンの公式資料で確認する。

### 3.3 状態と操作

- Idle: ドロップ待機、設定編集可能。
- Drag over: ドロップ領域を強調する。
- Awaiting output: 出力先が未設定・無効ならフォルダ選択を要求。キャンセル時は書き込みしない。
- Processing: 自動処理、進捗・成功枚数・容量を更新。追加ドロップはキューに追加する。キャンセル操作を提供（表示方法はUI試作で確定）。
- Completed: 結果とエラー件数を表示し、出力先を開く操作を提供する。
- Error: 個別エラーを記録し他画像の処理を継続する。

処理中の設定変更は既存ジョブに反映せず、新規ジョブに適用する（設定スナップショット方式、暫定）。円周の表示は処理進捗、中央のREDUCEDは容量削減率とし混同しない。処理済み件数と総件数を確認可能にする。容量増加時は負数で表示する（例：`-2.40 MB SAVED`）。処理中にウィンドウを閉じた場合は確認ダイアログを出さず即キャンセルし、完了済みの出力を残して一時領域を削除する。

## 4. 技術アーキテクチャ

| 分類 | 採用予定 |
|---|---|
| Go | 1.26系を候補とし対応安定版を固定 |
| GUI | Wails v3（安定版・APIを確認してバージョン固定） |
| Frontend | Vanilla TypeScript / HTML / CSS / SVG / Vite |
| JPEG codec | Google Jpegli (cjpegli / djpegli) |
| 画質評価 | libjxlのSSIMULACRA2 |
| 色管理 | Little CMS 2 |
| リサイズ | sRGBでのLanczos3（16-bit中間処理）＋しきい値付き軽量シャープネス |
| 中間画像 | 可逆PNG（精度・色管理情報の保持を検証） |
| ネイティブ連携 | os/exec + context、バージョン固定の同梱バイナリ |
| 設定・統計 | JSON |
| 並列処理 | Goroutine / bounded worker pool |
| CI/CD・配布 | GitHub Actions 不使用。macOS 上でビルド・クロスビルド（`mingw-w64` + Go）し、ZIP をリポジトリ直下の `macos/`・`windows/` へ配置 |
| OSSライセンス | MIT |

初期対象アーキテクチャは **Windows x64（`windows-amd64`）** および **macOS Apple Silicon（`darwin-arm64`）**。macOS Intel（`darwin-amd64`）および Windows ARM64 は対象外とする。Windows 配布はインストーラーではなく、exe 本体・ネイティブバイナリ・ライセンス文書・ユーザープロファイル配下のアプリフォルダへのインストールおよびスタートメニュー登録を行う PowerShell スクリプト（`install.ps1`）を同梱した ZIP とする。ネイティブツールを同梱しユーザーによる追加インストールを不要とする。Wails 自体の OS ランタイム要件は別途明示する。

```mermaid
flowchart TD
    UI[HTML / CSS / SVG / TypeScript] <--> W[Wails bindings / events]
    W <--> APP[Go application / job queue]
    APP --> OPT[Optimizer]
    APP --> CFG[Config / statistics]
    OPT --> IMG[Image normalization / resize]
    OPT --> CODEC[Jpegli / SSIMULACRA2]
    IMG --> CMS[Little CMS]
    OPT --> META[Metadata]
    OPT --> FS[Safe storage]
```

GUI、圧縮エンジン、ファイル処理を分離する。エンジンはCLIとGUIの双方から利用でき、Wailsに依存しない。

## 5. 画像処理パイプライン

1. JPEGヘッダー・入力サイズ・形式検証、EXIF・ICC等抽出。
2. JpegliによるJPEGデコード。
3. EXIF Orientation（1〜8）に基づく回転・反転補正。ICCによる色管理。
4. Linear RGBに変換しLanczos3で長辺制限リサイズ。拡大なし。
5. sRGB等の採用出力色空間へ戻し、可逆の基準画像を作成。
6. 同じ基準画像からJpegliで複数候補を生成し、SSIMULACRA2で評価。
7. 目標画質を満たす最小容量の評価済み候補を選択。
8. メタデータを再構築し、最終JPEGのデコード、寸法、色情報を検証。
9. 安全に保存し、保存成功後に統計を更新。

繰り返しJPEG再圧縮を行わない。評価はリサイズ済み基準画像に対して行い、リサイズによる意図的な情報減少とJPEG圧縮劣化を区別する。

### 5.1 リサイズ

```text
scale = min(1, maxLongEdge / max(width, height))
newWidth  = max(1, round(width  * scale))
newHeight = max(1, round(height * scale))
```

幅・高さはEXIF補正後の値とし、丸め後も最大長辺以下であることを保証する。最大長辺は正整数、既定1600。補間は16-bit浮動小数点精度のsRGB Lanczos3（`srgb-lanczos3`）とし、リサイズ後にしきい値付きアンシャープマスク（既定 amount=`0.15`, threshold=`8` on 0..255 scale）を適用して微細エッジを維持しつつ暗部ノイズ増幅を防ぐ。入力画像の画素数制限は1億画素を暫定上限とし、実メモリ制約を優先する。

| 入力 | 最大長辺1600での出力 |
|---|---|
| 6000 × 4000 | 1600 × 1067 |
| 4000 × 6000 | 1067 × 1600 |
| 4000 × 3000 | 1600 × 1200 |
| 800 × 600 | 800 × 600 |

### 5.2 色管理

出力sRGB統一を暫定案とする。ただし画質優先の観点から、Adobe RGB / Display P3等の元色域を維持する方式もPoCで比較し、色域圧縮の問題を検証する。

- sRGB: 正しい色空間情報で処理。
- Adobe RGB / Display P3: ICCを用いた変換または色域保持。
- ICCなしRGB: sRGBを既定仮定（EXIF色空間情報も確認）。
- CMYK: 有効なICCがあれば変換可否を検証。ICCなしは初期版でエラー。
- 不正ICC: 黙って誤った色に変換しない。安全なエラーまたは明示的な警告。
- 出力ICCは実際の出力色空間と整合させる。元ICCを無条件にコピーしない。
- デコーダー・色変換・評価ツール間で色管理が二重に適用されないことを検証する。

## 6. 自動画質探索

| パラメータ | 暫定値 |
|---|---|
| 目標SSIMULACRA2 | 88.0（UIで変更可） |
| JPEG品質探索範囲 | 整数1〜100 |
| 初回品質候補 | 90（境界確認では100も評価） |
| 最大試行 | 全モード合計32回 / 画像 |
| 探索パラメータ | `cjpegli --distance`（小数精度連続探索、互換として `--quality` も維持） |
| 補助評価 | `butteraugli_main`（同容量時のタイブレーク・記録） |
| 色差間引き | 4:4:4優先（未達時のみ4:2:0へフォールバック） |
| Progressive level | 2 |
| XYB JPEG | 無効（互換性重視） |
| 探索 | 二分探索（distance連続探索 / quality＋近傍探索） |

### 6.1 アルゴリズム

- 4:4:4と4:2:0に探索予算を配分（初期案は各16回、未使用予算は他方に利用可）。
- 各モードでQ=100やQ=90を評価し、二分探索で閾値近傍を求める。
- 閾値近傍の未評価品質を追加評価する。画質と品質値の厳密な単調性を仮定しない。
- Q=100で未達でも即座に除外せず、残予算内で他の品質値を調べる。
- 同一条件の候補を再評価しない。試行数の上限、キャンセル、タイムアウトを厳守する。
- 目標以上の全評価済み候補から最小ファイル容量を選択。同容量なら高スコアを優先し、さらに同点なら決定的な順序で選ぶ。
- 目標を満たす候補がない場合は最高スコア（同点なら最小容量）を採用し、`TargetMet=false` と警告を返す。
- 有効な候補が一つもない場合はエラー。評価不能な候補を黙って採用しない。
- サイズ増加でも保存する。ただし書き込み安全性の要件を満たすこと。

探索は評価済み候補における最適化であり、全品質・全モードの大域的最小値を保証しない。スコア90は視覚的無劣化を保証しない。32回の予算・色差間引き・目標値は実測により確定する。比較は可能な限り最終出力に付与するメタデータの容量も考慮する。

### 6.2 ネイティブツール呼び出し案

```bash
djpegli input.jpg decoded.png
cjpegli reference.png candidate.jpg --quality=90 --chroma_subsampling=444 --progressive_level=2
ssimulacra2 reference.png candidate.jpg
```

上記は想定CLI。採用コミットのビルドで引数、PNG精度、色差間引き、評価対象形式、スコア出力形式を必ず検証する。シェル経由ではなく `exec.CommandContext` で引数を個別に渡す。絶対パスの信頼できる同梱ツールを使用し、終了コード・標準出力・標準エラー・タイムアウトを管理する。NaN / Inf / 不正スコアはエラー。Windowsのコンソール表示抑制と子プロセス終了も検証する。

## 7. メタデータ

| 項目 | keep | remove_gps | strip |
|---|---|---|---|
| EXIF撮影日時・カメラ情報 | 保持 | 保持 | 削除 |
| GPS EXIF | 保持 | 削除 | 削除 |
| IPTC / XMP | 保持 | 位置情報除去 | 削除 |
| ICC | 出力色空間と整合 | 同左 | 同左 |
| Orientation | 1へ正規化 | 1へ正規化 | 削除 |
| EXIF画像サイズ | 更新 | 更新 | 削除 |
| EXIF旧サムネイル | 削除 | 削除 | 削除 |

MakerNote等の安全に再構築できない項目は保持可否を検証し、保持不能時に警告する。`remove_gps`ではEXIFだけでなくXMP/IPTC等の位置関連情報を検証し、除去できない場合は成功と偽らない。`strip`は色管理やJPEGデコードに必須の情報を削除しない。

## 8. ファイル処理

### 8.1 出力パス

直接選択したファイルは出力先直下へ。フォルダ入力はドロップルート名を含めて相対階層を維持する（ルート名保持は設計判断）。

```text
Input:  Photos/Tokyo/IMG_001.jpg
Output: Optimized/Photos/Tokyo/IMG_001.jpg
```

- パスの区切りは `filepath` でOSに合わせる。
- シンボリックリンク、junction/reparse pointによる循環・出力先逸脱を防ぐ。初期版ではリンクされたフォルダを探索しない。
- 出力先が入力ツリー内なら出力サブツリーを探索対象から除外する。入力ルートと出力ルートが同一で安全性が確保できない場合は拒否する。
- 入力・出力の同一性は正規化パスだけでなく、既存ファイルの同一性（hard link等）も確認する。元ファイル自身への保存は拒否。
- 同一出力パスに対する複数ジョブは直列化する。同一バッチ内の出力衝突（別フォルダ由来の同名ルートフォルダや、直接選択ファイルとフォルダ内ファイルの同名衝突を含む）も含め、受付順で上書きし、最後に成功した出力を残す。
- 同名衝突で別の入力原本を破壊しないよう、バッチ内の入力パスとの衝突も検査する。

### 8.2 安全な保存

出力先と同一ファイルシステムに一時ファイルを作成し、デコード・画像寸法等の検証後、OSに応じた安全な置換を行う。既存ファイルを先に削除しない。置換前にエラーまたはキャンセルが発生した場合は旧ファイルを維持する。Unix系OSでは `os.CreateTemp` の既定権限（`0600`）のままにならないよう、置換前に権限を `0644`（`rw-r--r--`）へ設定する。WindowsとmacOSそれぞれの置換API・ロック・失敗条件をテストする。一時領域はジョブ単位で分離し、終了・キャンセル時に削除する。

## 9. 並列処理・リソース管理

- ファイル単位でWorker Poolを構成し、同一画像の探索は原則逐次実行。
- worker=0は自動設定とし、OSの高性能コア数（Pコア数: macOS `hw.perflevel0.physicalcpu`、Windows `GetLogicalProcessorInformationEx` の `EfficiencyClass`）をCGOなしで自動検出し、検出数を全数使用する。
- 最大入力画素数は暫定100,000,000。デコード前に寸法・整数オーバーフロー・推定メモリを確認。
- 外部プロセス、メモリ、一時ディスク容量に上限を設ける。
- `context.Context`で待機・処理をキャンセルできる。完了済みの出力は残す。
- 画像単位の失敗を隔離し、残りを継続する。

## 10. Go API設計

以下は論理インターフェース案であり、型は各パッケージに適切に配置する。

```go
type MetadataMode string
const (
    MetadataKeep      MetadataMode = "keep"
    MetadataRemoveGPS MetadataMode = "remove_gps"
    MetadataStrip     MetadataMode = "strip"
)

type Subsampling string
const (
    Subsampling444 Subsampling = "444"
    Subsampling420 Subsampling = "420"
)

type OptimizeOptions struct {
    MaxLongEdge int
    TargetScore float64
    MaxAttempts int
    MetadataMode MetadataMode
}

type EncodeOptions struct {
    Quality int
    Subsampling Subsampling
    ProgressiveLevel int
}

type Encoder interface {
    Encode(ctx context.Context, src, dst string, opts EncodeOptions) error
}

type QualityEvaluator interface {
    Evaluate(ctx context.Context, reference, compressed string) (float64, error)
}

type Candidate struct {
    Path string
    Quality int
    Subsampling Subsampling
    ProgressiveLevel int
    SizeBytes int64
    Score float64
}

type OptimizeResult struct {
    SourcePath, OutputPath string
    OriginalWidth, OriginalHeight int
    OutputWidth, OutputHeight int
    OriginalBytes, OutputBytes, SavedBytes int64
    ReductionRate float64
    QualityScore float64
    TargetMet bool
    JPEGQuality int
    Subsampling Subsampling
    Attempts int
    Elapsed time.Duration
    Warnings []string
}

type Progress struct {
    Stage string
    Attempt, MaxAttempts int
    CurrentScore, BestScore float64
    BestBytes int64
    Fraction float64
}

type ProgressFunc func(Progress)

func (o *Optimizer) Optimize(ctx context.Context,
    sourcePath, outputPath string, options OptimizeOptions,
    progress ProgressFunc) (OptimizeResult, error)
```

`Fraction`は0〜1、`ReductionRate`も比率（表示時に100倍）。削減量は符号付き。進捗ステージは decoding / normalizing / resizing / optimizing / metadata / saving / completed。探索試行数の比率は全体進捗の一部とし、早期終了・失敗時も整合した表示にする。

### 10.1 Wails公開API（論理名）

| API | 機能 |
|---|---|
| AddFiles(paths) | ファイル・フォルダのキュー投入 |
| SelectFiles() | 複数ファイル選択 |
| SelectOutputFolder() | 出力先選択 |
| CancelProcessing() | 処理キャンセル |
| GetSettings() / SaveSettings(settings) | 設定取得・検証・保存 |
| GetStatistics() / ResetStatistics() | 累計統計取得・リセット |
| OpenOutputFolder() | OS標準ファイルマネージャーで開く |

イベント名は `job:progress`, `job:result`, `batch:progress`, `batch:completed` 等を候補とする。各イベントにjob ID / batch IDを持たせ、古いイベントとの混同を防止。実際のバインディング・イベント構文はWails採用版で確定する。

## 11. 設定・統計

`config.json` 初期案：

```json
{
  "version": 1,
  "export": { "directory": "" },
  "resize": { "maxLongEdge": 1600 },
  "optimization": { "targetScore": 88, "maxAttempts": 32, "workers": 0 },
  "metadata": { "mode": "keep" },
  "window": { "width": 800, "height": 650 }
}
```

出力先 `export.directory` の初期値は空欄（`""`）とし、未設定のまま投入された場合はフォルダ選択ダイアログを表示する。

再帰探索・常時リサイズ・常時上書きは確定仕様のため設定項目にしない。`resize.enabled`、`input.recursive`、`export.collisionPolicy` は旧案から廃止する。

設定保存場所は `os.UserConfigDir()/goJPEGmini/`。Windowsは `%APPDATA%`、macOSは `~/Library/Application Support/` 配下。設定破損時はユーザー通知と安全な既定値復旧を行う。設定・統計は別JSONファイルとし、安全な置換で保存する。

統計は保存成功した処理のみ集計する。削減容量 = originalBytes - outputBytes、削減率 = 削減容量 / originalBytes。バッチ削減率は個別率の平均ではなく総容量で計算する。累計は符号付きの削減量合計（実際のディスク空き容量ではない）。GB/MBは10進単位を暫定採用。同一ファイル再処理は新規処理として加算する暫定方針。失敗・キャンセル件数は別に記録する。

## 12. プロジェクト構成

```text
goJPEGmini/
├── main.go
├── go.mod / go.sum
├── Taskfile.yml
├── SPEC.md / PLAN.md
├── README.md / LICENSE / THIRD_PARTY_NOTICES
├── cmd/
│   ├── gojpegmini-cli/main.go
│   └── benchmark/main.go
├── internal/
│   ├── app/          # Wails binding / events
│   ├── optimizer/    # options, result, search, candidate
│   ├── codec/        # JPEG encoder/decoder, SSIMULACRA2, binary resolver/executor
│   ├── imageproc/    # orientation, colorspace, resize
│   ├── metadata/    # EXIF, ICC, XMP, IPTC
│   ├── storage/     # paths, workspace, atomic replace
│   ├── jobs/        # scanner, queue, worker
│   ├── config/
│   └── stats/
├── frontend/
│   ├── index.html / package.json
│   └── src/         # main.ts, settings.ts, progress.ts, style.css
├── bin/             # build-generated platform binaries
│   ├── windows-amd64/
│   ├── darwin-amd64/
│   └── darwin-arm64/
├── docs/ui-classic.png
├── build/ / scripts/ / testdata/
└── .github/workflows/
```

## 13. 検証用CLI

```bash
go run ./cmd/gojpegmini-cli --input input.jpg --output optimized.jpg \
  --max-edge 1600 --target-score 88 --max-attempts 32 --metadata keep --verbose
```

必須: `--input`, `--output`。オプション: `--max-edge`, `--target-score`, `--max-attempts`, `--metadata`, `--verbose`, `--json`, `--version`。JSONモードは標準出力に構造化結果、ログは標準エラー。終了コードは成功0、失敗非0。目標未達だが有効な出力を保存した場合は警告付き成功とする。

## 14. ベンチマーク・受入基準

最低100枚程度の再配布可能な写真・イラスト・文字・夜景・グラデーション・低品質JPEG等を用意する。EXIF回転、ICC、CMYK、破損画像、特殊寸法、大容量、Unicodeパスなどの機能テストも別に用意する。

比較対象: Go標準JPEG、libjpeg-turbo、MozJPEG、Jpegli固定品質、goJPEGmini、JPEGmini（利用できる場合）。解像度・色処理・メタデータ条件を統一し、同等画質で容量を比較する。リサイズによる削減と圧縮による削減を区別する。

| 指標 | 目標（暫定） |
|---|---|
| SSIMULACRA2 90以上達成率 | 対応する正常入力の99%以上 |
| 同等画質のlibjpeg-turboとの比較 | 総容量が同等以下 |
| JPEGminiとの比較 | 同等画質・解像度で同等以下の総容量を目指す |
| リサイズ・メタデータ | 仕様の全テスト合格 |
| 元画像破損・保存失敗による既存出力破損 | 0件 |
| 対象OS・CPU | 全対象で正常動作 |
| 処理速度・メモリ | **目標: 100枚 49秒（JPEGmini実測、`~0.49秒/枚`）**。現PoCは逐次1193秒のため、並列化・探索回数削減・評価最適化で短縮を図る |

記録指標: SSIMULACRA2、Butteraugli、PSNR、容量、BPP、削減率、処理時間、子プロセスを含むピークメモリ、正常処理率。目視確認も実施する。達成率の分母や未達・非対応画像を明示し、未達結果を除外して性能を過大評価しない。

## 15. 公開・未確定事項

- OSSライセンスはMITで確定。Jpegli、libjxl、Little CMS、Wails等のライセンス・同梱条件を確認し、`THIRD_PARTY_NOTICES` へ記載する。
- goJPEGminiという名称・JPEGmini風デザインは既存製品との商標上の混同等を公開前に確認し、独自のロゴ・素材を使用する。
- Go/Wails v3の具体的バージョンは `v3.2.0` を確認済み。`google/jpegli` は `c7d342c25d3587ac0110c915989ad94f414b6c8d` で `darwin-arm64` ビルド・CLI引数検証済み（`darwin-amd64` / `windows-amd64` は未ビルド）。
- 画質プリセット（`85 / 88 / 90`、既定 `88`）、リサイズ（`srgb-lanczos3` 16-bit＋しきい値付きシャープネス `amount=0.15, threshold=8`）、`4:4:4` 優先、`--distance` 連続探索、`butteraugli_main` 補助評価は実測サンプルで暫定確定。100枚規模ベンチマークで最終確認する。
- 広色域ICC変換（Little CMS 2）およびワーカー数・メモリ上限は今後検証。
- メタデータ（純Go APPセグメント処理：`keep` / `remove_gps` / `strip`）は実機検証済み（Canon EOS R6 EXIF+GPS保持・除去を確認）。MakerNote破損等のエッジケースは継続確認。
- UI案A（フレームレス、右下歯車アイコン、OS別ウィンドウ操作ボタン）はmacOS・Windows（Parallels）実機でプロトタイプ表示・移動確認済み。
- JPEGmini同等以上の性能は目標であり、現時点で実測保証はない。

## 16. 参考技術資料

- Wails: https://wails.io/ / https://v3.wails.io/
- Jpegli: https://github.com/google/jpegli
- libjxl: https://github.com/libjxl/libjxl
- SSIMULACRA2: https://github.com/cloudinary/ssimulacra2
- Little CMS: https://github.com/mm2/Little-CMS

実装開始時に採用版の一次資料を確認すること。
