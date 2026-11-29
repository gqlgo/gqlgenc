# gqlgenc

[English](./README.md) | 日本語

[gqlgen](https://github.com/99designs/gqlgen) をベースにした、Go 用 GraphQL クライアントのコードジェネレータおよびランタイムライブラリ。

## 概要

gqlgenc は、GraphQL スキーマとクエリ（オペレーション）から型安全な Go のクライアントコードを自動生成するツールです。コードを起点にする Code First ではなく、クエリを起点にコードを生成する Query First を採用しています。

- gqlgen ベース。モデル生成には gqlgen の modelgen プラグインをそのまま利用し、設定も gqlgen の形式を踏襲します
- 生成コードとランタイムは `encoding/json/v2` / `encoding/json/jsontext` を使用します

v0 からの移行手順は [MIGRATION.md](./MIGRATION.md) を参照してください。

## v1 設計方針

- シンプルな生成コード
- シンプルな実装コード
- 最小のConfig、設定より規約
- モダンな言語機能の採用
- **`http.Client` の責務を持たず、ユーザに全権を渡す** — HTTP の操作（ヘッダー・認証・タイムアウト・ロギング・リトライなど）は標準 `net/http`（`http.RoundTripper`）と自前の `HTTPOption` に寄せ、GraphQL クライアント自身は HTTP のオプションヘルパーを一切持たない

## 動作要件

- Go 1.27 以上。Go 1.27 はまだ正式リリースされていないため、リリース候補版のツールチェーン（go1.27rc1）を使用します。go.mod に `toolchain go1.27rc1` を指定しているため、Go 1.21 以降の `go` コマンドであれば必要なツールチェーンは自動でダウンロードされます。手動でインストールする場合:

```shell
go install golang.org/dl/go1.27rc1@latest
go1.27rc1 download
```

## インストール

```shell
go install github.com/Yamashou/gqlgenc/v3@latest
# go の tool 依存として追加する場合
go get -tool github.com/Yamashou/gqlgenc/v3@latest
```

> ツールチェーンは gqlgenc の go.mod の `toolchain go1.27rc1` 指定により自動で解決されます。Go 1.27 が正式リリースされたら `toolchain` 指定は不要になります。

## 使い方

### 1. 設定ファイルを書く

カレントディレクトリ（見つからない場合は親ディレクトリを順に遡る）の `.gqlgenc.yml` / `gqlgenc.yml` / `.gqlgenc.yaml` / `gqlgenc.yaml` を読み込みます。設定ファイルのパスを引数で指定することもでき、複数指定すると1プロセスで順に処理します（後述）。

ローカルのスキーマファイルから生成する例:

```yaml
schema:
  files:
    - ./schema/*.graphql
query:
  files:
    - ./query/*.graphql
bind:
  type:
    named:
      Email:
        model: github.com/example/myapp/domain.Email
generate:
  model:
    file: ./domain/model_gen.go
  query:
    file: ./domain/query_gen.go
  client:
    file: ./query/client_gen.go
```

リモートサーバーからイントロスペクションでスキーマを取得する場合は、`schema.files` の代わりに `schema.endpoint` を指定します。

```yaml
schema:
  endpoint:
    url: https://api.example.com/graphql
    headers:
      Authorization: "Bearer ${TOKEN}" # 環境変数を展開できる
query:
  files:
    - ./query/*.graphql
generate:
  model:
    file: ./gen/model_gen.go
  query:
    file: ./gen/query_gen.go
  client:
    file: ./gen/client_gen.go
```

`schema.endpoint` からの取得は2段階で行います。まず、サーバーが introspection のどの部分に対応しているかを問い合わせます。次に、対応している部分だけを使う introspection クエリを送ります。対応しているサーバーからは、deprecated な引数・input フィールドと、ディレクティブが repeatable かどうかも取得します。古いサーバーはこれらを使うクエリを拒否するため、問い合わせに答えないサーバーには、これらを含まないクエリを送ります。

> **注意（introspection の制限）:** `schema.endpoint` での introspection は、型の list / non-null 入れ子が introspection クエリの `ofType` 深さ（7）を超えると取得できずエラーになります（例: 深くネストしたリスト型）。その場合は `schema.files` でローカルスキーマを指定してください。

### 2. コードを生成する

設定ファイルのあるディレクトリで実行します。

```shell
gqlgenc
```

設定ファイルのパスを引数で指定することもできます。複数指定すると1プロセスで順に処理します。

```shell
gqlgenc ./service-a/.gqlgenc.yml ./service-b/.gqlgenc.yml
```

複数の設定を処理するときは、gqlgen のパッケージ情報のロード（`go list` と型検査。`bind.type.packages` などで使われ、生成時間の大半を占める）を設定間で共有するため、設定ごとに `gqlgenc` を起動するより高速です。次の点に注意してください。

- 設定内の相対パス（`schema.files` / `query.files` / `generate.*.file` など）は、各設定ファイルのあるディレクトリを基準に解決します
- 処理は指定した順に行われます。ある設定の生成物（例: `generate.model.file`）を別の設定が `bind.type.packages` で参照する場合は、生成する側を先に指定してください

### 3. 生成されたクライアントを使う

```go
package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/Yamashou/gqlgenc/v3/client"

	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/example/myapp/query"
)

func main() {
	ctx := context.Background()

	c := client.NewClient("https://api.example.com/graphql")

	res, err := c.Post(ctx, query.GetUserOp, query.GetUserVars{ID: "user-1"})
	if err != nil {
		// HTTP ステータス異常・GraphQL エラーは errors.As で型別に取り出せる
		var httpErr *client.HTTPError
		if errors.As(err, &httpErr) {
			fmt.Println("http status:", httpErr.Code)
		}
		var gqlErrs gqlerror.List
		if errors.As(err, &gqlErrs) {
			fmt.Println("graphql errors:", gqlErrs)
		}
		// GraphQL エラー時も res に部分データが入っていることがある
	}
	_ = res
}
```

動作する完全なサンプルは `testdata/integration/basic/` と `run_test.go` を参照してください。

## 設定仕様

設定ファイルは YAML 形式で、読み込み時に `os.ExpandEnv` によって環境変数（`${VAR}` / `$VAR`）が展開されます。未知のキーがあるとエラーになります。json/v2 タグや Omittable など v3 が常に必要とする gqlgen 側の設定は内部で固定しており、ユーザーが指定する項目はクライアント生成に必要なものだけに絞っています。

設定は `schema`（ソース＋スキーマ設定）/ `query`（クエリソース）/ `bind`（GraphQL → Go 型の解決）/ `generate`（出力ファイル）の4セクションです。生成ファイルの package は各 `file` のディレクトリ名から導出されます。

```yaml
# ── スキーマ（ソース＋スキーマ設定） ──
schema:
  # []string（glob 可、** 対応）ローカルスキーマファイル。endpoint と排他
  files:
    - ./schema/*.graphql

  # url / headers イントロスペクションでスキーマを取得するエンドポイント。files と排他
  endpoint:
    url: https://api.example.com/graphql
    headers:
      Authorization: "Bearer ${TOKEN}"

  # int（デフォルト: 0 = 無効）Apollo Federation ディレクティブを含むスキーマへの対応
  federation:
    version: 2

# ── クエリ（ソース） ──
query:
  # []string（必須、glob 可）クエリファイルのパス
  files:
    - ./query/*.graphql

# ── バインド（GraphQL → Go 型の解決。モデル・クエリ両方の生成に効く） ──
bind:
  # スキーマの型へのバインド
  type:
    # []string 同名の Go 型が指定パッケージにあれば自動バインド（gqlgen の autobind 相当）
    packages:
      - github.com/example/myapp/domain
    # マップ GraphQL 型名 → Go 型 の明示バインド。型ごとに書けるキーは model（Go 型 1 つ）だけ
    named:
      Email:
        model: github.com/example/myapp/domain.Email
  # フラグメントへのバインド
  fragment:
    # []string フラグメント名と同名の Go 型が指定パッケージにあれば、レスポンス型を生成せずバインド
    # （@goFragment のパッケージ指定版）。bind.type.packages とは独立
    packages:
      - github.com/example/myapp/domain

# ── 生成（出力ファイル。package は各 file のディレクトリ名から導出） ──
generate:
  # input 型・enum 型の model_gen.go。file を省略するとモデル生成をスキップ
  # （サーバー側 gqlgen で生成したモデルを bind.type.packages で共有する場合）
  model:
    file: ./gen/models_gen.go
    # bool（デフォルト: true）クエリで使われている Input / Enum 型だけを生成する。
    # false にするとスキーマの全 Input / Enum 型を生成する
    onlyUsed: true
  # レスポンス型・UnmarshalJSON・クエリドキュメント定数
  query:
    file: ./gen/query_gen.go
    # bool（デフォルト: false）生成型に nil セーフな getter メソッド（Get<フィールド>()）を生成する。
    # query_gen.go に生成される全型（レスポンス型・生成フラグメント型）に一律で適用される
    getters: false
  # 型付き variables 構造体と client.Operation 値。指定する場合は generate.query.file も必須
  client:
    file: ./gen/client_gen.go
```

### バリデーションルール

- `schema.files` と `schema.endpoint` はどちらか一方を必ず指定する（両方指定・両方未指定はエラー）
- `query.files` は必須
- `generate.query.file` と `generate.model.file` の少なくとも一方の指定が必須（どちらも無いと生成するものがないためエラー）
- `generate.client.file` を指定する場合は `generate.query.file` の指定が必須
- `generate.query.file` と `generate.client.file` は同じディレクトリ（同一パッケージ）でも別ディレクトリでもよい。同一パッケージの場合、client_gen.go はレスポンス型・Document 定数をパッケージ名で修飾せずに参照する
- クエリ全体でオペレーション名が重複しているとエラー

## 生成されるコード

生成実行時、既存の生成ファイル（model / querygen / clientgen）は事前に削除されます。生成後は goimports で整形されます。

### model_gen.go（modelgen）

`generate.model.file` を指定すると、gqlgen 標準の modelgen プラグインを使い、MutateHook で **クエリで使われている Input 型と Enum 型だけ** を生成します。Object / Interface / Union 型は生成しません。

- レスポンスの形は query_gen.go の専用型が表現し、再利用したい応答型は `@goFragment` / autobind で既存 Go 型にバインドするため、スキーマの Object 型モデルはクライアントから参照されない
- 使用判定は、変数定義の Input 型（ネストした Input を再帰的に辿る）と、セレクションセットで参照される Enum 型から行う
- クエリが Input 型も Enum 型も使っておらず、生成する型が1つも無いときは、model ファイルを出力しない（package 句だけのファイルを残さない。前回の生成で出力した model ファイルがあれば消す）

`generate.model.file` の指定有無で使い方が分かれます。

| 観点 | `generate.model.file` を指定 | `generate.model.file` を省略 |
| --- | --- | --- |
| gqlgenc の model 生成 | する（modelgen が動く） | しない |
| 生成される型 | クエリで使う **Input 型・Enum 型のみ** | なし |
| Object / Interface / Union | 生成しない | 生成しない |
| モデルの入手元 | gqlgenc が生成したものを使う | `bind.type.packages` で既存モデル（server 側 gqlgen 生成 など）を参照 |
| 主な用途 | client と server で model を**共有しない** | client と server で model を**共有する** |

enum には gqlgen が `MarshalJSON` / `UnmarshalJSON` を生成するため（[gqlgen#3663](https://github.com/99designs/gqlgen/pull/3663)）、json.Marshal でそのままシリアライズできます。

生成された enum の `UnmarshalJSON` は `IsValid()` で未知の値を拒否します。そのため、**コード生成後にサーバー側スキーマへ enum 値が追加されると、その値を含むレスポンス全体がデコードエラーになります**（未知 enum を素通しする前方互換動作ではありません）。サーバーが enum 値を増やしたら、クライアントを再生成してください。これは強い型安全と引き換えの挙動です。

### query_gen.go（querygen）

オペレーションごとに以下を生成します。

- レスポンス型: セレクションセットの構造に対応したネスト構造体。各フィールドに json タグが付く。`generate.query.getters: true` を指定した場合のみ、各フィールドに nil レシーバ安全な getter メソッドも生成する（デフォルトは生成せず、フィールドへ直接アクセスする）。getter は query_gen.go に生成される全型（オペレーション応答型・生成フラグメント型）に一律で適用される。構造体のフィールドの getter は、getter をつないで呼べるように（`t.GetUser().GetName()`）フィールドへのポインタを返し、それ以外のフィールドの getter は値を返す
- フラグメント対応:
  - フラグメントスプレッドは `json:"-"` 付きの名前付きフィールド（型名と同名）として表現し、UnmarshalJSONFrom 内で同じ JSON データから直接デコードする。**埋め込みフィールドにはしない**（理由は後述の「フラグメントスプレッドを埋め込まない理由」）。アクセスは常に `t.<フラグメント名>.<フィールド>`
  - インラインフラグメント（`... on Type`）の枝は `親型名_型条件` の名前付き公開型（例: `UserOperation_User_User`）として生成され、`__typename` の値を見て対応するフィールドにデコードされる。名前付き型のため、利用側は json タグを書かずに値を構築できる。`__typename` がクエリに無くても、インラインフラグメントを含む選択セットには生成時に `__typename` を自動で追加するため、interface / union のデコードが常に動作する
    - 型条件が interface / union のとき（`... on Node`）は、その型条件を満たす具体型（interface を実装する Object 型・union のメンバー）の `__typename` で値が入る。1つの具体型が複数の型条件を満たすとき（`... on Node` と `... on Image`）は、該当する枝すべてに値が入る
    - 同じ型への型条件を複数回書くと（`... on Item { id } ... on Item { name }`）、選択を合わせた1つの枝になる。型条件の無いインラインフラグメント（`... { id }` / `... @include(if: $x) { id }`）は、外側の型への型条件として扱う
  - 同じレスポンスキーのフィールドを複数回選択すると（`detail { code } detail { note }`）、GraphQL のフィールド収集と同じくサブセレクションを合わせた1つのフィールドになる
  - Go の名前が重なる選択は生成時にエラーにする。別名 `Item` のフィールドと `... on Item`、フラグメント `Item` と `... on Item` はどちらも Go のフィールド `Item` になり、片方が生成型から落ちるため。オペレーションとフラグメントの同じ名前（`query Payload` と `fragment Payload`）、フラグメントの名前と入れ子の型の名前（`fragment Q_Payload` と `query Q { payload { ... } }` の `Q_Payload`）は同じ Go の型名になるため。クエリで別名を付けるか、オペレーション・フラグメントの名前を変えて解消する
  - フラグメント定義やフィールド選択に `@goFragment(type: "import/path.Type")` を付けると、型を生成せず指定した既存 Go 型にバインドする（`fragment X on T @goFragment(type: "...") { ... }`）。バインド型のデコードは json/v2 のデフォルト（または型自身の `UnmarshalJSON`）に任せる。`@goFragment` はクライアント側のコード生成専用で、サーバーへ送るクエリからは除去される
  - `bind.fragment.packages` にパッケージを列挙すると、フラグメント名と同名の Go 型がそのパッケージにある場合、`@goFragment` を書かなくても自動でその既存型にバインドする（`bind.type.packages` のクエリ版。マッチ対象はフラグメント名）。明示的な `@goFragment(type: ...)` が付いている場合はそちらが優先される
- `UnmarshalJSONFrom`（json/v2 の `UnmarshalerFrom`）はフラグメントを含む型にのみ生成される。通常フィールドはメソッドを持たない別名型（`type plain T`）を経由して json/v2 のデフォルトデコードに任せ、フラグメントスプレッドと `__typename` 分岐だけを追加でデコードする。フラグメントを含まない型はメソッド自体を生成せず、デフォルトデコードで処理される
- `MarshalJSONTo`（json/v2 の `MarshalerTo`）を `UnmarshalJSONFrom` と対で生成する。フラグメントのフィールド（`json:"-"`）を含めて1つの JSON オブジェクトへ平坦化して出力するため、レスポンス型を json/v2 で JSON 化して保存・復元するラウンドトリップが成立する。ゼロ値のフィールドは省略されるため、出力は「復元すると同じ Go 値になる JSON」であり、サーバーレスポンスそのものの再現ではない。同じ値からは毎回同じ JSON になる（フラグメントをまとめたオブジェクトのメンバーは、キーの昇順に並ぶ）。v1 の `encoding/json` は `MarshalJSONTo` を呼ばないため、永続化には `encoding/json/v2` を使うこと
- クエリドキュメント定数（`<オペレーション名>Document`）
- `@skip(if:)` / `@include(if:)` の付いたフィールドは、スキーマが非 null でもポインタ（nullable）で生成する。これらは条件によってレスポンスから欠落し得るため、欠落を `nil` で表現できるようにするため。`@skip` / `@include` 自体はサーバーへ送るクエリにそのまま保持される。同じフィールドを条件付きの選択と条件の無い選択（または条件の違う選択）で選ぶと（`payload @include(if: $x) { success } payload { message }`）、`payload` は返っても `success` は返らないことがあるため、条件付きの選択のサブフィールドもポインタにする（条件の無い選択にも現れるものを除く）

### フラグメントスプレッドを埋め込まない理由

フラグメントスプレッドは **埋め込みフィールドではなく名前付きフィールド**（`<フラグメント名> <フラグメント型> json:"-"`）として生成します。

```go
type OptionalProfile struct {
	PublicProfileFields  PublicProfileFields  `json:"-"` // { id, status }
	PrivateProfileFields PrivateProfileFields `json:"-"` // { id, age }
}
```

埋め込みにすると Go のフィールド昇格が働き、**複数のフラグメントが同名フィールドを持つと曖昧（ambiguous selector）になりコンパイルエラー**になります。上の例で `PublicProfileFields` と `PrivateProfileFields` がどちらも `id` を持つ場合、埋め込みでは Go の規則「最も浅い深さに一意なフィールドが無ければ不正」により `op.id` がコンパイルエラーになります（`Status` / `Age` のように片方にしか無いフィールドは一意なので昇格でき、`op.Status` は通ります）。また直接選択したフィールドと同名のフラグメントフィールドは、直フィールドが shadow して勝つため由来が非自明になります。

これらを避けるため埋め込まず、アクセスは常に `t.<フラグメント名>.<フィールド>`（例: `op.PublicProfileFields.ID`）に統一しています。名前付きでも、デコードは `UnmarshalJSONFrom` 内で各フラグメントを同じ JSON データから個別に展開するため値は正しく入ります（埋め込みの「昇格による短縮アクセス」だけを手放し、デコードの正しさは保たれます）。

### omitzero タグの付与（input / model / query）

`omitzero` json タグは、`model_gen.go`（gqlgen modelgen）の **nullable フィールド**に付与されます（input 型・object 型の両方。gqlgenc が内部で常に有効化しています）。`query_gen.go` のレスポンス型には付与しません（フラグメントを含む型の再マーシャルは、生成される `MarshalJSONTo` がゼロ値省略込みで行います）。

| 対象 | `omitzero` | 理由 |
|---|---|---|
| **input model**（`model_gen.go` の input 型の nullable フィールド） | 付く | variables として送信されるため意味がある（未設定なら省略 = undefined） |
| **model**（`model_gen.go` の object/出力型の nullable フィールド） | 付く | gqlgen 標準の挙動。クライアントはレスポンスを query のレスポンス型へデコードするため、出力モデル自体はマーシャルされず実質的な影響は小さい |
| **query**（`query_gen.go` のレスポンス型） | 付かない | 再マーシャルは生成される `MarshalJSONTo` がゼロ値省略込みで行うためタグは不要 |

`omitzero` の付与に加え、input の nullable フィールドが `graphql.Omittable[T]` になること（未設定（undefined）/ 明示的な null / 値 を区別できる3状態。後述の「variables の undefined / null / 値の指定」参照）も、いずれも gqlgenc が内部で常に有効化しているため設定は不要です。

### client_gen.go（clientgen）

オペレーションごとに型付き variables 構造体（`<オペレーション名>Vars`）と `client.Operation` 値（`<オペレーション名>Op`）を生成します。実行は `Post` メソッドで行い、変数名や型のミスはコンパイルエラーになります。

```go
type UserOperationVars struct {
	ArticleID string                  `json:"articleId"`
	Size      graphql.Omittable[*int] `json:"size,omitzero"`
}

var UserOperationOp = client.Operation[client.Query, UserOperationVars, domain.UserOperation]{
	Name:     "UserOperation",
	Document: domain.UserOperationDocument,
}
```

```go
res, err := c.Post(ctx, query.UserOperationOp, query.UserOperationVars{
	ArticleID: "article-1",
	Size:      graphql.OmittableOf[*int](&size),
})
```

### variables の undefined / null / 値の指定（Omittable）

nullable な input フィールドと nullable なオペレーション変数は、`graphql.Omittable[T]` 型で生成されます（gqlgenc が内部で常に有効化。json タグには `omitzero` が付きます）。これにより、生成時に挙動を固定することなく、**フィールド/変数ごと・呼び出しごとに undefined（省略）/ null / 値を実行時に使い分け**られます。

```go
type UpdateUserInput struct {
	ID       UserID                                `json:"id"`            // 必須 → 常に送信
	Name     graphql.Omittable[*string]            `json:"name,omitzero"` // nullable → 可変
	Settings graphql.Omittable[*UserSettingsInput] `json:"settings,omitzero"`
}
```

```go
name := "Alice"

// 省略（undefined）: JSON に含めない → サーバーはスキーマのデフォルト/未指定として扱う
Name: graphql.Omittable[*string]{},
// 明示的な null: "name":null
Name: graphql.OmittableOf[*string](nil),
// 値: "name":"Alice"
Name: graphql.OmittableOf(&name),
```

各フィールドは独立しているため、「Name は省略・Settings は null・Tags は値」のような組み合わせも自由です。生成時に `omitzero` を固定するトグルは不要で、`graphql.Omittable[T]` により実行時に制御します。

注意:

- 同じ仕組みが **オペレーション変数**にも適用されます。nullable な変数（例 `$size: Int` → `Vars.Size graphql.Omittable[*int]`）も undefined（省略）/ null / 値を区別でき、省略するとスキーマのデフォルト（`$x: Int = 5` やフィールド引数の `= ...`）が適用されます。非 nullable（必須）変数（例 `$id: ID!` → `Vars.ID string`）は素の型で常に送信されます。既定値を持つ変数は、型が非 nullable でも省略できるため `graphql.Omittable[T]` になります（例 `$first: Int! = 5` → `Vars.First graphql.Omittable[int]`。省略するとサーバーが既定値 5 を使います）。
- input オブジェクト・変数いずれも、非 nullable（必須）のもの（例 `id: ID!`）は省略できず常に送信されます。

## ランタイム（client パッケージ）

### API

- `client.NewClient(endpoint string, options ...Option) *Client` — query / mutation 用のクライアント（`Post` / `Get`）
- `client.NewSubscriptionClient(endpoint string, options ...Option) *SubscriptionClient` — subscription 用のクライアント（`Subscribe`）。endpoint は WebSocket URL（`ws://` / `wss://`）を直接渡す
- `client.Option` — クライアントを設定する。`NewClient` / `NewSubscriptionClient` に渡すか、`Post` / `Get` / `Subscribe` に渡すと、クライアントの設定に重ねて**その呼び出しだけ**に適用される。`Option` は `HTTPOption` か `MarshalOptions` の戻り値で、gqlgenc の外では実装できない。nil の `Option` は無視される
- `client.HTTPOption`（`func(*http.Client) *http.Client`）— 使用する `http.Client` を返す関数。gqlgenc は HTTP のヘルパーを一切提供せず、ユーザが自分で書く。`HTTPOption` 内で `http.Client` をコピーして返せば、基底クライアントや共有 `http.Client`（`http.DefaultClient` など）を汚さない。名前の無い `func(*http.Client) *http.Client` 型の関数の値は `client.HTTPOption(f)` で変換する
- `client.MarshalOptions(opts ...json.Options) Option` — variables のエンコードに `encoding/json/v2` のオプションを足す（「[variables のエンコード](#variables-のエンコードmarshaloptions)」）
- `client.Operation[Kind, Vars, Res]` / `(*Client).Post[Kind, Vars, Res](ctx, op, vars, options...)` — clientgen が生成する Operation 値を型付き variables で実行するジェネリックメソッド（Go 1.27 の generic methods を使用）。`Kind` は `client.Query` / `client.Mutation` / `client.Subscription` のいずれかで、`Post` は query / mutation のみ受け付ける
- `(*Client).Get[Vars, Res](ctx, op, vars, options...)` — query オペレーションを HTTP GET で実行する。variables は URL に JSON エンコードされる。GraphQL 仕様により GET は mutation に使えず、`Kind` の型制約でコンパイル時に防がれる
- `(*SubscriptionClient).Subscribe[Vars, Res](ctx, op, vars, options...) iter.Seq2[*Res, error]` — subscription オペレーションを WebSocket で実行し、結果を逐次返すイテレータを返す

それぞれの動くコード例は、`client` パッケージの Example テスト（`client/example_test.go`・`client/example_option_test.go`）にあります。`Post`・ファイルアップロード・`Get`・GraphQL エラーと HTTP エラーの取り出し・`Subscribe`・`HTTPOption` の書き方・`MarshalOptions` を扱い、`go test` が出力を確かめます。

### HTTP のカスタマイズ（ヘッダー・認証）

**設計方針**: gqlgenc は `http.Client` の設定責務を持たず、ユーザに全権を渡します。ヘッダー付与・認証・タイムアウト・ロギング・リトライ・テスト用 transport などは、すべて標準の `net/http`（`http.RoundTripper`）と自前の `HTTPOption` で行います。GraphQL クライアント自身は `WithRoundTripper` / `WithHTTPClient` / `WithHTTPHeader` などの **HTTP のオプションヘルパーを一切提供しません**（v0 の Interceptor も廃止）。`HTTPOption` は `func(*http.Client) *http.Client` なので、使用する `http.Client` を自由に組み立てて返せます。

```go
// ヘッダー付与・認証などは自前の http.RoundTripper で行う。RoundTripper は
// リクエストごとに呼ばれるため、ローテーションするトークンや ctx 由来の値にも対応できる
type authTransport struct{ base http.RoundTripper }

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
    req = req.Clone(req.Context()) // RoundTripper は元のリクエストを変更しない
    req.Header.Set("Authorization", "Bearer "+tokenFrom(req.Context()))
    return t.base.RoundTrip(req)
}

// gqlgenc はヘルパーを提供しないので、transport を包む HTTPOption は自分で書く。
// 共有 http.Client を汚さないようコピーしてから transport を差し替える。
withTransport := func(wrap func(http.RoundTripper) http.RoundTripper) client.HTTPOption {
    return func(c *http.Client) *http.Client {
        base := c.Transport
        if base == nil {
            base = http.DefaultTransport
        }
        cc := *c
        cc.Transport = wrap(base)
        return &cc
    }
}

c := client.NewClient(endpoint, withTransport(func(base http.RoundTripper) http.RoundTripper {
    return authTransport{base: base}
}))

// 呼び出し単位で付与する場合は Post / Get / Subscribe にオプションとして渡す
c.Post(ctx, op, vars, withTransport(func(base http.RoundTripper) http.RoundTripper {
    return authTransport{base: base}
}))

// 独自の http.Client（タイムアウト等）をまるごと使いたい場合は、それを返す HTTPOption を書く。
// Option は interface なので、関数リテラルは HTTPOption に変換して渡す
c2 := client.NewClient(endpoint, client.HTTPOption(func(*http.Client) *http.Client {
    return &http.Client{Timeout: 10 * time.Second}
}))
```

ヘッダーを付与する `HTTPOption` を返すヘルパー（`withHeader`）も、`withTransport` を使って自分で書けます。

```go
// http.RoundTripper を関数リテラルで書くためのアダプタ
type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// 任意の HTTP ヘッダーを付与する HTTPOption を返すヘルパー
withHeader := func(headers http.Header) client.HTTPOption {
    return withTransport(func(base http.RoundTripper) http.RoundTripper {
        return roundTripperFunc(func(req *http.Request) (*http.Response, error) {
            req = req.Clone(req.Context()) // RoundTripper は元のリクエストを変更しない
            for key, values := range headers {
                for _, value := range values {
                    req.Header.Add(key, value)
                }
            }
            return base.RoundTrip(req)
        })
    })
}

// クライアント全体に固定ヘッダーを設定する
c3 := client.NewClient(endpoint, withHeader(http.Header{
    "X-Api-Key":        {"my-api-key"},
    "X-Client-Version": {"1.2.3"},
}))

// 呼び出し単位で付与する場合は Post / Get / Subscribe に渡す
c3.Post(ctx, op, vars, withHeader(http.Header{"X-Request-Id": {requestID}}))
```

v0 系にあった GraphQL リクエスト・レスポンスの Interceptor も、同じく `http.RoundTripper` で実現します。GraphQL リクエストは HTTP ボディの JSON（`{"query": ..., "variables": ..., "operationName": ...}`）、GraphQL レスポンスはレスポンスボディの JSON（`{"data": ..., "errors": ...}`）そのものなので、transport で両方を観察・加工できます。複数の処理を組み合わせたい場合は `withTransport` を重ねて包めば、v0 の Interceptor チェーン相当になります。

```go
// リクエストボディを読み取り、後段が再度読めるよう復元して返す。
// ボディを観察・加工する transport で再利用できる
func readRequestBody(req *http.Request) ([]byte, error) {
    if req.Body == nil {
        return nil, nil // Get で実行した場合はボディが無く、クエリは req.URL.RawQuery に載る
    }
    body, err := io.ReadAll(req.Body)
    if err != nil {
        return nil, err
    }
    req.Body.Close()
    req.Body = io.NopCloser(bytes.NewReader(body))
    return body, nil
}

// レスポンスボディを読み取り、後段が再度読めるよう復元して返す
func readResponseBody(resp *http.Response) ([]byte, error) {
    body, err := io.ReadAll(resp.Body)
    resp.Body.Close()
    if err != nil {
        return nil, err
    }
    resp.Body = io.NopCloser(bytes.NewReader(body))
    return body, nil
}

// v0 の Interceptor 相当: GraphQL のリクエスト・レスポンス JSON を観察・加工する
type loggingTransport struct{ base http.RoundTripper }

func (t loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
    req = req.Clone(req.Context()) // RoundTripper は元のリクエストを変更しない

    // リクエスト側: {"query": ..., "variables": ..., "operationName": ...}
    reqBody, err := readRequestBody(req)
    if err != nil {
        return nil, err
    }
    log.Printf("graphql request: %s", reqBody)

    resp, err := t.base.RoundTrip(req)
    if err != nil {
        return nil, err
    }

    // レスポンス側: {"data": ..., "errors": ...}
    respBody, err := readResponseBody(resp)
    if err != nil {
        return nil, err
    }
    log.Printf("graphql response: %s", respBody)
    return resp, nil
}

// 戻り値型を http.RoundTripper にしたコンストラクタを用意すると、
// withTransport にそのまま渡せる
func newLoggingTransport(base http.RoundTripper) http.RoundTripper {
    return loggingTransport{base: base}
}

c4 := client.NewClient(endpoint, withTransport(newLoggingTransport))
```

v0 の `RequestInterceptor`（`func(ctx, req, gqlInfo, res, next) error`）の各引数との対応は次のとおりです。

- `ctx` / `req` — `req`（と `req.Context()`）をそのまま使う
- `gqlInfo`（パース済みの Query / Variables / OperationName）— transport が見るのはシリアライズ後の JSON ボディ。必要であればボディを `{"query": ..., "variables": ..., "operationName": ...}` としてデコードして参照する
- `res`（デコード済みレスポンス）— デコードは transport の後段で行われるため、型付きの `res` は transport からは見えない。レスポンスを加工したい場合はレスポンスボディの JSON を書き換えれば、その後のデコード結果に反映される
- `ChainInterceptor` — `withTransport` で包んだ HTTPOption を `NewClient` に複数渡すことで代替する。後に渡したものが外側（先に実行される側）になる

なお、自分で `Accept-Encoding: gzip` を設定している場合、transport が見るレスポンスボディは圧縮されたままです（gqlgenc が展開するのは transport の後段）。設定していなければ Go の `http.Transport` が透過的に展開するため、そのまま JSON として読めます。

テストでは in-memory transport を返す `HTTPOption`（上の `withTransport` 等）で差し替えます。

#### interceptor を自作する

gqlgenc は interceptor を持ちませんが、公開している API だけで、次の 2 つの層のどちらかに作れます。interceptor が何を見る必要があるかで層を選んでください。

| 層 | 見えるもの | 向いている用途 |
|---|---|---|
| 通信（`http.RoundTripper`） | HTTP のリクエストとレスポンス（ヘッダー・URL・ステータス・生の JSON ボディの `errors`・`extensions`） | ヘッダー・認証・ログ・HTTP ステータスによる再送・レートリミット |
| 呼び出し（`Post` を包む関数） | operation 名・型付きの変数・デコード済みのレスポンス・`gqlerror.List` / `*client.HTTPError` としてのエラー | デコード済みレスポンスの後処理・GraphQL のエラーコードによる再送・operation ごとの処理 |

**通信の層。** v0 の interceptor と同じ形の interceptor です。パース済みの GraphQL リクエストを受け取り、`next` を呼んで送信します。`next` を複数回呼べば再送になります（POST のボディは `req.GetBody` で巻き戻せます）。デコードは transport の後段で行われるため、デコード済みのレスポンスはここからは見えません。

```go
// GraphQLRequest は interceptor が見る GraphQL リクエスト
type GraphQLRequest struct {
    Query         string         `json:"query"`
    Variables     jsontext.Value `json:"variables"`
    OperationName string         `json:"operationName"`
}

// Interceptor はパース済みのリクエストを受け取り、next を呼んで送信する
type Interceptor func(req *http.Request, gql GraphQLRequest, next func(*http.Request) (*http.Response, error)) (*http.Response, error)

// parseGraphQLRequest は POST のボディ（JSON）か GET のクエリパラメータから GraphQL リクエストを読む
func parseGraphQLRequest(req *http.Request) (GraphQLRequest, error) {
    var gql GraphQLRequest
    if req.Method == http.MethodGet {
        q := req.URL.Query()
        gql.Query, gql.OperationName = q.Get("query"), q.Get("operationName")
        gql.Variables = jsontext.Value(q.Get("variables"))
        return gql, nil
    }
    if strings.HasPrefix(req.Header.Get("Content-Type"), "multipart/form-data") {
        return gql, nil // アップロード: リクエストは "operations" パートにある。この例ではパースしない
    }
    body, err := readRequestBody(req) // 上で定義したもの
    if err != nil {
        return gql, err
    }
    err = json.Unmarshal(body, &gql)
    return gql, err
}

// withInterceptors は interceptor を 1 つの transport につなぐ。先頭の interceptor が最初に（最も外側で）動く
func withInterceptors(interceptors ...Interceptor) client.HTTPOption {
    return withTransport(func(base http.RoundTripper) http.RoundTripper {
        return roundTripperFunc(func(req *http.Request) (*http.Response, error) {
            req = req.Clone(req.Context()) // RoundTripper は元のリクエストを変更しない
            gql, err := parseGraphQLRequest(req)
            if err != nil {
                return nil, err
            }
            next := base.RoundTrip
            for i := len(interceptors) - 1; i >= 0; i-- {
                interceptor, inner := interceptors[i], next
                next = func(req *http.Request) (*http.Response, error) { return interceptor(req, gql, inner) }
            }
            return next(req)
        })
    })
}

// operation 名・ステータスコード・所要時間をログに出す interceptor
func logging(req *http.Request, gql GraphQLRequest, next func(*http.Request) (*http.Response, error)) (*http.Response, error) {
    start := time.Now()
    resp, err := next(req)
    if err != nil {
        return nil, err
    }
    log.Printf("%s: %d in %s", gql.OperationName, resp.StatusCode, time.Since(start))
    return resp, nil
}

c5 := client.NewClient(endpoint, withInterceptors(logging))
```

**呼び出しの層。** `Post` を包む関数は、デコード済みのレスポンスとパース済みのエラーを見られるため、ボディをパースする必要がありません。`Operation` は operation の種類を型引数として持つため、包む関数は独自の制約で query と mutation を受け取れます。その制約の型集合は `Post` の制約と同じなので、`Post` に渡せます。

```go
// CallInterceptor は operation 名・型付きの変数・デコード済みのレスポンスを受け取る
type CallInterceptor func(ctx context.Context, opName string, vars any, next func(context.Context) (any, error)) (any, error)

// PostWithInterceptors は query か mutation の operation を、interceptor を通して c.Post で実行する。
// 先頭の interceptor が最初に（最も外側で）動く
func PostWithInterceptors[Kind interface{ client.Query | client.Mutation }, Vars, Res any](ctx context.Context, c *client.Client, op client.Operation[Kind, Vars, Res], vars Vars, interceptors ...CallInterceptor) (*Res, error) {
    call := func(ctx context.Context) (any, error) { return c.Post(ctx, op, vars) }
    for i := len(interceptors) - 1; i >= 0; i-- {
        interceptor, inner := interceptors[i], call
        call = func(ctx context.Context) (any, error) { return interceptor(ctx, op.Name, vars, inner) }
    }
    res, err := call(ctx)
    r, _ := res.(*Res)
    return r, err
}

// すべての GraphQL エラーのコードが "NETWORK" である間、最大 3 回再送する interceptor。
// mutation は冪等ではないため、query を実行するときだけ渡す
// （または client.Operation[client.Query, Vars, Res] だけを受け取る query 専用の関数を書く）
func retryNetworkErrors(ctx context.Context, opName string, vars any, next func(context.Context) (any, error)) (any, error) {
    for attempt := 1; ; attempt++ {
        res, err := next(ctx)
        var gqlErrs gqlerror.List
        if err == nil || attempt == 3 || !errors.As(err, &gqlErrs) || !allNetwork(gqlErrs) {
            return res, err
        }
        log.Printf("retrying %s (attempt %d): %v", opName, attempt, err)
    }
}

func allNetwork(errs gqlerror.List) bool {
    for _, e := range errs {
        if code, _ := e.Extensions["code"].(string); code != "NETWORK" {
            return false
        }
    }
    return len(errs) > 0
}

res, err := PostWithInterceptors(ctx, c, query.GetUserOp, query.GetUserVars{ID: "user-1"}, retryNetworkErrors)
```

2 つの層は組み合わせられます。HTTP に関わる処理は `withInterceptors(...)` を `NewClient` に渡し、型に関わる処理は呼び出しを `PostWithInterceptors` で包みます。

### リクエスト仕様

- HTTP POST で送信する
- `Content-Type: application/json;charset=utf-8`
- `Accept: application/graphql-response+json;charset=utf-8` と `application/json;charset=utf-8`
- ボディは `{"query": ..., "variables": ..., "operationName": ...}` を json/v2 でエンコードしたもの

GET で実行する場合（`Get` メソッド）は [GraphQL-over-HTTP 仕様](https://graphql.github.io/graphql-over-http/draft/)に従い、`query` / `operationName` / `variables`（JSON 文字列）を URL のクエリ文字列にエンコードします。ボディは持たないため `Content-Type` は付けず、`graphql.Upload` を含む variables はエラーになります（`graphql.Omittable` に包んだ Upload も同じ）。CDN やプロキシでのキャッシュに有効ですが、大きなクエリ・変数は URL 長制限に注意してください。

### variables のエンコード（MarshalOptions）

variables は `encoding/json/v2` の既定でエンコードされるため、nil スライスは `[]`、nil マップは `{}` として送信されます（`encoding/json` を使っていた v0 は `null`）。`MarshalOptions` は、`Post`・`Get`・`Subscribe` のエンコードに `encoding/json/v2` のオプションを足します。レスポンスのデコードは変えません。

```go
// クライアントのすべての呼び出しで、nil スライスと nil マップを v0 と同じく null で送る
nilAsNull := client.MarshalOptions(json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true))
c := client.NewClient(endpoint, nilAsNull)

// 呼び出しに渡したオプションはクライアントのものに重ねて適用され、同じ種類のオプションは後のものが勝つ
c.Post(ctx, op, vars, client.MarshalOptions(json.FormatNilSliceAsNull(false)))
```

- オプションは `graphql.Omittable` の中の値にも効きます
- `json.WithMarshalers` で渡した marshaler は gqlgenc の marshaler とつながれ、`graphql.Upload` と `graphql.Omittable` は gqlgenc のものが優先されるため、ファイルアップロードはそのまま動きます
- オプションはリクエスト全体（`query` / `variables` / `operationName`）に効きます。サーバが受け取る JSON が変わるので、`json.StringifyNumbers` のようなサーバが読めないオプションは渡さないでください
- `encoding/json/v2` の struct tag の `format` オプション（`format:emitnull` など）は、標準ライブラリでは使えません（「unsupported `format` tag option」でエンコードに失敗します）。`MarshalOptions` を使わずに 1 つのフィールドだけ `null` で送るには、ポインタ型（nil の `*[]T`）を使ってください

### ファイルアップロード

variables に `graphql.Upload`（`github.com/99designs/gqlgen/graphql`）が含まれる場合、`Post` は [graphql-multipart-request-spec](https://github.com/jaydenseric/graphql-multipart-request-spec) に従った multipart/form-data リクエストを自動的に組み立てます。Upload は variables のエンコード中に検出されるため、ネストした input オブジェクトやリストの中にあっても、nullable な変数・input フィールドに生成される `graphql.Omittable[*graphql.Upload]` の中にあっても動作します。Upload が含まれない場合は通常の JSON リクエストになります。`File` が nil の Upload（必須の `Upload!` 変数の設定し忘れなど）と、`ContentType` が改行を含む Upload は、リクエストを送らずにエラーになります。

リクエストボディは `io.Pipe` でストリーミング送信するため、ファイル本体をメモリに溜め込みません（大きなファイルでもメモリ使用量は一定）。各ファイルパートの `Content-Type` は `Upload.ContentType` を指定していればそれを使い、無ければ `application/octet-stream` になります。

### レスポンス解析とエラー

- `Content-Encoding: gzip` のレスポンスは透過的に展開される
- レスポンスボディを走査して `data` の生 JSON を取り出し、`errors` は `gqlerror.List`（vektah/gqlparser）としてデコードする。`data` は `errors` を読み終えてからレスポンス型へデコードするため、`data` が型と一致しなくても同梱された GraphQL エラーをデコードエラーで握り潰さず、GraphQL エラーを優先して返す
- エラー時は `ErrorResponse` が返り、`errors.As` で `*client.HTTPError`（HTTP ステータス異常）や `gqlerror.List`（GraphQL エラー）を取り出せる
- GraphQL エラー時もデコード済みの部分データが `Post` の戻り値として返る（GraphQL は data と errors の共存を許すため）
- HTTP ステータスが 2xx でも GraphQL レスポンスとしてパースできない場合はエラーになる
- HTTP ステータスが異常（非2xx）のとき、`HTTPError.Message` にはレスポンスボディの先頭 1 KiB だけを埋め込み（巨大・機微なエラーページがエラー文字列やログを汚さないため）、全文は `HTTPError.Body` に保持する
- デコードはレスポンスがスキーマの nullability に従うことを前提とする。スキーマが非 null としていたフィールドをサーバーが `null` で返すと、json/v2 がサイレントにゼロ値（空文字・0 など）へデコードし、`null` と「フィールド欠落」を区別しない。コード生成後にサーバー側スキーマが非 null→null へ変わるスキーマ drift はクライアントでは検知できない
- interface / union のデコードは応答に `__typename` が含まれることを前提とする（クエリには生成時に自動付与する。前述「query_gen.go（querygen）」参照）。サーバーが `__typename` を返さないと、どのインラインフラグメントの枝にもマッチせず、該当フィールドはゼロ値（ポインタなら nil）のままになる（エラーにはならない）

### Subscription

subscription オペレーションは subscription 専用の `SubscriptionClient`（`NewSubscriptionClient` で生成）の `Subscribe` メソッドで実行します。[graphql-transport-ws](https://github.com/enisdenjo/graphql-ws) プロトコルで WebSocket 接続し、結果を `iter.Seq2[*Res, error]` として逐次返します。query / mutation の `Client` とは別の型です。

```go
c := client.NewSubscriptionClient("wss://api.example.com/graphql")

for res, err := range c.Subscribe(ctx, query.OnMessageOp, query.OnMessageVars{RoomID: "1"}) {
	if err != nil {
		// エラー処理
		break
	}
	fmt.Println(res.OnMessage.Body)
}
```

- 接続は呼び出しごとに開かれ、サーバーの `complete`、`error`、WebSocket の正常クローズ（1000 / 1001）、または `ctx` の完了で終了します（`range` を抜けた時点でも接続を閉じます）。`complete` を送らずに正常クローズするサーバーでもエラーにはなりません
- `ctx` がキャンセルされた場合、イテレータはキャンセルエラーを yield せずに終了します
- ハンドシェイク中（`connection_ack` 待ち）にサーバーが `ping` を送ってきても、`pong` で応答して `connection_ack` を待ち続けます
- `query`/`mutation` と同じ `client.Operation` 値（`<オペレーション名>Op`）をそのまま使えます。clientgen は subscription も他のオペレーションと同じく `<オペレーション名>Vars` / `<オペレーション名>Op` を生成します

### 操作種別と型安全

clientgen は各オペレーションの種別（query / mutation / subscription）を `client.Operation` の `Kind` 型パラメータに埋め込みます。これにより、実行メソッドと操作種別の不一致がコンパイルエラーになります。

```go
var UserOperationOp = client.Operation[client.Query, ...]{...}
var UpdateUserOp    = client.Operation[client.Mutation, ...]{...}
var CountOp         = client.Operation[client.Subscription, ...]{...}
```

- `Get` は `client.Query` のみ受け付けます（GET で mutation は GraphQL 仕様違反）
- `Post` は `client.Query` / `client.Mutation` を受け付けます（subscription は不可）
- `Subscribe` は `client.Subscription` のみ受け付けます

### null と undefined の区別

input 型の nullable フィールドは `graphql.Omittable[T]` になり（gqlgenc が内部で常に有効化）、null と undefined を区別して送信できます。

```go
// undefined: キー自体が送信されない
input := UpdateUserInput{
	Name: graphql.Omittable[*string]{},
}

// null: {"name": null} が送信される
input := UpdateUserInput{
	Name: graphql.OmittableOf[*string](nil),
}
```

## アーキテクチャと処理フロー

`gqlgenc` コマンドは次の順に処理します。

1. **設定読み込み**（`config.LoadConfig`）: 設定ファイルの探索、YAML パース（環境変数展開・未知キー検出）、バリデーション
2. **前回の出力の退避**（`output_backup.go` の `backupOutputs`）: 設定された出力ファイル（model / query / client）を `<ファイル名>.gqlgenc.bak` へ移す。出力先のパッケージを束縛先としてロードするときに、前回の生成物の型を拾わないようにするためである。以降のどこかで失敗したときは、退避したファイルを元へ戻す（前回の出力を消さない）。プロセスが強制終了されて退避ファイルが残った場合は、次の実行がそれを前回の出力として扱い、成功か失敗かに応じて片付ける
3. **スキーマ読み込み**（`schema.go` の `loadSchema`）: `schema.files` のファイルを読むか、`schema.endpoint` 指定時は `introspection.LoadRemoteSchema` でサーバーからスキーマを取得する。`LoadRemoteSchema` は、サーバーが introspection のどの部分（deprecated な引数・input フィールド、repeatable なディレクティブ）に対応しているかを問い合わせてから、対応している部分だけを使う introspection クエリを送る。`schema.federation.version` を指定したときは、federation のディレクティブの定義をスキーマへ足す
4. **型の束縛**（`schema.go` の `bindTypes`）: gqlgen の設定を組み立てて `Init()` を実行し、`bind.type.packages` のパッケージから同じ名前の Go 型を束縛する。interface の実装リストをソートして出力を決定的にする。gqlgen の設定は利用者に見せず、ここで v3 が常に使う値に固定する
5. **クエリ読み込み**（`queryparser.Load`）: クエリファイルをパースしてスキーマに対して検証し、オペレーション単位の QueryDocument（参照フラグメント込み）に分割する
6. **コード生成**（`plugins.GenerateCode`）: modelgen → オペレーションとレスポンスの型の構築（codegen）→ querygen → clientgen の順に実行する。codegen は、レスポンスの型ごとに型名とフィールドの一覧（選択の種類・インラインフラグメントの型条件を満たす具体型つき）を作り、querygen はそれを読んで書き出すだけで、選択の種類を判定し直さない
7. **出力の検査**（`output_validate.go` の `validateOutputs`）: 生成した出力ファイルが Go のソースとして構文解析できることを確かめる。model を書く gqlgen も、query と client を書く gqlgenc（`internal/gosrc` の `WriteFile`）も、出力の整形（gofmt）に失敗したときは整形前の内容をそのまま出力する。束縛した型を解決できなかったときに出る `*invalid type` のような読めないコードを出力として採用しないよう、ここで失敗にして前回の出力へ戻す。エラーには、最初の構文エラーの位置とその行、束縛に使うパッケージの読み込みエラー（あれば）を載せる
8. **出力の確定**（`output_backup.go` の `commitOutputBackups`）: 使用フィルタがすべての型を除いて宣言の無くなった model ファイルを消し、生成した内容が前回と同じ出力は前回のファイルを戻す（更新時刻が変わらないので、下流のビルドが走り直さない）。内容が変わった出力だけが、生成したファイルに置き換わる

### シーケンス図（コード生成）

```mermaid
sequenceDiagram
    autonumber
    actor U as ユーザー
    participant run as run.go
    participant cfg as config
    participant intro as introspection
    participant cl as client
    participant srv as GraphQLサーバー
    participant qp as queryparser
    participant gen as plugins / codegen
    participant out as 生成ファイル

    U->>run: gqlgenc 実行
    run->>cfg: FindConfigFile + LoadConfig
    Note over cfg: 設定ファイル探索 / YAMLパース<br/>検証 / schema.files のグロブの展開
    cfg-->>run: *Config（設定の値だけを持つ）

    run->>out: 前回の出力を .gqlgenc.bak へ退避（失敗時は元へ戻す）

    alt schema.files（ローカル）
        run->>run: loadSchema: スキーマファイルを AST 化
    else schema.endpoint（リモート）
        run->>intro: LoadRemoteSchema(endpoint)
        intro->>cl: client.Post(capability の問い合わせ)
        cl->>srv: HTTP POST
        srv-->>cl: introspection の型が持つフィールドと引数
        cl-->>intro: introspection.CapabilityQuery（失敗したら capability なしとして続ける）
        intro->>cl: client.Post(NewQuery(capabilities))
        cl->>srv: HTTP POST
        srv-->>cl: __schema 結果
        cl-->>intro: introspection.Query
        intro->>intro: SchemaFromIntrospection → AST
        intro-->>run: schema (AST)
    end
    run->>run: bindTypes: gqlgen Init() / autobind / Implements ソート

    run->>qp: Load(schema, query.files)
    qp->>qp: クエリファイルを glob で読込
    qp->>qp: パース + __typename 注入 + @goFragment 宣言
    qp->>qp: 検証 + オペレーション単位へ分割
    qp-->>run: QueryDocument / OperationQueryDocuments

    run->>gen: GenerateCode(設定, 束縛の結果, クエリ)
    opt generate.model.file 指定あり
        gen->>out: model_gen.go（modelgen）
    end
    gen->>gen: CreateResponseTypes → レスポンスの型（型名とフィールドの一覧）
    gen->>gen: @goFragment 除去 + Document ミニファイ
    opt generate.query.file 指定あり
        gen->>out: query_gen.go（レスポンス型 + UnmarshalJSONFrom）
    end
    opt generate.client.file 指定あり
        gen->>out: client_gen.go（Vars 構造体 + Op 値）
    end

    run->>out: 出力の検査（Go として読めない出力があれば失敗にして前回の出力へ戻す）
    run->>out: 出力の確定（内容が前回と同じ出力は前回のファイルを戻す / 退避を削除）
```

### シーケンス図（ランタイム）

```mermaid
sequenceDiagram
    autonumber
    actor App as アプリ
    participant C as client.Client
    participant SC as SubscriptionClient
    participant S as GraphQLサーバー

    Note over App,S: Query / Mutation … client.Client.Post（POST）/ Get（GET）
    App->>C: Post / Get(ctx, op, vars)
    C->>C: vars を json/v2 でエンコード<br/>Upload があれば multipart に切替
    C->>S: HTTP リクエスト（query / variables / operationName）
    S-->>C: data + errors（gzip 対応）
    C->>C: レスポンスを解析し *Res に UnmarshalJSONFrom
    C-->>App: *Res, error（NetworkError / GqlErrors）

    Note over App,S: Subscription … SubscriptionClient.Subscribe（graphql-transport-ws）
    App->>SC: Subscribe(ctx, op, vars) で iterator 取得
    SC->>S: WebSocket Dial
    SC->>S: connection_init
    S-->>SC: connection_ack
    SC->>S: subscribe（query / variables）
    loop イベントごと
        S-->>SC: next（data）
        SC-->>App: yield(*Res, error)
    end
    S-->>SC: complete
    SC-->>App: イテレーション終了
```

### パッケージ構成

| パッケージ | 役割 |
|---|---|
| `main` | エントリポイント。上記フローの実行（`run.go`）、スキーマ読み込みと型の束縛（`schema.go`）、出力の退避・検査・確定（`output_backup.go`・`output_validate.go`）。スキーマ・束縛の結果・クエリは、各段階の戻り値として次の段階へ渡す |
| `config` | 設定ファイルの読み込み・検証。`Config` は設定の値だけを持ち、スキーマやクエリなど読み込んだ結果は持たない。出力先（`PackageConfig`）のパッケージ名と import パスは、出力先のディレクトリから決める |
| `introspection` | イントロスペクション結果から GraphQL スキーマ（AST）を構築。リモート取得（`LoadRemoteSchema`、`client` 再利用）も担う |
| `queryparser` | クエリファイルの読み込み（`Load`）、パース・検証、オペレーション分割、使用型の収集 |
| `codegen` | オペレーションと、レスポンスの型（型名・フィールド・選択の種類）の構築 |
| `plugins` | コード生成の実行（`GenerateCode`）。modelgen → codegen → querygen → clientgen の順に呼ぶ |
| `plugins/modelgen` | gqlgen modelgen のラップ（未使用型のフィルタリング） |
| `plugins/querygen` | レスポンス型・UnmarshalJSONFrom / MarshalJSONTo・ドキュメント定数の生成 |
| `plugins/clientgen` | 型付き Operation 値の生成 |
| `internal/typebind` | 束縛先の Go パッケージの読み込みと、束縛先の Go 型の解決 |
| `internal/gosrc` | 生成する Go のソースを書くための道具。GraphQL の名前から Go の名前への変換（`ToGo`）、生成するファイルの import の管理（`Imports`）、整形と書き出し（`WriteFile`） |
| `client` | ランタイムの HTTP クライアント |

### コードの読み方

gqlgenc のコードを初めて読むときは、出力から入力へさかのぼる順に読むと、各パッケージが何のためにあるかを追いやすくなります。

1. **入力と出力を見比べる**（`testdata/integration/basic/`）: 設定（`.gqlgenc.yml`）・スキーマ（`schema/schema.graphql`）・クエリ（`query/query.graphql`）が入力で、`domain/query_gen.go` と `query/client_gen.go` が出力です。`run_test.go` の `Test_IntegrationTest_*` は、このディレクトリで生成を実行し、出力を `want/*.txt` と比べ、生成したクライアントでテスト用のサーバーを呼びます。`testdata/integration/` の他のディレクトリは、ディレクトリ名の機能やエラーを 1 つずつ扱います
2. **出力を書くコードを読む**（`plugins/clientgen`・`plugins/querygen`）: `client_gen.go` の Vars 構造体と Operation 値は `plugins/clientgen/template.tmpl` が書きます。`query_gen.go` のドキュメント定数は `plugins/querygen/template.tmpl` が書き、レスポンス型の宣言とメソッドは `plugins/querygen/code_generator.go` の `genCode` が書きます（型の宣言は `writeTypeDecl`、`UnmarshalJSONFrom` は `writeUnmarshalMethod`、`MarshalJSONTo` は `writeMarshalMethod`、getter は `writeGetter`）。テンプレートは 2 つとも短く、分岐の多いレスポンス型は Go のコードで組み立てます
3. **出力の元になるデータを読む**（`codegen`）: 手順 2 のコードが読むのは、`codegen.Operation`（`operation.go`）と `codegen.ResponseType`・`codegen.Field`（`gotype.go`）です。`GoTypeGenerator.CreateResponseTypes` がクエリの選択をたどり、`newField` が選択の種類（`Scalar`・`Object`・`FragmentSpread`・`InlineFragment`）と Go の型を決めます。型名とフィールドの Go 型の決め方を知りたいときは、ここを読みます
4. **全体の流れを読む**（`run.go`・`plugins/plugins.go`）: `run.go` の `generateOutputs` が、上の「アーキテクチャと処理フロー」の 3〜8 を順に呼びます。`plugins.GenerateCode` は、modelgen → codegen → querygen → clientgen の順に呼びます
5. **生成したコードが呼ぶランタイムを読む**（`client`）: `client/operation.go` の `Post`・`Get` から、リクエストの組み立て（`request.go`・`multipart_request.go`）とレスポンスの解析（`response.go`）へ進みます。Subscription は `subscription.go`、フラグメントを含む型の `MarshalJSONTo` が呼ぶ `MergeJSONObject` は `merge.go` にあります。使い方は `client/example_test.go` と `client/example_option_test.go` の Example にまとめてあり、`go test` が出力を確かめます

生成するコードを変えるときに見る場所は次のとおりです。

| 変えたいもの | 見る場所 |
|---|---|
| Vars 構造体・Operation 値の形 | `plugins/clientgen/template.tmpl` |
| レスポンス型の宣言・デコード・エンコード・getter | `plugins/querygen/code_generator.go` |
| レスポンス型の型名、フィールドの Go 型、束縛した型の使い方 | `codegen/gotype.go` |
| オペレーションの変数の型、サーバーへ送る Document | `codegen/operation.go` |
| 生成するファイルの import・整形・書き出し | `internal/gosrc` |
| 設定のキーとバリデーション | `config` |
| リクエストの形式とレスポンスの解析 | `client` |

各パッケージのテストは、ケース名に期待する振る舞いを日本語で書いたテーブル駆動テストです。関数の仕様を知りたいときは、同じパッケージの `*_test.go` のケース名を先に読むと早く分かります。

## 開発

```shell
make build # go build ./...
make test  # go test ./...
make lint  # golangci-lint run
make fmt   # golangci-lint fmt
make bench # gqlgenc コマンド全体の所要時間を測る
```

### パフォーマンスの計測

自分のプロジェクトで gqlgenc の遅さを調べるときは、計測のフラグを付けて実行します。どのフラグも生成の結果は変えません。

```shell
gqlgenc -timing                    # 段階ごとの所要時間を標準エラーへ書く
gqlgenc -cpuprofile cpu.out        # CPU プロファイル (go tool pprof -http=: cpu.out)
gqlgenc -memprofile mem.out        # メモリの割り当てのプロファイル (go tool pprof -sample_index=alloc_space mem.out)
gqlgenc -trace trace.out           # 実行トレース (go tool trace trace.out。段階は User-defined regions に出る)
```

`-timing` の表は、段階ごとに開始時刻・所要時間・全体に占める割合を出します。入れ子の段階（`bindTypes/gqlgen.Init` など）は字下げして並べます。`go list` を待つ時間は CPU プロファイルに出ないため、CPU プロファイルの合計より `-timing` の所要時間が長い段階は、サブプロセスか別の goroutine を待っています。

gqlgenc 自体の変更で速さがどう変わるかは、`run_bench_test.go` の `BenchmarkRun` で比べます。合成のスキーマとクエリを `testdata/bench/<規模>/`（git の管理外）に書いて生成を実行し、段階ごとの所要時間を `<段階>-ms/op` の指標として出します。

| 規模 | オブジェクト型 | クエリ | 備考 |
|---|---:|---:|---|
| `small` | 100 | 20 | |
| `medium` | 1,000 | 200 | |
| `large` | 3,000 | 1,000 | |
| `large-all-models` | 3,000 | 1,000 | `generate.model.onlyUsed: false` |

```shell
go test -run '^$' -bench 'BenchmarkRun/medium' -benchtime 3x .
go test -run '^$' -bench 'BenchmarkRun/large$' -benchtime 1x -cpuprofile cpu.out -memprofile mem.out -trace trace.out .
```

所要時間は、同じマシンで動く他のプロセスの影響を受けます。変更の前後を比べるときは、同じ条件で数回流し、`benchstat` で比べてください。

## genqlient との比較

[Khan/genqlient](https://github.com/Khan/genqlient) は gqlgenc と同じく Query First を採用した型安全な Go GraphQL クライアントジェネレータです。クエリをスキーマに対して検証して型付きのレスポンス型を生成する点、GraphQL エラーと HTTP エラーを `errors.As` で判別できる点、GraphQL エラー時にも部分データを返す点など、基本的な設計は共通しています。

主な違いは次のとおりです。

| 観点 | gqlgenc（このブランチ） | genqlient |
|---|---|---|
| 基盤 | [gqlgen](https://github.com/99designs/gqlgen) ベース。modelgen・`graphql.Omittable`・Federation 対応をそのまま利用できる | 独自実装（gqlgen 非依存） |
| スキーマの取得 | ローカル SDL またはイントロスペクション（`schema.endpoint`） | ローカル SDL のみ（イントロスペクションによる取得は[未対応](https://github.com/Khan/genqlient/issues/4)） |
| JSON 処理 | `encoding/json/v2`（Go 1.27 以上） | `encoding/json`（v1） |
| 実行 API | 型付き variables 構造体と `client.Operation[Kind, Vars, Res]` 値を生成し、ジェネリックな `Post` / `Get` / `Subscribe` メソッドで実行する。全オペレーション横断のミドルウェアを `client.Operation` を受けるジェネリック関数として書ける | オペレーションごとに Go 関数（例: `GetUser(ctx, client, ...) (*getUserResponse, error)`）を生成し、variables は関数引数として渡す |
| interface / union | Go interface を生成しない。インラインフラグメントを型条件名のポインタフィールド（`親型名_型条件` の名前付き型）として生成し、レスポンスの `__typename` でデコードする（`__typename` はクエリに無くても自動注入する） | GraphQL interface に対応する Go interface と具象型ごとの実装を生成し、共有フィールドには getter でアクセスする |
| フラグメント | 常に公開の独立型として生成し、名前付きフィールド（`json:"-"`）として保持する（埋め込みによる曖昧昇格を避けるため。`t.<フラグメント名>.<フィールド>` でアクセス） | フラグメントごとに型を生成して埋め込む。`flatten` ディレクティブで中間型を省略できる |
| null / undefined の区別 | gqlgen の `graphql.Omittable[T]` と json/v2 の `omitzero` | `optional: value / pointer / generic` 設定と `@genqlient(pointer: true, omitempty: true)` ディレクティブ |
| 生成のカスタマイズ | 設定より規約。オプションは最小限で、型のバインドは `bind`（type / package）/ `@goField` を利用する | `@genqlient` コメントディレクティブ（`pointer` / `alias` / `typename` / `flatten` / `struct` / `bind` / `for` など）と YAML オプション（`casing` / `context_type` / `client_getter` など）で細かく制御できる |
| カスタムスカラー | `bind.type` バインド | `bindings` / `package_bindings` |
| ファイルアップロード | `graphql.Upload` を含む variables を自動で multipart リクエストにする（[graphql-multipart-request-spec](https://github.com/jaydenseric/graphql-multipart-request-spec)） | 非対応 |
| 操作種別の型安全 | オペレーションの種別（query / mutation / subscription）を `client.Operation` の `Kind` 型パラメータに埋め込み、`Get` は query のみ・`Post` は query / mutation・`Subscribe` は subscription のみをコンパイル時に強制する（GET で mutation を実行できないという GraphQL 仕様違反を型で防ぐ） | 操作種別による実行メソッドの区別はない。GET は `NewClientUsingGet` でクライアント単位に適用し、種別のコンパイル時チェックはない |
| subscription | WebSocket（`graphql-transport-ws`）で対応。`Subscribe` メソッドが `iter.Seq2[*Res, error]` を返す | WebSocket（`graphql-transport-ws` ほか）で対応 |
| HTTP | POST（`Post`）と GET（`Get`、query のみ）。`Accept` ヘッダーで `application/graphql-response+json` をネゴシエーションし、gzip レスポンスを透過的に展開する | POST と GET（`NewClientUsingGet`）。`application/json` のみ |

### gqlgenc の強み

- **gqlgen サーバーとの統合**: サーバーを gqlgen で実装しているなら、モデル・スキーマ・`graphql.Omittable`・カスタムスカラーのバインドをサーバーとクライアントで共有できる。型を二重に定義する必要がなく、`autobind` でサーバー側の Go 型をそのまま使える
- **スキーマ取得の柔軟性**: ローカル SDL に加えてイントロスペクションでのスキーマ取得に対応する（genqlient はローカル SDL のみ）
- **ファイルアップロード**: `graphql.Upload` を含む variables を自動で multipart 化する。ネストした input やリスト内の Upload も検出する（genqlient は非対応）
- **操作種別の型安全**: `Get` / `Post` / `Subscribe` と操作種別の不一致をコンパイル時に検出する
- **性能**: json/v2 のストリーミングデコードで、レスポンスを中間バッファや汎用リフレクションデコーダなしに型へ展開する

### gqlgenc の弱み

- **最先端の Go 機能への依存**: Go 1.27（json/v2・generic methods）を前提とする。安定版の Go で動かす必要があるプロダクション環境では採用ハードルが高い。genqlient は安定版の Go と `encoding/json`（v1）で動く
- **成熟度**: gqlgenc のこのブランチは pre-release（`v1.0.0-alpha1`）。genqlient は広く使われ安定している
- **生成コードの制御の細かさ**: gqlgenc は「設定より規約」で、生成コードの形を細かく制御する手段は `bind`（type / package）/ `@goField` に限られる。genqlient は `@genqlient` ディレクティブ（`pointer` / `alias` / `flatten` / `struct` / `bind` / `for` / `typename`）でフィールド単位に nullability や中間型の省略などを制御できる
- **gqlgen への依存**: サーバーが gqlgen でない（別言語・別フレームワークの）プロジェクトでは、gqlgen の設定形式・概念を理解する必要があり、依存が純粋なオーバーヘッドになる。genqlient は gqlgen 非依存で単体完結する
- **interface の扱い**: genqlient は GraphQL interface に対応する Go interface と getter を生成し、共通フィールドを型スイッチなしで汎用的に読める。gqlgenc のレスポンス型はラッパー構造体方式で、ケースによっては `__typename` による分岐が必要

### 選択の指針

- **gqlgenc が向くケース**: サーバーを gqlgen で実装していて型定義を共有したい / 最新の Go を使える / イントロスペクションやファイルアップロードが必要
- **genqlient が向くケース**: 安定版の Go で動かす必要がある / サーバーが gqlgen ではない / 生成コードをディレクティブで細かく制御したい / 実績のある安定したツールを使いたい

### genqlient の設定・ディレクティブとの対応

genqlient の設定オプションや `@genqlient` ディレクティブを、gqlgenc でどう実現するかの対応表です。gqlgenc は「設定より規約」のため、genqlient のクエリ単位の細かい制御には同等の手段がないものもあります。

#### 全体設定（genqlient.yaml ↔ .gqlgenc.yml）

| genqlient | 役割 | gqlgenc での実現 |
|---|---|---|
| `schema` | スキーマファイル | `schema.files`（ローカル SDL）/ `schema.endpoint`（イントロスペクション） |
| `operations` | クエリファイル | `query.files` |
| `generated` / `package` | 生成先・パッケージ名 | `generate.query.file` + `generate.client.file`（レスポンス型とクライアントで分割）。package はファイルのディレクトリ名から導出 |
| `bindings`（型→Go 型） | スカラー/型を Go 型にバインド | `bind.type.named`（`型名: { model: ... }`） |
| `package_bindings` | パッケージ内の同名型を一括バインド | クエリのフラグメントは `bind.fragment.packages`、サーバーモデルは `bind.type.packages`（いずれもパッケージのリスト） |
| `bindings.marshaler` / `unmarshaler` | スカラーの変換関数を指定 | バインド先の Go 型に `MarshalJSON` / `UnmarshalJSON` を実装する |
| `optional: pointer` | nullable を `*T` にする | レスポンスの nullable フィールドは既定で `*T`（設定不要） |
| `optional: generic` | undefined / null / 値 の区別 | input は `graphql.Omittable[T]`（gqlgenc が内部で常に有効化） |
| `optional: value`（既定） | nullable をゼロ値で扱う | 非対応（gqlgenc は nullable を `*T` にする） |
| `use_struct_references` | ネスト構造体をポインタに | 非対応（gqlgenc は内部で `struct_fields_always_pointers` を `false` に固定） |
| `casing`（enum 値の命名） | enum 値の Go 名の大小変換 | gqlgen modelgen が処理（個別設定なし） |
| `context_type` | `ctx` 引数の型を差し替え | 非対応（`context.Context` 固定） |
| `client_getter` | クライアント取得関数を差し込む | 非対応（`Post` / `Get` / `Subscribe` にクライアントを明示的に渡す設計） |

#### フィールド単位の制御（@genqlient ディレクティブ ↔ gqlgenc）

| genqlient ディレクティブ | 役割 | gqlgenc での実現 |
|---|---|---|
| `pointer: true` | フィールドを `*T`（nullable）に | スキーマ側 `@goField(omittable: true)` / `bind.type` の型指定。クエリ単位の指定は不可（スキーマ駆動） |
| `omitempty: true` | json タグに omitempty | json/v2 の `omitzero`（gqlgenc が model の nullable フィールドに常に付与） |
| `bind: "..."` | フィールド/フラグメントを特定 Go 型にバインド | スキーマ側は `@goField(type: "...")`、クエリ側はフラグメント定義/フィールドに `@goFragment(type: "...")` |
| `alias: ...` | レスポンス型のフィールド名変更 | クエリで GraphQL の alias を使う（`foo: bar`） |
| `flatten` | フラグメントの中間型を省略して埋め込み | フラグメントスプレッドは名前付きフィールドとして生成（`t.<フラグメント名>.<フィールド>` でアクセス）|
| `struct: true` | 名前付き型でなく無名構造体を生成 | 非対応（生成方式は規約で固定） |
| `typename: "..."` | 生成型の Go 名を指定 | 非対応（レスポンス型は常に公開で自動命名。型名を自分で決めたい部分は Fragment として定義する） |
| `for: "Type.field"` | 型・フィールドを名指しで指定 | 非対応。スキーマの `@goField` で対象を指定する |

設計思想の違いがそのまま出ており、genqlient はクエリコメントの `@genqlient` ディレクティブでフィールド単位に生成コードの形を制御できるのに対し、gqlgenc はスキーマの `@goField` ディレクティブと `bind`（type / package）設定でスキーマ駆動に制御します。スカラー/型バインドと null/undefined の区別はほぼ1:1で対応しますが、`struct` / `typename` / `for` のようなクエリ単位の細かい制御には対応しません。

### 生成コードの比較

同じクエリ `query GetUser($id: ID!) { user(id: $id) { name email } }` に対する、両者の生成コードの違いです。

genqlient はオペレーションごとにトップレベル関数を生成し、variables を関数引数で受け取ります。

```go
// 内部用の variables 構造体（非公開）
type __GetUserInput struct {
	Id string `json:"id"`
}

// レスポンス型: パスを連結した命名（GetUser + User）
type GetUserUser struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (v *GetUserUser) GetName() string  { return v.Name }
func (v *GetUserUser) GetEmail() string { return v.Email }

type GetUserResponse struct {
	User GetUserUser `json:"user"`
}

func (v *GetUserResponse) GetUser() GetUserUser { return v.User }

// オペレーションごとのトップレベル関数。クエリ文字列は関数内に埋め込み
func GetUser(ctx context.Context, client graphql.Client, id string) (*GetUserResponse, error) {
	req := &graphql.Request{
		OpName:    "GetUser",
		Query:     `query GetUser ($id: ID!) { user(id: $id) { name email } }`,
		Variables: &__GetUserInput{Id: id},
	}
	var data GetUserResponse
	resp := &graphql.Response{Data: &data}
	err := client.MakeRequest(ctx, req, resp)

	return &data, err
}
```

gqlgenc は公開の `Vars` 構造体と `Operation` 値を生成し、共通のジェネリックメソッドで実行します。

```go
// client_gen.go: 公開の Vars 構造体 + Operation 値（種別マーカー付き）
type GetUserVars struct {
	ID string `json:"id"`
}

var GetUserOp = client.Operation[client.Query, GetUserVars, domain.GetUser]{
	Name:     "GetUser",
	Document: domain.GetUserDocument,
}
```

```go
// query_gen.go: クエリ文字列は定数、レスポンス型はアンダースコア区切りの命名
const GetUserDocument = `query GetUser($id: ID!) { user(id: $id) { name email } }`

type GetUser_User struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// getter は nil セーフ
func (t *GetUser_User) GetName() string {
	if t == nil {
		t = &GetUser_User{}
	}
	return t.Name
}

type GetUser struct {
	User *GetUser_User `json:"user"`
}
```

```go
// 実行: Operation 値とジェネリックメソッド。variables は型付き構造体を直接渡す
res, err := c.Post(ctx, query.GetUserOp, query.GetUserVars{ID: "1"})
```

主な構造的な違いは次のとおりです。

| 観点 | genqlient | gqlgenc |
|---|---|---|
| エントリポイント | オペレーションごとのトップレベル関数 `GetUser(ctx, client, id)` | `<オペレーション名>Op` 値 + 共通のジェネリックメソッド `Post` / `Get` / `Subscribe` |
| variables | 非公開 `__GetUserInput` + 関数引数で渡す | 公開 `<オペレーション名>Vars` 構造体を直接渡す |
| クエリ文字列 | 関数内に埋め込み | `<オペレーション名>Document` 定数 |
| レスポンス型の命名 | パス連結（`GetUserUser`）。常に公開 | アンダースコア区切り（`GetUser_User`）。常に公開 |
| getter | プレーン（`return v.X`）。常に生成 | nil セーフ（`if t == nil { … }`）。`generate.query.getters: true` のときのみ生成（デフォルトは生成せず直接フィールドアクセス） |
| デコード | `encoding/json`（v1）+ リフレクション | json/v2。フラグメント型は生成された `UnmarshalJSONFrom`、それ以外は既定デコード |
| クライアント | `graphql.Client` インターフェース（`MakeRequest`）。モックしやすい | 具象 `*client.Client` をジェネリックメソッドに渡す（Transport 差し替えでテスト） |
| 操作種別 | 関数名と返り値で表現（型制約なし） | `Operation` の `Kind` 型パラメータでコンパイル時に制約 |

genqlient は「呼べばよい関数」が並ぶため発見しやすく、`graphql.Client` インターフェースで素直にモックできます。gqlgenc は `Operation` 値とジェネリックメソッドにより、操作種別の型安全・全オペレーション横断のミドルウェア・json/v2 による高速なデコードに寄せた設計です。getter は既定で生成せず、必要な場合だけ `generate.query.getters: true` で nil セーフな getter を生成します（gqlgenc は getter を interface 満足には使わないため、既定ではフィールド直接アクセスで十分）。
