# Changelog

## v1.0.0-alpha1

v0.x からの全面的な書き直しです。変更の全体像は [gqlgo/gqlgenc#281](https://github.com/gqlgo/gqlgenc/pull/281) を参照してください。

v0 からの移行手順は [MIGRATION.md](./MIGRATION.md) を参照してください。

### 動作要件

- Go 1.27 以上が必要です（`encoding/json/v2` と generic methods は Go 1.27 で正式化）。Go 1.27 正式リリースまでは go.mod の `toolchain go1.27rc1` 指定により、Go 1.21 以降の `go` コマンドでツールチェーンが自動解決されます
- モジュールパスを `github.com/Yamashou/gqlgenc` から `github.com/Yamashou/gqlgenc/v3` に変更しました

### 破壊的変更

#### JSON 処理を encoding/json/v2 に全面移行

- JSON のエンコード・デコードを `encoding/json/v2` / `encoding/json/jsontext` に全面移行しました
- 独自のランタイムデコーダだった `graphqljson` パッケージを廃止しました。レスポンスのデコードは querygen が生成する型ごとの `UnmarshalJSONFrom` が担います（「新機能」参照）
- v0 のクライアントが持っていた独自の JSON エンコード処理（`MarshalJSON`）を廃止し、リクエストボディは `json.MarshalWrite` で直接エンコードします。`graphql.Omittable` のエンコードは gqlgen 本体の対応（[99designs/gqlgen#3659](https://github.com/99designs/gqlgen/pull/3659)、[#3660](https://github.com/99designs/gqlgen/pull/3660)、[#3663](https://github.com/99designs/gqlgen/pull/3663)、[#3675](https://github.com/99designs/gqlgen/pull/3675)）と json/v2 の `omitzero` を利用します
- json/v2 のデフォルト挙動の変更により、リクエストの variables などのエンコードで nil スライスは `null` ではなく `[]`、nil マップは `{}` として送信されます（v1 json を使う v0 は `null` を送信していました）。GraphQL では `null` と空リスト `[]` をサーバーが区別し得るため注意してください。`null` を送りたい場合はポインタ型（nil の `*[]T`）を使うか、独自構造体ではフィールドに `format:emitnull` タグを指定してください

#### 設定ファイルを gqlgenc 専用の形式に刷新

- gqlgenc が独自の設定スキーマを持ち、クライアント生成に必要な項目だけを公開します。gqlgen の生 config は露出させず、json/v2 タグ・`graphql.Omittable`・`omitzero` など v3 が常に必要とする gqlgen 設定は内部で固定します（`nullable_input_omittable` / `enable_model_json_omitzero_tag` / `struct_fields_always_pointers` などのトグルは廃止）
- トップレベルは `schema`（ソース＋スキーマ設定）/ `query`（クエリソース）/ `bind`（GraphQL → Go 型の解決）/ `generate`（出力ファイル）の4セクションです
- スキーマは `schema.files`（ローカル）か `schema.endpoint`（introspection で取得。URL とヘッダーを指定）のどちらか一方を指定します（同時指定・両方未指定はエラー）
- 生成先は `generate.query.file`（レスポンス型）/ `generate.client.file`（variables・Operation 値）/ `generate.model.file`（input・enum モデル、省略可）で、各ファイルの package はディレクトリ名から導出します
- 既存 Go 型へのバインドは `bind.type.packages`（スキーマ型名）と `bind.fragment.packages`（フラグメント名）に分けます。個別バインドは `bind.type.named`、Federation は `schema.federation.version` です
- `bind.type.named` の型ごとに書けるキーは `model`（束縛先の Go 型 1 つ）だけです。gqlgen の `models` が持つ他のキー（`forceGenerate`・`fields`・`enum_values`・`extraFields`・`embedExtraFields`）と、`model` のリスト形式はエラーになります。`model` の無い型もエラーになります
- nil 安全な Getter の生成は `generate.query.getters: true` で切り替えます。レスポンス型は常に公開型として生成します（旧 `export_query_type` トグルは廃止）
- 設定ファイルに未知のフィールドがあるとエラーになります
- `bind.type.packages`・`bind.fragment.packages` に存在しないパッケージ（どのモジュールにも属さないパッケージ）があるとエラーになります。これまではどの型も束縛しないまま生成が成功していました。gqlgen の `autobind` と同じ扱いです
- v0 の `generate` 配下のオプションはセクション再編に伴いすべて廃止しました。`prefix` / `suffix` / `unamedPattern`（生成型名の命名カスタマイズ）、`client` / `clientInterfaceName`（クライアント生成のトグルと interface 名）、`clientV2`、`enableClientJsonOmitemptyTag` / `enableClientJsonOmitzeroTag`（JSON タグのトグル。v1 は `omitzero` 固定）、`onlyUsedModels`（v1 では `generate.model.onlyUsed` としてデフォルト有効。「モデル生成を Input 型と Enum 型に限定」参照）が対象です

```yaml
schema:
  files:
    - ./schema/*.graphql
query:
  files:
    - ./query/*.graphql
generate:
  model:
    file: ./domain/model_gen.go
  query:
    file: ./domain/query_gen.go
  client:
    file: ./query/client_gen.go
```

#### コード生成を querygen と clientgen に分割

- querygen: オペレーションごとのレスポンス型、`UnmarshalJSONFrom`（フラグメントを含む型のみ）、クエリドキュメント定数（`<オペレーション名>Document`）を生成します。nil 安全な Getter は `generate.query.getters: true` のときのみ生成します
- clientgen: 型付き variables 構造体（`<オペレーション名>Vars`）と `client.Operation` 値（`<オペレーション名>Op`）を生成します
- v0 の clientgen が生成していた、オペレーションごとのメソッド（例 `func (c *Client) GetUser(ctx, ...)`）を持つ `Client` 構造体と、`clientInterfaceName` で生成する interface は廃止しました。v1 は `client.Operation` 値を生成し、ランタイムのジェネリックメソッド `Post` / `Get` / `Subscribe` に渡して実行します（「型付きオペレーションと Client.Post」参照）
- `generate.client.file` を使う場合は `generate.query.file` の指定が必須です。出力先は別パッケージにできます（例: レスポンス型は domain パッケージ、クライアントは query パッケージ）。`client.Operation` 値が参照するレスポンス型パッケージの import を明示的に予約するため、variables がそのパッケージの型を参照しないオペレーション（変数が組込スカラーのみ等）でも import 欠落でコンパイルできなくなる問題はありません。同じディレクトリ（同一パッケージ）への出力にも対応しており、その場合はレスポンス型・Document 定数をパッケージ名で修飾せず、query パッケージの import も予約しません
- 旧 `clientgenv2` / `generator` / `parsequery` / `querydocument` パッケージは `plugins`（modelgen / querygen / clientgen）/ `codegen` / `queryparser` に再編しました
- 生成後のファイルには goimports を適用します

#### ランタイムを client パッケージに刷新（clientv2 廃止）

- `NewClient(client HttpClient, baseURL string, options *Options, interceptors ...RequestInterceptor)` は `NewClient(endpoint string, options ...Option)` になりました
- `RequestInterceptor` と `NewClientWithUnsafeRequestInterceptor` を廃止しました。gqlgenc は `http.Client` の設定責務を持たず、HTTP のカスタマイズ（ヘッダー付与・認証・ロギング・テスト用 transport など）はすべてユーザに委ねます。`WithRoundTripper` / `WithHTTPClient` / `WithHTTPHeader` などのヘルパーは一切提供しません。`Option` は `func(*http.Client) *http.Client` 型なので、使用する `http.Client` を自由に組み立てて返せます（transport を包む Option は自前で書く。RoundTripper はリクエストごとに呼ばれるため動的トークンにも対応でき、`Post` / `Get` / `Subscribe` に渡せばその呼び出しだけに適用されます）。v0 の Interceptor からの移行例と各引数の対応関係は [README.ja.md](./README.ja.md) の「HTTP のカスタマイズ（ヘッダー・認証）」を参照してください
- subscription は query / mutation とは別の `SubscriptionClient`（`NewSubscriptionClient`）に分離しました。`Subscribe` はこの型のメソッドで、`Client` には含まれません。WebSocket URL（`ws://` / `wss://`）を `NewSubscriptionClient` に直接渡します。これに伴い `WithWebSocketEndpoint` と http(s)→ws(s) の変換は廃止しました
- `Options` 構造体（`ParseDataAlongWithErrors` など）を廃止しました
- v0 の `GqlErrorList` 型と `HttpClient` interface を廃止しました。GraphQL エラーは gqlgen の `gqlerror.List` として `ErrorResponse.GqlErrors` に入り、`errors.As` で取り出せます
- レスポンスボディは `data` と `errors` を1パスで読み取ります。HTTP エラーと GraphQL エラーは `NetworkError` / `GqlErrors` を持つエラーとして返ります。gzip 圧縮されたレスポンスにも対応しています
- `data` が応答型と一致しなくても、同梱された GraphQL エラー（`errors`）をデコードエラーで握り潰さず優先して返します
- HTTP ステータスが異常（非2xx）のとき、`HTTPError.Message` にはレスポンスボディの先頭 1 KiB のみを埋め込み、全文は新設の `HTTPError.Body` フィールドに保持します（巨大・機微なエラーページでエラー文字列やログが汚れるのを防ぐため）
- `graphql.Upload` を variables に含むオペレーションは、`Post` が自動で multipart リクエスト（graphql-multipart-request-spec）を構築します。Upload はエンコード中に検出されるため、v0 と異なりネストした input オブジェクトやリスト内の Upload にも対応します。リクエストボディのエンコード中に Upload を検出するため、配列要素や入れ子 input の中の Upload も認識します（[gqlgo/gqlgenc#292](https://github.com/gqlgo/gqlgenc/issues/292)）

#### 生成される Go 型の構造変更

GraphQL クエリと Go 型の対応に一貫性を持たせるため、生成規則を次のように変更しました。

1. フラグメント（FragmentSpread）は常に独立した型として生成して利用します
2. フラグメントは名前付きフィールドとして配置します（埋め込まない）。アクセスは `t.<フラグメント名>.<フィールド>`
3. フラグメントは公開型として生成します
4. フラグメントは常に non-optional（非ポインタ）です
5. インラインフラグメントも独立した名前付き型として生成します。型名は `親型名_型条件`（例: `UserOperation_User_User`）です
6. インラインフラグメントの型は公開型です。名前付き型のため、利用側は json タグを書かずに値を構築できます（匿名構造体では Go の型同一性ルールによりタグまで一致するリテラルが必要でした）
7. インラインフラグメントは型条件名のフィールドを持つポインタになり、レスポンスの `__typename` が型条件に一致した場合のみ値が入ります（一致しない場合は nil）。判別に `__typename` を使うため、クエリで `__typename` を選択してください
8. クエリのレスポンス型は公開型として生成します（型名はアンダースコア区切り、例: `GetUser_User`）
9. フィールドが optional（ポインタ）かどうかは GraphQL スキーマの NonNull 定義に従います。オブジェクト型のリスト要素は常にポインタです
10. `@skip(if:)` / `@include(if:)` の付いたフィールドは、スキーマが非 null でもポインタ（nullable）で生成します。条件によりレスポンスから欠落し得るため、欠落を `nil` で表現できるようにするためで、`@skip` / `@include` はサーバーへ送るクエリに保持されます

これに伴い、生成コードも次のように変わりました。

- 構造体タグから `graphql` タグを削除し、`json` タグのみを生成します
- `json` タグに `omitempty` を付与しません（`EnableModelJsonOmitemptyTag` を無効化）。json/v2 では undefined の省略は `omitzero` が担うため `omitempty` は不要で、入力型・モデルおよび OperationVars の nullable フィールドはいずれも `omitzero` のみで揃えています。クエリレスポンス型には `omitzero` も付与しません（フラグメントを含む型の再マーシャルは、生成される `MarshalJSONTo` がゼロ値省略込みで行います。「フラグメントを含む型の MarshalJSONTo 生成」参照）
- フラグメント（名前付きフィールド）とインラインフラグメントのフィールドには `json:"-"` を付与し、生成される `UnmarshalJSONFrom` が同じ JSON データからデコードします
- フラグメントは埋め込みではなく名前付きフィールドとして生成します。埋め込むと Go のフィールド昇格で複数フラグメントの同名フィールドが曖昧になり（`t.X` が ambiguous selector のコンパイルエラーになる）、利用者が読めなくなるためです。アクセスは常に `t.<フラグメント名>.<フィールド>` です
- レスポンス型の nil セーフ getter は既定で生成しなくなりました。getter は interface 満足には使われず、正常系ではフィールド直接アクセスと等価なため、生成量削減を優先して既定 false にしています。従来どおり getter が必要な場合は `generate.query.getters: true` を指定してください

```graphql
query UserOperation {
  user {
    ... on User {
      ...UserFragment1
    }
    ...UserFragment1
  }
}

fragment UserFragment1 on User {
  name
}
```

v1.0.0-alpha1 の生成コード:

```go
type UserOperation struct {
	User UserOperation_User `json:"user"`
}

type UserOperation_User struct {
	User          *UserOperation_User_User `json:"-"`
	UserFragment1 UserFragment1            `json:"-"`
}

type UserOperation_User_User struct {
	UserFragment1 UserFragment1 `json:"-"`
}

type UserFragment1 struct {
	Name string `json:"name"`
}
```

v0.32.0 の生成コード:

```go
type UserOperation struct {
	User UserOperation_User `json:"user" graphql:"user"`
}

type UserOperation_User struct {
	User UserOperation_User_User `graphql:"... on User"`
	Name string                  `json:"name" graphql:"name"`
}

type UserOperation_User_User struct {
	Name string `json:"name" graphql:"name"`
}
```

#### モデル生成を Input 型と Enum 型に限定

- `generate.model.file` を指定した場合、modelgen は **クエリで使われている Input 型と Enum 型だけ** を生成します。Object / Interface / Union 型は生成しません。クライアントはレスポンスを querygen が生成する専用型へデコードし、再利用したい応答型は `@goFragment` / autobind で既存 Go 型にバインドするため、スキーマの Object 型モデルは不要です。使用判定は変数定義の Input 型（ネストした Input を再帰的に辿る）とセレクションセットの Enum 型から行います。v0 でオプトインだった `onlyUsedModels` 相当で、Enum 型のフィルタリングは [gqlgo/gqlgenc#309](https://github.com/gqlgo/gqlgenc/pull/309) 相当の変更を含みます。使用フィルタは `generate.model.onlyUsed`（デフォルト `true`）で無効化でき、`false` を指定するとスキーマの全 Input / Enum 型を生成します
- client と server で同じ model パッケージを共有する場合は、`generate.model.file` を指定せず modelgen を動かさないでください（model_gen.go は server 側の gqlgen が生成し、gqlgenc は autobind で参照します）。共有しない場合は `generate.model.file` を指定して Input / Enum を生成します

#### CLI の簡素化

- urfave/cli への依存を削除しました。`generate` / `version` サブコマンドと `--configdir` フラグを廃止し、`gqlgenc` は設定ファイル（`.gqlgenc.yml`）のあるディレクトリで実行するか、設定ファイルのパスを引数で指定します（フラグは `-version` のみ）
- `gqlgenc -h`（usage）でツールの概要・実行方法・フラグを表示します

### 新機能

#### application/graphql-response+json への対応

- リクエストの `Accept` ヘッダーで `application/graphql-response+json;charset=utf-8` と `application/json;charset=utf-8` を送信し、GraphQL over HTTP 仕様のレスポンス形式に対応しました
- 従来の `application/json` 形式では、非 2xx のボディが GraphQL レスポンスである保証がないため、サーバーはバリデーションエラーなどでも常に 200 OK で返す必要がありました。`application/graphql-response+json` では、仕様準拠のサーバーがパース・バリデーションエラーに 400、認証エラーに 401 など適切な HTTP ステータスコードを返せます
- エラーが HTTP ステータスコードで表現されることで、ロードバランサーや APM など GraphQL を知らない中間レイヤからエラー率を観測でき、リトライやキャッシュ制御もステータスコードベースで正しく動作します（エラーレスポンスが CDN に成功としてキャッシュされる事故も防げます）
- 非 2xx かつ `Content-Type: application/graphql-response+json` のレスポンスは GraphQL サーバー自身が生成した正規のレスポンスであることが保証されるため、プロキシや LB が生成したエラーページと区別してボディを安全にパースできます。レスポンス解析はステータスコードに関係なくボディのパースを試みるため、仕様準拠サーバーが 400 + `errors` を返した場合は `ErrorResponse` に `NetworkError` と `GqlErrors` の両方が入り、`errors.As` でそれぞれ取り出せます
- `Accept` に両形式を並べることはコンテントネゴシエーションとして機能し、新仕様対応サーバーは `application/graphql-response+json` で、旧来のサーバーは従来どおり `application/json` + 常時 200 で応答します。クライアントの解析処理はどちらの形式でも同じため、サーバー側の対応状況に関係なく動作します

#### 型安全な UnmarshalJSONFrom の生成

- querygen はフラグメントを含む型にのみ `UnmarshalJSONFrom`（json/v2 の `UnmarshalerFrom`）を生成します。通常フィールドはメソッドを持たない別名型（`type plain T`）を経由して json/v2 のデフォルトデコードに任せ、フラグメントスプレッドとインラインフラグメント（`__typename` による型判別）だけを追加でデコードします。フラグメントを含まない型はメソッドを生成せず、デフォルトデコードで処理されます。リフレクションベースのランタイム汎用デコーダ（旧 graphqljson）は不要になりました
- インラインフラグメント（`... on Type`）を含む選択セットに `__typename` を自動注入します。interface / union のレスポンスは `__typename` で型判別してデコードするため、クエリで `__typename` を明示しなくても正しくデコードされます（注入はパース後・検証前に行い、利用者が手書きした場合と同一の結果になります）
- union / interface のレスポンスは、`__typename` が型条件に一致したインラインフラグメントの型にのみデコードされるようになりました。旧 graphqljson は型判別をせず、同名フィールドを持つすべてのインラインフラグメントへ同じ JSON データをデコードしていたため、`__typename` が一致しない型のフィールドにも値が入っていました
- json/v2 のデフォルトデコードへの移行により、旧 graphqljson が `scalar Map`（`map[string]any`）などの自由形式スカラーをデコードできなかった問題（[gqlgo/gqlgenc#76](https://github.com/gqlgo/gqlgenc/issues/76)）は解決済みです
- `foo_bar` と `fooBar` のように異なるフィールドが同じ Go フィールド名に変換される場合、壊れたコードを生成する代わりに、クエリでの alias 付与を促す明確なエラーを返します（[gqlgo/gqlgenc#108](https://github.com/gqlgo/gqlgenc/issues/108)）
- gqlgen の `@goModel` / `@goEnum` ディレクティブで int ベースの Go enum にバインドする場合（[gqlgo/gqlgenc#229](https://github.com/gqlgo/gqlgenc/issues/229)）、バインド先の型が `json.Marshaler` / `json.Unmarshaler` を実装していれば動作します。GraphQL enum のワイヤー表現は名前の文字列のため、名前と値のマッピングは型側の実装が必要です（実装例: testdata の `domain.Level`）

#### フラグメントを含む型の MarshalJSONTo 生成（JSON 永続化のラウンドトリップ）

- `UnmarshalJSONFrom` を生成する型（フラグメントを含む型）には、対称の `MarshalJSONTo`（json/v2 の `MarshalerTo`）も生成します。フラグメントのフィールドは `json:"-"` のためデフォルトマーシャルでは出力されませんが、`MarshalJSONTo` が通常フィールド・フラグメントスプレッド・値の入ったインラインフラグメントを1つの JSON オブジェクトへ平坦化して出力するため、レスポンス型を json/v2 で JSON 化して保存し、後で復元するラウンドトリップ（タスクキューのペイロード等への永続化）が成立します
- 重複するキーは GraphQL のセレクションマージに合わせて解決します（オブジェクトは再帰マージ、同じ長さの配列は要素ごとにマージ。ランタイムの `client.MergeJSONObject` を使用）
- 同じ値からは毎回同じ JSON を出力します。フラグメントをまとめたオブジェクトのメンバーは、キーの昇順に並びます
- ゼロ値のフィールドは出力から省略します。レスポンスに含まれなかったフィールド（union / interface メンバー向けフラグメントの非共有フィールド等）はデコード後ゼロ値になっており、そのまま再出力すると復元側の enum バリデーション等で失敗するためです。出力は「復元すると同じ Go 値になる JSON」であり、サーバーのレスポンスそのものの再現ではありません
- エンコード・デコードとも json/v2 のインターフェースのため、永続化の Marshal / Unmarshal には `encoding/json/v2` を使ってください（v1 の `encoding/json` は `MarshalJSONTo` / `UnmarshalJSONFrom` を呼びません）

#### 型付きオペレーションと Client.Post

- clientgen がオペレーションごとに型付き variables 構造体（`<オペレーション名>Vars`）と `client.Operation[Vars, Res]` 値（`<オペレーション名>Op`）を生成し、`Client.Post` メソッドで実行できます。メソッドの型パラメータには Go 1.27 の generic methods（[golang/go#77273](https://github.com/golang/go/issues/77273)）を使用しています。variables の変数名・型のミスをコンパイル時に検出でき、全オペレーション横断のミドルウェアを `client.Operation` を受けるジェネリック関数として書けます

#### Subscription サポート

- `NewSubscriptionClient(endpoint string, options ...Option)` で subscription 用のクライアントを生成し、`(*SubscriptionClient).Subscribe[Vars, Res]` で実行できます。endpoint には WebSocket URL（`ws://` / `wss://`）を直接渡します。[graphql-transport-ws](https://github.com/enisdenjo/graphql-ws) プロトコルで WebSocket 接続し、結果を Go 1.27 の `iter.Seq2[*Res, error]` として逐次返します（[gqlgo/gqlgenc#32](https://github.com/gqlgo/gqlgenc/issues/32)）
- `query` / `mutation` と同じ `client.Operation` 値を使えるため、clientgen 側に subscription 固有の生成は不要です

#### HTTP GET と操作種別の型制約

- `(*Client).Get[Vars, Res]` で query オペレーションを HTTP GET として実行できます。[GraphQL-over-HTTP 仕様](https://graphql.github.io/graphql-over-http/draft/)に従い variables を URL に JSON エンコードします。CDN やプロキシでのキャッシュに利用できます
- `client.Operation` に操作種別を表す `Kind` 型パラメータ（`client.Query` / `client.Mutation` / `client.Subscription`）を追加しました。clientgen が各オペレーションの種別を埋め込み、`Get` に mutation を渡す・`Post` に subscription を渡すといった誤用がコンパイルエラーになります（GET で mutation を実行できないという GraphQL 仕様の制約を型で表現します）

#### undefined / null の区別（Omittable / omitzero）

- gqlgen の model_gen が生成した `graphql.Omittable[T]` を含む Input 型をそのまま variables として送信でき、未設定（undefined: JSON に含めない）と明示的な null を区別できます（[gqlgo/gqlgenc#269](https://github.com/gqlgo/gqlgenc/issues/269)）
- フィールドごと・呼び出しごとに undefined / null / 値を使い分けられます。`graphql.Omittable[*string]{}`（省略 = JSON に含めない）、`graphql.OmittableOf[*string](nil)`（明示 null）、`graphql.OmittableOf(&v)`（値）。生成時に `omitzero` を固定する設定は不要で、`graphql.Omittable[T]` により実行時に制御します
- nullable なオペレーション変数（例 `$size: Int`）も clientgen が `graphql.Omittable[*T]` + `omitzero` で生成します。これにより変数を省略（undefined）でき、スキーマのデフォルト（`$x: Int = 5` やフィールド引数の `= ...`）が適用されます。input フィールドと同じ3状態（undefined / null / 値）を扱え、非 nullable（必須）変数は素の型のままです。既定値を持つ変数は、型が非 nullable でも省略できるため `graphql.Omittable[T]` + `omitzero` で生成します（例 `$first: Int! = 5` → `graphql.Omittable[int]`）。素の型で生成すると必ず値を送ることになり、変数の既定値を使えませんでした
- gqlgen サーバー側も受け取った入力の undefined / null を区別でき（[99designs/gqlgen#3660](https://github.com/99designs/gqlgen/pull/3660)）、Go 1.24 以降の `omitempty` + `IsZero` メソッドによりレスポンスで undefined を返せます（[99designs/gqlgen#3659](https://github.com/99designs/gqlgen/pull/3659)）

#### generate.query.getters オプション

- `generate.query.getters` オプションを追加しました。query_gen.go の全生成型（レスポンス型・生成フラグメント型）に nil セーフな getter を生成するかを選べます（デフォルト false）

#### @goField ディレクティブへの対応

- スキーマの `@goField(type: "...")` で指定したカスタム Go 型を、クエリレスポンス型のフィールドにも反映します

#### クエリでの @goFragment バインド

- クエリのフラグメント定義やフィールド選択に `@goFragment(type: "import/path.Type")` を付けると、レスポンス型を生成せず指定した既存 Go 型にバインドします。型を共有したり、生成型にできないメソッドを持たせたい場合に使えます。`@goFragment` は gqlgenc が注入するクライアント側のコード生成専用ディレクティブで、サーバーへ送るクエリからは自動的に除去されます
- `bind.fragment.packages` にパッケージを列挙すると、フラグメント名と同名の Go 型がそのパッケージにあれば、`@goFragment` を書かなくても自動でその既存型にバインドします（`bind.type.packages` のクエリ版）。マッチ対象はフラグメント名で、明示的な `@goFragment(type: ...)` が優先されます。サーバーモデル用の `bind.type.packages` とは独立した設定です

#### エラーハンドリング

- エラー型を `ErrorResponse` / `HTTPError` として公開し、`Unwrap` により `errors.As` で GraphQL エラー（`gqlerror.List`）や HTTP エラーを判別できます。GraphQL エラー時も `Client.Post` は部分データを返します。呼び出し単位の `Option` はそのリクエストにのみ適用され、クライアントを変異させません

#### モデル生成の省略（サーバーモデル共有）

- `generate.model.file` を省略するとモデル生成をスキップできます。サーバー側で gqlgen が生成したモデルを `bind.type.packages` で参照する構成に対応します。`generate.model.file` と `generate.query.file` は少なくとも一方の指定が必須です

#### 複数設定ファイルの一括処理

- `gqlgenc <設定ファイル>...` と引数で複数の設定ファイルを指定すると、1プロセスで順に処理します。gqlgen のパッケージ情報のロード（`go list` と型検査）を設定間で共有するため、設定ごとに `gqlgenc` を起動するより高速です
- 引数で設定ファイルを指定した場合、設定内の相対パスは各設定ファイルのあるディレクトリを基準に解決します
- 処理は指定した順に行われます。ある設定の生成物を別の設定が `bind.type.packages` で参照する場合は、生成する側を先に指定してください

### 解決済みの issue

v0.x（gqlgo/gqlgenc）で報告されていた以下の issue は v3 で解決しています。詳細は各セクションを参照してください。

- [gqlgo/gqlgenc#32](https://github.com/gqlgo/gqlgenc/issues/32) Subscription Support — `graphql-transport-ws` プロトコルによる WebSocket subscription を `(*Client).Subscribe` として実装しました
- [gqlgo/gqlgenc#46](https://github.com/gqlgo/gqlgenc/issues/46) Generate Getters on Interfaces — モデル側は gqlgen 本体が interface にフィールド getter を生成します。クエリレスポンス側は、インターフェースレベルで選択した共通フィールドをラッパー構造体のフィールドとして直接生成するため、型スイッチなしでアクセスできます
- [gqlgo/gqlgenc#76](https://github.com/gqlgo/gqlgenc/issues/76) `scalar Map`（`map[string]any`）をデコードできない — json/v2 のデフォルトデコードへの移行により解決しました（testdata の `Metadata.properties` に回帰テストあり）
- [gqlgo/gqlgenc#108](https://github.com/gqlgo/gqlgenc/issues/108) `foo_bar` と `fooBar` が同じ Go フィールド名になり重複エラー — 壊れたコードを生成する代わりに、クエリでの alias 付与を促す明確なエラーを返します
- [gqlgo/gqlgenc#229](https://github.com/gqlgo/gqlgenc/issues/229) gqlgen の enum バインド（`@goModel` / `@goEnum`）が動作しない — バインド先の型が `json.Marshaler` / `json.Unmarshaler` を実装していれば動作します（実装例: testdata の `domain.Level`）
- [gqlgo/gqlgenc#292](https://github.com/gqlgo/gqlgenc/issues/292) struct や配列の中にネストした `Upload` が認識されない — multipart リクエストの構築を json/v2 のエンコード中に `graphql.Upload` を収集する方式にしたため、配列要素や入れ子 input の中にある Upload も検出されます
- [gqlgo/gqlgenc#269](https://github.com/gqlgo/gqlgenc/issues/269) undefined と null の区別 — `graphql.Omittable` + `omitzero` への対応で解決しました
- [gqlgo/gqlgenc#282](https://github.com/gqlgo/gqlgenc/issues/282) 特定のクエリで発生する panic — 修正済みです。同じフィールドを複数回選択したとき（`detail { code } detail { note }`）は、後の選択だけが残って先の選択のサブフィールドが生成型から落ちていたため、GraphQL のフィールド収集と同じくサブセレクションを合わせた1つのフィールドにします。同じ型へのインラインフラグメントを複数回書いた場合も1つの枝にまとめ、型条件の無いインラインフラグメント（`... { id }`）は外側の型への型条件として扱います（従来はコンパイルできないコードを生成していました）
- [gqlgo/gqlgenc#322](https://github.com/gqlgo/gqlgenc/issues/322) 生成に失敗すると既存の生成ファイルが消える — 生成の前に前回の出力を `<ファイル名>.gqlgenc.bak` へ退避し、スキーマやクエリの誤りで失敗したときは元へ戻します。生成した内容が前回と同じ出力は書き換えず、更新時刻を保ちます。中断した実行が退避ファイルを残していた場合は、それを最後に成功した出力として扱います（[gqlgo/gqlgenc#375](https://github.com/gqlgo/gqlgenc/issues/375)）。複数の出力は、すべてを確かめてからまとめて確定します（[gqlgo/gqlgenc#376](https://github.com/gqlgo/gqlgenc/issues/376)）
- [gqlgo/gqlgenc#325](https://github.com/gqlgo/gqlgenc/issues/325) interface / union への型条件（`... on Node`）のインラインフラグメントに値が入らない — `__typename` は具体型の名前で返るため、型条件を満たす具体型（interface を実装する Object 型・union のメンバー）の `__typename` でデコードします。Go の名前へ変換すると綴りが変わる型（`HttpError` → `HTTPError`）も、GraphQL の型名で判別します
- [gqlgo/gqlgenc#326](https://github.com/gqlgo/gqlgenc/issues/326) 生成される構造体のタグが `"json:\"id\""` の形になる — raw 文字列（`` `json:"id"` ``）で出力します
- [gqlgo/gqlgenc#327](https://github.com/gqlgo/gqlgenc/issues/327) 使用フィルタがすべての型を除いたときに package 句だけの model ファイルが残る — 宣言の無い model ファイルは出力しません
- [gqlgo/gqlgenc#373](https://github.com/gqlgo/gqlgenc/issues/373) `"errors": null`・`"errors": []` を返すレスポンスがエラーになる — エラーを 1 件も含まない `errors` はエラーとして扱わず、`data` をデコードして成功にします（HTTP のエラーステータスと一緒に返ったときは、ネットワークエラーだけを返します）
- [gqlgo/gqlgenc#309](https://github.com/gqlgo/gqlgenc/pull/309) `onlyUsedModels` で enum がフィルタリングされない — 未使用モデルのフィルタリングを既定動作として取り込みました

### 内部改善

- コード生成の内部を「GraphQL オペレーション解析」と「Go 型の構築」（codegen パッケージ）に分離し、テンプレートの行数を大幅に削減しました
- 特定のクエリで発生していた複数の panic を修正しました（[gqlgo/gqlgenc#282](https://github.com/gqlgo/gqlgenc/issues/282)）
- `schema.endpoint`（introspection）で、型の list/non-null 入れ子が introspection クエリの `ofType` 深さ（7）を超える valid なスキーマに対し、panic でクラッシュせずエラーを返すようにしました（深くネストした型は `schema.files` のローカルスキーマを使う旨を案内）。なお仕様違反の introspection 応答（`__schema.types` に LIST/NON_NULL や未知 kind、参照型の欠落）は引き続き panic で検出します
- gqlgen で生成した実サーバーに対する統合テストを追加しました（フィールドの Name / Alias、Input の `graphql.Omittable`、union の `__typename` 判別、ネストしたフラグメント、フィールド引数のデフォルト値、`@skip` / `@include` の present / absent など）
- テストを testify からテーブル駆動テスト + go-cmp に移行しました
- ローカルスキーマの読み込みで gqlgen の `LoadSchema()` を経由せず `gqlparser` を直接呼ぶようにしました。gqlgen の `LoadSchema()` はパッケージキャッシュを無条件に作り直してプリロード用の `go list` を起動するため、複数設定ファイルの一括処理で設定ごとに無駄なサブプロセスが発生していました（`schema.endpoint` 経路と同じ扱いに統一）
- 生成ファイルが import するパッケージ（`encoding/json/jsontext` / `encoding/json/v2` / `client` パッケージ / `bind` で指定されたパッケージ）の名前解決を、生成前に1回の `go list` へまとめて先読みするようにしました。従来はテンプレート描画中に参照パッケージごとに `go list` サブプロセスが起動していました
- autobind（`bind.type.packages` / `bind.fragment.packages`）と codegen の型解決を、gqlgen の binder ではなく自前の軽量ローダ（`internal/typebind`）で行うようにしました。gqlgen の binder は束縛先パッケージをソースの構文解析・型検査込みでロードしますが、gqlgenc に必要なのは「import パス + 型名 → Go 型」の解決だけなので、コンパイル済みの export data から型情報のみを読みます。大規模なモデルパッケージを束縛する構成ほど効果が大きく、1000ファイル規模の束縛先での実測では生成時間が約28%短縮されました（束縛先が小さい場合は `go list` 1回分の固定費が上回ることがあります）。model 出力先パッケージを `bind.type.packages` にも指定する自己参照レイアウト（生成型を同パッケージの手書きコードが参照する構成）では、modelgen の書き込み後にこのローダのキャッシュを破棄し、codegen が生成後の状態で型解決できるようにしています
- 束縛先パッケージのロードと gqlgen の初期化（graphql / introspection パッケージのロード）を並行実行するようにしました。どちらも `go list` サブプロセスの待ちが支配的で互いに独立しているため、直列実行の合計時間が長い方の時間まで短縮されます（1000ファイル規模の束縛先での実測で生成時間が約20%短縮）
- 生成した query・client のファイルの整形を、`go/format.Source` の 1 回の構文解析と出力にまとめました。従来は同じソースを 3 回構文解析して 2 回出力していました。使っている import は字句解析で判定し、import 宣言は goimports と同じ並び（標準パッケージとそれ以外を空行で分け、import パスの順）で書きます。生成されるコードは変わりません
- gqlgen の modelgen に、Input 型・Enum 型・scalar だけを持つスキーマを渡すようにしました。gqlgen の modelgen は、生成しないオブジェクト型・interface・union についても model を組み立て、そのたびに束縛先パッケージの定義の索引を作り直していました
- 上の 2 つで、合成のスキーマ（オブジェクト型 3,000・クエリ 1,000）の生成時間が約 39%（3.3 秒 → 2.0 秒）、オブジェクト型 1,000・クエリ 200 で約 25% 短縮されました（`BenchmarkRun` の 3 回の中央値）
- 段階ごとの所要時間を出す `-timing` と、`-cpuprofile`・`-memprofile`・`-trace` のフラグ、gqlgenc コマンド全体のベンチマーク（`BenchmarkRun`、`make bench`）を追加しました
- エラーを `%w` でラップし、原因を辿れるようにしました
- golangci-lint v2（`.golangci.yml`）と GitHub Actions の CI を整備しました
- インラインフラグメントのデコードで `__typename` を再パースせず、デコード済みの `Typename` フィールドから型名を読むように簡素化しました（`__typename` の自動注入で必ずフィールドが存在することを利用）。型名抽出のための JSON 再パースが1回減ります
- クエリドキュメント定数（`<オペレーション名>Document`）をミニファイ（1行・最小空白）して生成するようにしました。リクエストごとに送信されるクエリ文字列のサイズを削減します。GraphQL は空白に意味がなく、文字列リテラルはエスケープされて正規化されるため、ミニファイしても意味は変わりません
- Subscription（WebSocket）のテストを Go 1.27 の `testing/synctest` + `httptest.NewTestServer`（インメモリネットワーク）で書き換え、実ネットワーク接続と実時間待ちを排除して決定的にしました（間欠的な失敗を解消）
- HTTP レスポンス解析（`parseResponse`）を整理しました。gzip リーダーを `defer` で確実に閉じ、引数の `*http.Response` を破壊的に書き換えないようにし、正常レスポンス時の不要なエラー構造体のアロケーションを削減しました
- `schema.endpoint`（introspection）で取得したスキーマが、input フィールドの既定値と enum の値の `@deprecated` を落としていたのを修正しました。既定値は GraphQL のリテラルとして解釈するため、文字列は引用符を外した値になり、リストとオブジェクトは要素とフィールドを保ちます。既定値を落とすと、既定値を持つ必須の input フィールドを省いたクエリが検証で弾かれていました
- `schema.endpoint`（introspection）で、deprecated な引数・input フィールドと、ディレクティブが repeatable かどうかを取得するようにしました。これまでは、仕様どおりのサーバーが deprecated な引数・input フィールドを外して返し、repeatable かどうかも取得していなかったため、deprecated な引数・input フィールドを使うクエリと、repeatable なディレクティブを同じ位置に2回書くクエリが検証で弾かれていました。古いサーバーはこれらを使う introspection クエリを拒否するため、取得は2段階で行います。まずサーバーが対応している部分を問い合わせ、対応している部分だけを使う introspection クエリ（`introspection.NewQuery`）を送ります。問い合わせに答えないサーバーには、これまでと同じクエリを送ります
- フラグメントを含む型の `MarshalJSONTo` の出力で、同じ値でも実行のたびにメンバーの順が変わることがあったのを修正しました。json/v2 は既定では map のメンバーを反復の順で出力するため、生成コードとランタイムの `client.MergeJSONObject` が `json.Deterministic` を指定して、キーの昇順に並べます。`client` パッケージの `TestMergeJSONObject` が間欠的に失敗していた原因でもありました
- レスポンス本文のトップレベルのオブジェクトの後ろに別の入力が続く場合（`{"data":…} trailing`）、先頭のオブジェクトだけを採用して成功にせず、デコードエラーを返すようにしました
- `gqlgenc -version` が表示するバージョンを、ソースの定数ではなくビルド情報（`go install` / `go tool` が記録するモジュールのバージョン）から取るようにしました。リリースのたびに定数を書き換える必要が無くなります。`-ldflags "-X main.version=..."` で上書きできます
- ファイルアップロード（multipart）のリクエストボディを `io.Pipe` でストリーミング送信するようにし、ファイル本体をメモリに溜め込まないようにしました。あわせて各ファイルパートの `Content-Type` に `Upload.ContentType` を反映します（未指定時は `application/octet-stream`）
- Subscription の graphql-transport-ws の取り扱いを堅牢にしました。サーバーが `complete` を送らずに WebSocket を正常クローズ（1000 / 1001）した場合をエラーではなく完了として扱い、ハンドシェイク中（`connection_ack` 待ち）に `ping` を受け取っても `pong` で応答して待ち続けます
- 同じフィールドを条件付きの選択と条件の無い選択で選んだとき（`payload @include(if: $x) { success } payload { message }`）、条件付きの選択だけにあるサブフィールド（`success`）を非 null の型で生成していたのを修正しました。条件が偽のとき、サーバーは `payload` を返しても `success` を返さないため、返らなかった値をゼロ値と読み違えていました。条件付きの選択のサブフィールドはポインタで生成します
- Go の名前が重なる選択が、エラーにならずに生成型から落ちていたのを修正しました。別名 `Item` のフィールドと `... on Item`、フラグメント `Item` と `... on Item` は、どちらも Go のフィールド `Item` になり、片方だけが残っていました。生成時にエラーにします
- 別々の選択が同じ Go の型名を使うと、壊れたコードを生成していたのを修正しました。オペレーションとフラグメントの同じ名前（`query Payload` と `fragment Payload`）は型を 2 回宣言してコンパイルできず、フラグメントの名前が入れ子の型の名前と同じとき（`fragment Q_Payload` と `query Q { payload { message } }`）は後の型が先の型を上書きして `message` が落ちていました。生成時にエラーにします
- オペレーション名の重複チェックが実際には検出していなかった不具合を修正しました。Go 名へ正規化すると衝突するオペレーション（例: `getUser` と `GetUser` がどちらも `GetUser`）を生成時にエラーにします（従来は生成は通り、生成コードのコンパイルエラーになっていました）
- 生成したファイルが Go のソースとして読めないとき（束縛した型を解決できず、型の位置に `*invalid type` が出力された場合など）は、生成を失敗にして前回の出力へ戻すようにしました。gqlgen は出力の整形（gofmt）に失敗しても標準エラーへ `gofmt failed on ...` と書くだけで、読めないコードをそのまま出力するため、従来は生成が成功として終わり、生成コードのコンパイルエラーになっていました。エラーには、最初の構文エラーの位置とその行、束縛に使うパッケージの読み込みエラー（あれば）を載せます
- 束縛先のパッケージ（`bind.type.packages` / `bind.fragment.packages` / `@goModel`）に読み込みエラー（コンパイルエラー、ビルド制約ですべてのファイルが外れる、など）があるときは、型を束縛できないエラー（`no Go model is bound for GraphQL type ...`・`unable to find type ...`・`package could not be loaded ...`）に、そのパッケージの読み込みエラーを添えるようにしました。束縛先に型が無いという設定の不備と見分けられます
- レスポンスの型の生成を、codegen が作った中間表現（型名とフィールドの一覧。フィールドは選択の種類と、インラインフラグメントの型条件を満たす具体型を持つ）を querygen がそのまま読む形にしました。従来は codegen が選択の種類を捨てて `go/types` の struct に変換し、querygen が struct の形（公開・`json:"-"`・ポインタ）から種類を推測し直していました。推測できない情報を渡すための内部用の struct タグと、フラグメントを埋め込みフィールドにしていた頃の処理も無くなりました。生成するコードは、満たす具体型が 1 つも無い型条件（実装する型の無い interface など）のインラインフラグメントに `__typename` の case を作らなくなる点を除いて変わりません
- `config.Config` を設定の値だけを持つ 1 段の構造体にしました。従来は gqlgenc の設定と gqlgen の設定の 2 段で、スキーマ・クエリの AST・型の束縛器といった読み込みの結果も持っていました。スキーマの読み込み（`loadSchema`）・型の束縛（`bindTypes`）・クエリの読み込み（`queryparser.Load`）は `run.go` が順に呼び、結果を戻り値で次の段階へ渡します。`config` パッケージが `client` に依存しないよう、リモートのスキーマの取得を関数で注入していた仕組みも無くなりました
- querygen・clientgen が gqlgen のプラグイン（`plugin.ConfigMutator`）の形をしていたのをやめ、`Generate` 関数を直接呼ぶようにしました（gqlgen のプラグイン機構は通っていませんでした）。introspection がヘッダーを付けるためだけの `introspection/internal/transport` パッケージも無くしました
- 生成コードを作る側（`config`・`codegen`・`plugins/querygen`・`plugins/clientgen`・`internal/typebind`）が gqlgen のパッケージを import しないようにしました。GraphQL の名前から Go の名前への変換（`gosrc.ToGo`）、出力先のパッケージ名と import パスの解決（`config.PackageConfig`）、束縛の表（スキーマの型名から Go 型への `map[string]string`）、生成するファイルの import の管理と書き出し（`gosrc.Imports`・`gosrc.WriteFile`）を自前で持ちます。gqlgen を使うのは、型の束縛（`schema.go` が呼ぶ `Init()` と federation のディレクティブの定義）、model の生成（`plugins`・`plugins/modelgen`）、ランタイムの `graphql.Omittable`・`graphql.Upload`（`client`）です。生成するコードは変わりません。query と client の整形に失敗したときに標準エラーへ出ていた `gofmt failed on ...` は出なくなります（出力の検査がエラーを返します）

### 性能

#### コード生成速度は v0 と同等

実プロダクト規模のスキーマ（大規模な GraphQL スキーマ + `bind.type.packages` による Go パッケージロードを含む E2E クライアント設定）で v0.33.0 と比較したところ、生成時間に有意差はありませんでした（Apple M2・ビルドキャッシュあり・各3回計測の中央値: v0 1.31秒 / v1 1.22秒）。生成時間の大半は両者共通の処理（スキーマの読み込み・gqlgen の `Init()`・autobind のための `go/packages` によるパッケージロード）が占めるため、querygen / clientgen への刷新は生成速度を変えません。

#### union デコードのベンチマーク

`decode_bench_test.go` の `BenchmarkDecodeUnion` が、生成された `UnmarshalJSONFrom` による union デコードを、同一 JSON を json/v2 のデフォルト 1-pass でフラット構造体にデコードする理論下限と比較します（Apple M2）。

| ケース | n=100 | n=1000 |
|---|---|---|
| 生成された union（`UnmarshalJSONFrom`） | 74.7µs / 259 allocs | 864µs / 2512 allocs |
| json/v2 フラット 1-pass（理論下限） | 27.9µs / 159 allocs | 269µs / 1512 allocs |

生成された union デコードは、値をバッファして plain パスと一致したインラインフラグメントの枝で再トークナイズするため、理論下限の約2.7〜3.2倍のコストがかかります（一方でアロケーションのバイト数はフラットより少なくなります）。v0 ランタイム（encoding/json v1 + graphqljson）とのデコード速度の直接比較ベンチマークは未整備です。

### 未対応の機能

- モデルのフィールドを常にポインタにする gqlgen の `struct_fields_always_pointers: true`（gqlgen のデフォルト）には対応しません（gqlgenc は内部で `false` に固定します）
- `json` タグの `omitempty` には対応しません（json/v2 では `omitzero` を使用します）
- クエリレスポンスでの `graphql.Omittable` には対応しません
- `schema.endpoint` の introspection は、型の list / non-null 入れ子が introspection クエリの `ofType` 深さ（7）を超える場合は取得できません（`schema.files` でローカルスキーマを指定してください）

### alpha リリース時点の残作業

- README.md の整備
- コード生成テンプレート（template.tmpl）の解説ドキュメント
- コード内コメントの整備
- Example によるテストの参照
