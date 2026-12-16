# tpfn — パブリッシャー向け TapFun コマンドラインツール

[English](README.md)

`tpfn` は、[TapFun](https://tapfun.co.jp) にゲームを提供するパブリッシャー向けの単一バイナリの CLI です。クラウドゲーミングと Web App の両方に使えます。人が手で使うことも、CI や AI コーディングエージェントから使うことも考えて作っています。

- ゲームのビルドの検査・アップロード・リリース・切り戻し
- アプリの設定の確認と変更（メンテナンスモード、コールバック URL、起動 URL、exe 起動パラメータなど）
- アプリの認証情報の取得、Web API の呼び出し、署名の計算と検証
- 集計・売上・購入・コールバックの記録・サブスクの通知・リーダーボード・プレイヤーなど、Publisher Console で見られる数字と記録を読む
- ストア掲載の画像とマニュアルを変える
- TapFun と同じ形の署名付きテストコールバックを、ゲームサーバーに送る
- [デベロッパーポータル](https://tapfun.dev) の接続仕様書を読む

## インストール

Go 1.26 以降があれば:

```bash
go install github.com/tapfuncojp/tapfun-cli/cmd/tpfn@latest
```

または [Releases](https://github.com/tapfuncojp/tapfun-cli/releases) から OS に合ったバイナリを取り、`tpfn`（Windows は `tpfn.exe`）を `PATH` の通った場所に置きます。

### ダウンロードしたものの検証

リリースは GitHub Actions がバージョンのタグからビルドしていて、公開後は変えられません（[immutable releases](https://docs.github.com/ja/code-security/concepts/supply-chain-security/immutable-releases)）。[GitHub CLI](https://cli.github.com/) で確かめられます。

```bash
gh release verify-asset <タグ> tpfn_<バージョン>_<os>_<arch>.tar.gz -R tapfuncojp/tapfun-cli
gh attestation verify tpfn_<バージョン>_<os>_<arch>.tar.gz -R tapfuncojp/tapfun-cli
```

Windows のアーカイブは `.zip`（`tpfn_<バージョン>_windows_<arch>.zip`）です。同じ `gh` のコマンドで確かめられます。

`checksums.txt` には、リリースのワークフローが [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) で署名しています（鍵なし。Sigstore）。

```bash
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github\.com/tapfuncojp/tapfun-cli/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
sha256sum --ignore-missing -c checksums.txt
```

Windows（PowerShell）では、ハッシュを `checksums.txt` のその zip の行と見比べます。

```powershell
(Get-FileHash tpfn_<バージョン>_windows_<arch>.zip -Algorithm SHA256).Hash.ToLower()
Select-String tpfn_<バージョン>_windows_<arch>.zip checksums.txt
```

macOS のバイナリは、TapFun の Developer ID で署名し、Apple の公証を受けています。署名は `codesign` で確かめられます。

```bash
codesign --verify --strict --verbose=2 tpfn
codesign -dv --verbose=4 tpfn 2>&1 | grep -E '^(Authority|TeamIdentifier)='
```

1 つ目のコマンドは `valid on disk` と `satisfies its Designated Requirement` を出します。2 つ目の出力には `Authority=Developer ID Application: TapFun K.K. (4CDC6AR642)` と `TeamIdentifier=4CDC6AR642` が含まれます。

これらのコマンドで確かめられるのは署名で、公証ではありません。公証は、ダウンロードした `tpfn` を初めて実行するときに Gatekeeper が確かめます。`tpfn` のような単体のバイナリには公証のチケットを添付（ステープル）できないので、Gatekeeper はチケットをオンラインで探します。初めての実行は、インターネットにつながった状態で行ってください。v0.1.0 の macOS のバイナリは署名していません。

Windows のバイナリは、まだ Authenticode の署名をしていません。ダウンロードした `tpfn.exe` が Windows に止められたときは、PowerShell で `Unblock-File tpfn.exe` を実行してください。

## はじめかた

```bash
tpfn auth login --host https://<TapFun のホスト>   # Publisher Console のアカウントでログイン
tpfn apps list                  # 自社のアプリ
tpfn builds check MyGame.zip --app mygame
tpfn builds upload MyGame.zip --app mygame
tpfn builds release <versionId> --app mygame
```

どのコマンドを使えばよいか分からないときは、tpfn に聞きます。

```bash
tpfn cli search "turn on maintenance mode"
```

## 認証

tpfn が使う認証情報は 2 種類です。

| 種類 | 使い道 | 手に入れかた |
| --- | --- | --- |
| **パブリッシャーのログイン** | アプリの管理（ビルド・設定・認証情報・セーブデータ・売上と記録・画像。Publisher API） | 手元では `tpfn auth login`。CI では Publisher Console の「CLI（tpfn）とトークン」で発行する **パブリッシャートークン** |
| **アプリの認証情報**（Bearer トークン `<AppID>_<apiKey>` と sigKey） | Web API と署名。ゲームサーバーが使うものと同じ | `tpfn apps credentials <app> --save`、または下の環境変数 |

`tpfn auth login` は OAuth のデバイス認可です。tpfn が URL とコードを出すので、URL を開いて Publisher Console にログインし、コードが同じかを確かめて承認します。ログインは最後に使ってから 90 日有効です。Publisher Console の「CLI（tpfn）とトークン」で一覧を見たり、取り消したりできます。

パブリッシャーの認証情報は次の順で選びます。

1. `TAPFUN_PUBLISHER_TOKEN`（Publisher Console で発行したパブリッシャートークン）
2. プロファイルに保存したログイン。プロファイルは `--profile` → `TPFN_PROFILE` → 今のディレクトリに紐付けたプロファイル（`tpfn auth activate`）→ `default` の順で決まる

アプリの認証情報は `TAPFUN_BEARER_TOKEN` / `TAPFUN_SIG_KEY` → プロファイルの順です。

認証情報は OS のキーチェーン（macOS のキーチェーン、Windows の資格情報マネージャー、Linux の Secret Service）に保存します。使えない環境では、設定と同じ場所の `credentials.json`（本人だけが読める）に保存します。どれが使われ、どこから来たかは `tpfn auth status` で分かります。

### アプリの鍵のローテーション

apiKey（Bearer トークン）と sigKey は、止めずに入れ替えられます。今の鍵は古い鍵として残り、消すまで使えます。

```bash
tpfn apps rotate-key sigKey --app mygame --save     # 新しい sigKey を作り、プロファイルに保存
# ゲームサーバーを新しい鍵に切り替える
tpfn apps delete-previous-key sigKey --app mygame   # 古い鍵が使えなくなる
```

古い sigKey が残っている間、コールバックには `X-TapFun-Signature`（古い鍵）と `X-TapFun-Signature-Next`（新しい鍵）が付きます。どちらかが合えば受け付けてください。`tpfn callback verify --signature-next` で両方を確かめられます。鍵を回すには、パブリッシャーの Write の権限と、`tpfn apps credentials` と同じメールの確認コードが要ります。

### 環境とプロファイル

tpfn には既定のホストがありません。ログインするときに、TapFun のホストを一度指定します（本番は `https://tapfun.co.jp`。テスト環境は TapFun の担当者から伝えられたホスト）。ホストはプロファイルに保存され、あとのコマンドはそれを使います。環境ごとにプロファイルを分けます。

```bash
tpfn auth login --host https://tapfun.co.jp                  # default のプロファイル
tpfn auth login --profile test --host https://<TEST_HOST>
tpfn auth activate test ~/src/mygame      # このディレクトリの下では test のプロファイルを使う
tpfn auth list
```

プロファイルに保存したログインとアプリの認証情報は、保存したときのホストにだけ送ります。`--host` や `TAPFUN_HOST` が別のホストを指しているときは、送らずに `host_mismatch` で止まります。

### CI

Publisher Console の「CLI（tpfn）とトークン」でパブリッシャートークンを発行し、シークレットに入れて使います。

```yaml
- run: go install github.com/tapfuncojp/tapfun-cli/cmd/tpfn@v<X.Y.Z>   # 試した版に固定する
- run: tpfn builds upload build/MyGame.zip --app mygame --release --force
  env:
    TAPFUN_HOST: https://tapfun.co.jp
    TAPFUN_PUBLISHER_TOKEN: ${{ secrets.TAPFUN_PUBLISHER_TOKEN }}
```

## コマンド

| コマンド | 内容 |
| --- | --- |
| `tpfn auth login / logout / status / list / delete / activate / deactivate` | ログイン、使っている認証情報の確認、プロファイルの管理 |
| `tpfn apps list / get / update / credentials / rotate-key / delete-previous-key / car-info` | アプリの一覧・設定・認証情報・鍵のローテーション、クラウドゲーミングのアプリのセーブデータの保存先 |
| `tpfn builds check / upload / list / wait / release / delete / deploy` | ゲームのビルド（クラウドゲーミング、Ubitus） |
| `tpfn savedata get` | プレイヤーのセーブデータのダウンロード（クラウドゲーミング） |
| `tpfn events list` | ゲームから届いたクライアント API のリクエスト |
| `tpfn stats get` | 期間の集計（Publisher Console の概要と同じ数字） |
| `tpfn sales monthly / summary` | 月別売上と売上のまとめ |
| `tpfn purchases list / get` | アプリの購入の検索と詳細 |
| `tpfn subscriptions list` | サブスクの契約（Web App） |
| `tpfn subscription-events list / get / resend` | サブスクの通知とコールバックの再送（Web App） |
| `tpfn players list`、`tpfn energy list` | 遊んだプレイヤー、エナジーの使用（プレイ時間で販売するアプリ） |
| `tpfn times list` | プレイヤーごとのプレイ時間の記録（プレイ時間で販売するアプリ） |
| `tpfn leaderboards list / entries list / entries delete` | リーダーボードとエントリー |
| `tpfn via-publisher-users list` | 自社のユーザー ID と紐付いたプレイヤー |
| `tpfn media get / set / add / set-list / remove` | ストア掲載の画像とマニュアル、Ubitus のアプリのローディング画像 |
| `tpfn webapi ...` | Web API: `create-session`、`purchases`、`subscription`、`subscription-events`、`photos`、`leaderboard`、`custom-event`、`via-publisher-user` |
| `tpfn sign purchase` | purchaseItem の `sig` |
| `tpfn callback list / get / verify / send / resend` | TapFun が送ったコールバックとゲームサーバーの応答の記録、`X-TapFun-Signature` の検証、署名付きテストコールバックの送信、失敗したコールバックの再送 |
| `tpfn docs list / search / get` | tapfun.dev の接続仕様書（Markdown） |
| `tpfn cli search`、`tpfn schema` | コマンドを探す、コマンドが送る HTTP リクエストを見る |
| `tpfn agent setup` | AI エージェント向けの使い方を、プロジェクトの `AGENTS.md` に書き込む |

詳しくは `tpfn <コマンド> --help` を見てください。

## 出力

- 結果は stdout に JSON で出します（`tpfn docs get` は Markdown）。stdout にはほかのものを出しません
- 進み具合やお知らせは stderr に出します（`--quiet` か `TPFN_QUIET=1` で止まります）
- エラーは stderr に JSON 1 つで出します: `{"error":{"code":"...","message":"...","hint":"..."}}`
- `--dry-run` を付けると、HTTP リクエストを送らずに中身を出します。認証情報は要りません
- 取り消せない操作は、端末では確認を求めます。端末が無いときは `--force` が要ります

終了コードは [README.md](README.md#output) の表のとおりです（0 成功、1 予期しないエラー、2 引数の誤り、3 認証、4 見つからない、5 確認なし、6 TapFun のエラー、7 つながらない、8 検査で問題あり）。

## AI エージェントから使う

- **やりたいことからコマンドを探す**: `tpfn cli search "<やりたいこと>"` が最大 5 件を JSON で返します
- **リクエストを見る**: `tpfn schema <コマンド>` か `--dry-run`
- **ログイン**: 待ち続ける形だと URL がユーザーに見えないので、`tpfn auth login --start` で URL とコードを受け取ってユーザーに見せ、承認されたら `tpfn auth login --finish`
- **メールの確認コード**: `tpfn apps credentials` は初回にメールでコードを送ります。端末が無いと `verification_code_sent` で止まるので、ユーザーにコードを聞き、`--code` を付けてもう一度実行します
- **一覧**: ほとんどの一覧は新しい順です。結果の `next` が null でなければ、`--before` に渡すと続き（古いもの）が読めます。期間の集計（`stats`・`players`・`energy`・`subscriptions`）は `--page` と `pagination.hasNext` です。`--all` を付けると、すべてのページを読んで 1 つの一覧で出します（10,000 行まで。そこで止めたときは `"truncated": true`）
- **進み具合**: `--progress json`（または `TPFN_PROGRESS=json`）を付けると、stderr のお知らせ・警告・進み具合が 1 行 1 つの JSON になります。例: `{"event":"progress","phase":"create","status":"Creating","elapsedSeconds":240,"still":true}`。長い待ち（アップロード・バージョンの作成・Ubitus への転送と deploy）は、少なくとも 1 分に 1 回知らせます
- **読む量を減らす**: `--fields id,amount,createdAt` を付けると、その項目だけを出します（一覧なら各行の、`get` なら返ってきた 1 件の項目）。どれも無いときは、ある項目の名前を警告で出します
- **仕様書**: `tpfn docs search "<話題>"` → `tpfn docs get <page>#<section>`

プロジェクトで `tpfn agent setup` を実行すると、tpfn の使い方の短い節を `AGENTS.md` に書き込み、エージェントが tpfn を使うようになります（別のファイルなら `--file CLAUDE.md`）。もう一度実行すると、その節だけを書き換えます。

tpfn は、動かしているエージェント（Claude Code、Codex、Cursor、Gemini CLI など。または `AI_AGENT`）を `User-Agent` で TapFun に伝えます。テレメトリーは送りません。

## 環境変数

| 変数 | 意味 |
| --- | --- |
| `TAPFUN_PUBLISHER_TOKEN` | パブリッシャートークン（CI 用）。保存したログインより先に使う |
| `TAPFUN_HOST` | TapFun のホスト（既定は無い。ふつうは `tpfn auth login --host` でプロファイルに保存する） |
| `TAPFUN_APP` | 既定のアプリ（ID かパス） |
| `TAPFUN_BEARER_TOKEN`、`TAPFUN_SIG_KEY` | Web API と署名に使うアプリの認証情報 |
| `TPFN_PROFILE` | 使うプロファイル |
| `TPFN_CONFIG_DIR` | 設定を置く場所（既定は OS の設定ディレクトリの下の `/tpfn`） |
| `TPFN_KEYRING` | `false` にすると、OS のキーチェーンではなくファイルに保存する |
| `TPFN_QUIET` | `1` にすると、お知らせを出さない |
| `TPFN_PROGRESS` | `json` にすると、stderr のお知らせと進み具合を JSON の行で出す（`--progress json`） |
| `TAPFUN_DOCS_URL` | デベロッパーポータル（既定は `https://tapfun.dev`） |

## 不具合・要望

不具合や要望は oss@tapfun.co.jp にメールで（日本語か英語で）知らせてください。`tpfn version` の出力、実行したコマンド、そのときの出力（stderr のエラーを含む）があると調べやすくなります。トークンやアプリの認証情報（apiKey・sigKey）は送らないでください。脆弱性は [SECURITY.md](SECURITY.md) のとおりに知らせてください。

このリポジトリには公開したバージョンごとに 1 つのコミットだけが入るので、issue とプルリクエストはここでは受け付けません。各バージョンで変わったことは [CHANGELOG.md](CHANGELOG.md) と [Releases](https://github.com/tapfuncojp/tapfun-cli/releases) にあります。

## ライセンス

[MIT No Attribution](LICENSE)。tpfn に含まれるソフトウェア（Go と、使っている Go のモジュール）のライセンスは [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES) にあり、リリースのアーカイブにも入っています。
