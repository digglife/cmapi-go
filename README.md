# cmapi-go

[![CI](https://github.com/digglife/cmapi-go/actions/workflows/ci.yml/badge.svg)](https://github.com/digglife/cmapi-go/actions/workflows/ci.yml)

Classmethod Members API (CMAPI v2) の Go クライアントライブラリです。
Go **1.26 以上**が必要です。公式 SDK ではありません。

- Swagger から生成した **regular API 全188操作**とモデル (`api` パッケージ)
- `X-API-KEY` 認証、接続・レスポンスヘッダ待ちのタイムアウト（ダウンロードを途中で切らない）、`context.Context` 対応
- JSONレスポンスの型付きデコード、PDF・CSV・ZIPのストリーミング
- 非2xxレスポンスを `*cmapi.HTTPError` として返却
- 別オリジンへのリダイレクトを拒否してAPIキーの漏洩を防止
- 外部API・実際のAPIキーを必要としないテスト

## インストール

公開リポジトリ: <https://github.com/digglife/cmapi-go>
モジュールパスは `github.com/digglife/cmapi-go`、パッケージ名は `cmapi` です。
インストールにGitHubの認証や `GOPRIVATE` の設定は不要です。

```sh
go get github.com/digglife/cmapi-go@latest
```

旧モジュール `github.com/digglife/go-cmapi` を利用している場合は、インポートパスを
`github.com/digglife/cmapi-go` に変更し、`cmpapi` の参照を `cmapi` に変更してください。

## 基本的な使い方

```go
import (
    "context"
    "fmt"
    "os"

    "github.com/digglife/cmapi-go"
)

func run(ctx context.Context) error {
    client, err := cmapi.NewClient(os.Getenv("CMAPI_API_KEY"))
    if err != nil {
        return err
    }

    response, err := client.GetMeWithResponse(ctx)
    if err != nil {
        return err // 非2xxはすべて *cmapi.HTTPError になります（下記）
    }
    if response.JSON200 == nil {
        // 2xxだが期待したJSONボディでない場合のみここに来ます
        return fmt.Errorf("unexpected CMAPI response: %s", response.Status())
    }
    fmt.Println(response.JSON200.UserId)
    return nil
}
```

APIキーは Classmethod ID ユーザーごとに発行され、そのユーザーの権限で
動作します。権限のないAPIはエラーになります。Swagger UIのBasic認証用
ユーザー名・パスワードはAPIキーの代わりにはなりません。本ライブラリには
それらの認証情報を含めていません。APIキーをソースコードに埋め込まず、
環境変数またはシークレット管理サービスから読み込んでください。

## パラメータとページング

```go
page, size := "1", "50" // Swagger の page / size は string 型
response, err := client.ListOrganizationsWithResponse(ctx, &api.ListOrganizationsParams{
    Page: &page,
    Size: &size,
})
if err != nil {
    return err
}
if response.JSON200 == nil {
    return fmt.Errorf("unexpected CMAPI response: %s", response.Status())
}
for _, organization := range response.JSON200.Content {
    fmt.Println(organization.Id, organization.Name)
}
fmt.Println(response.JSON200.Page.TotalPages)
```

パラメータ・リクエストモデルは `github.com/digglife/cmapi-go/api` からインポートします。
`nil` のオプションパラメータは送信されず、サーバーのデフォルトが適用されます。
ページングは自動実行しません。Swaggerに記載されたページ番号は1から始まります。
`Page.TotalPages` などを確認して次のページを取得してください。

## エラー処理

```go
var apiErr *cmapi.HTTPError
if errors.As(err, &apiErr) {
    switch apiErr.StatusCode {
    case http.StatusUnauthorized, http.StatusForbidden:
        // APIキーの有効性・発行ユーザーの権限を確認
    case http.StatusTooManyRequests:
        // 必要なら Header.Get("Retry-After") を参照
    }
    if apiErr.Problem != nil {
        // Problem.Detail などを必要に応じて参照
    }
}
```

非2xxではレスポンスの代わりにエラーが返り、結果は `nil` になります。
これは意図的な設計で、エラー経路を1つに統一しています。そのため生成された
結果型の `JSON400` や `JSON401` のような型付きエラーフィールドは、この
パッケージ経由では決して設定されません。ステータスやエラー詳細は
`HTTPError.StatusCode`、`HTTPError.Problem`、`HTTPError.Body` を参照して
ください。型付きのエラーペイロードが必要な場合は `Body` を自分で
アンマーシャルしてください。`err == nil` なのに `JSON200 == nil` になるのは、
2xxだが期待したJSONボディでない場合だけです。

エラーボディは最大64 KiB
まで保持し、超過時は `Truncated` が `true` になります。JSON以外のエラーも
`Body` に保持します。`Error()` はステータスのみを表示しますが、`Body`、
`Header`、`Problem` には機密情報が含まれる可能性があるためログ出力に注意してください。
通信エラーやキャンセルはラップされ、`errors.Is(err, context.Canceled)` などで確認できます。

自動リトライは行いません。特に作成・更新操作の再送は重複処理になる可能性が
あるため、アプリケーション側で再送の安全性を判断してください。

## ダウンロード

```go
response, err := client.DownloadInvoice(ctx, organizationID, invoiceID)
if err != nil {
    return err
}
defer response.Body.Close()
_, err = io.Copy(destination, response.Body)
return err
```

`...WithResponse` はボディ全体をメモリに読み込み、自動的に閉じます。
PDF・CSV・ZIPは返り値の `Body` で取得できます。大きなファイルでは上記の
rawメソッドを使い、呼び出し側で必ず `Body.Close()` を実行してください。

## HTTPクライアントの設定

```go
client, err := cmapi.NewClient(apiKey,
    cmapi.WithTimeout(60*time.Second), // 任意: ボディ読み取りを含む全体の上限
    cmapi.WithUserAgent("my-app/1.0"),
)
```

`WithBaseURL` の平文HTTPはループバックホスト（`localhost`、`127.0.0.1`、
`::1` 等）でのみ許可され、リモートホストへAPIキーを平文送信することは
できません。リモートではHTTPSを使ってください。

デフォルトでは全体のタイムアウトはありません。大きなPDF・CSV・ZIPの
ストリーミングダウンロードが途中で切れないようにするためです。代わりに
接続（10秒）、TLSハンドシェイク（10秒）、レスポンスヘッダ待ち（30秒）を
制限します。全体の上限が必要な場合は `WithTimeout`（ボディ読み取りも含む）
か、リクエストごとの `context.Context` で制限してください。

`WithHTTPClient` で指定したHTTPクライアントの設定はコピーされ、元の
`CheckRedirect` は変更されません。Transportは共有されます。カスタム
クライアントの `Timeout: 0` はタイムアウトなしです。非ゼロの `Timeout` は
ダウンロードのボディ読み取りも制限する点に注意してください。
実際のAPIキーはHTTPSで送信してください。`WithBaseURL` はローカルテスト等に利用できます。

同一オリジンのリダイレクトにはAPIキーを引き継ぎます。別のホスト・ポート・スキームへは
リダイレクトせず、`errors.Is(err, cmapi.ErrUnsafeRedirect)` で判定できるエラーを返します。
生成済みクライアントの内部設定（サーバーURL、Transport、リクエスト
エディタ）は `Client` からは公開されていないため、作成後に変更できません。

## APIカバレッジ

組織、ユーザー、権限、プロジェクト、AWSアカウント、請求・利用費、Google Cloud請求、
請求書、RI/SP期限イベント、招待、MCURエクスポート、通知、APIキー等を含みます。
admin API は含めていません。仕様上OAuthが必要な操作がある場合、APIキーだけでは
利用できない可能性があります。ライブラリは権限を追加・変更しません。

生成済みAPIは `go doc github.com/digglife/cmapi-go/api.ClientWithResponsesInterface` で確認できます。
必要なら `...WithBody` メソッドでモデル外のフィールドを送信できます。
`api.NewClientWithResponses` を直接使う場合は認証・タイムアウト・リダイレクト対策が
自動設定されず、非2xxもGoエラーにならないため、通常は `cmapi.NewClient` を使用してください。

## 仕様の更新と再生成

最新仕様: <https://api.members.classmethod.net/v2/swagger-ui/index.html>

1. Swaggerの認証情報を安全に用意し、regular API仕様を
   `https://api.members.classmethod.net/v2/v3/api-docs/1-regular-api` から取得して
   `api/openapi.json` を更新します。認証情報はコミットしないでください。
2. `go generate ./...` を実行します（Python 3とGoが必要です）。
3. 生成差分を確認し、`go test -race ./...` と `go vet ./...` を実行します。

`api/openapi.json` は取得時のOpenAPI 3.1原本です。`api/generate.py` はnullableを
OpenAPI 3.0表現へ正規化し、任意JSONを表す `JsonNode` を `json.RawMessage` に対応付けて、
固定バージョンの `oapi-codegen v2.5.1` で生成します。モデルと操作レスポンスの名前衝突を
避けるため、操作レスポンス型は `GetMeResult` のように `Result` 接尾辞を使います。
生成済みファイルはコミットされるため、通常のビルドにPythonやコードジェネレーターは不要です。

## GitHub Actions

push（`main`）、Pull Request、手動実行、週次スケジュールでCIを実行します。
Go 1.26.0（最低対応バージョン）と最新のGo 1.27.xでビルド・race test・
シャッフル実行・モジュール整合性を検証し、カバレッジを14日間保存します。
最新のGo 1.27.xで `go vet`、golangci-lint、再生成差分、govulncheckも確認します。
脆弱性検査には最低バージョンではなく最新パッチを使用します。
GitHub ActionsはコミットSHAで固定し、DependabotがGo依存とActionsの更新を週次で提案します。
追加のAPIキーやGitHubシークレットは不要で、実際のCMAPIにはアクセスしません。

CMAPIは後方互換性のない変更・廃止があり、個別の変更通知はありません。
同梱仕様はスナップショットであり、常に最新とは限りません。変更後は仕様を更新し、
差分・互換性を確認してください。提供元は利用方法・実装レビュー等のサポートを提供しません。

## ライセンス

[MIT License](LICENSE) です。
