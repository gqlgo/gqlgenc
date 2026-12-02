# Migration Guide from v0 to v1

English | [日本語](./MIGRATION.ja.md)

v1.0.0-alpha1 is a complete rewrite of v0.x. See [CHANGELOG.md](./CHANGELOG.md) for the full picture of the changes.

## 1. Requirements and module path

- Go 1.27 or later is required (`encoding/json/v2` and generic methods became official in Go 1.27). Until Go 1.27 is officially released, the `toolchain go1.27rc1` line in go.mod lets the `go` command of Go 1.21 or later resolve the toolchain automatically
- Change the import path from `github.com/Yamashou/gqlgenc` to `github.com/Yamashou/gqlgenc/v3`

## 2. Configuration file (.gqlgenc.yml)

v0 configuration example:

```yaml
model:
  package: generated
  filename: ./models_gen.go
client:
  package: generated
  filename: ./client.go
models:
  Int:
    model: github.com/99designs/gqlgen/graphql.Int64
federation:
  version: 2
endpoint:
  url: https://api.example.com/graphql
  headers:
    Authorization: "Bearer ${TOKEN}"
query:
  - "./query/*.graphql"
generate:
  clientInterfaceName: "GraphQLClient"
  structFieldsAlwaysPointers: false
  onlyUsedModels: true
```

v1 configuration example (local schema):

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

If you used `endpoint` in v0, it moves to `schema.endpoint` in v1.

```yaml
schema:
  endpoint:
    url: https://api.example.com/graphql
    headers:
      Authorization: "Bearer ${TOKEN}" # environment variables are expanded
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

### v0 → v1 configuration mapping

| v0 | v1 |
|---|---|
| `schema` (top-level array) | `schema.files` |
| `endpoint.url` / `endpoint.headers` | `schema.endpoint.url` / `schema.endpoint.headers` |
| `federation.version` | `schema.federation.version` |
| `query` (top-level array) | `query.files` |
| `model.filename` | `generate.model.file` (generates only the Input / Enum types used by queries; omit it when sharing models with the server) |
| `client.filename` | `generate.client.file` |
| (no equivalent) | `generate.query.file` (output for response types; new) |
| `model.package` / `client.package` | Removed (the package is derived from the directory name of the file) |
| `autobind` | `bind.type.packages` |
| `models` | `bind.type.named` (the only key allowed per type is `model`, with a single Go type. gqlgen's other keys such as `fields`, `enum_values` and `extraFields`, and the list form of `model`, are errors) |
| (no equivalent) | `bind.fragment.packages` (automatic binding by fragment name; new) |
| Toggles under `generate` | All removed (see below) |

The removed toggles under `generate` are:

- `prefix` / `suffix` / `unamedPattern` (customizing the names of generated types)
- `client` / `clientInterfaceName` (the client generation toggle and interface name)
- `clientV2`
- `enableClientJsonOmitemptyTag` / `enableClientJsonOmitzeroTag` (JSON tag toggles; v1 always uses `omitzero`)
- `structFieldsAlwaysPointers`
- `nullableInputOmittable`
- `onlyUsedModels` (renamed to `generate.model.onlyUsed` in v1. The default is `true`; with `false`, every Input / Enum type in the schema is generated)

The gqlgen settings v1 always needs, such as json/v2 tags, `graphql.Omittable` and `omitzero`, are fixed internally (toggles such as `nullable_input_omittable` / `enable_model_json_omitzero_tag` / `struct_fields_always_pointers` are removed).

Unknown fields in the configuration file are an error, so leftover v0 keys are detected at startup.

## 3. CLI

- v0: `gqlgenc generate --configdir schemas`
- v1: run `gqlgenc` in the directory containing `.gqlgenc.yml` (subcommands and `--configdir` are removed; the only flag is `-version`)

## 4. Client calling code

In v0, clientgen generated a `Client` struct with a method per operation.

```go
c := generated.NewClient(http.DefaultClient, "https://api.example.com/graphql", nil)
res, err := c.GetUser(ctx, "user-1")
```

v1 generates `client.Operation` values and typed variables structs, and runs them with the runtime's generic methods.

```go
c := client.NewClient("https://api.example.com/graphql")
res, err := c.Post(ctx, query.GetUserOp, query.GetUserVars{ID: "user-1"})
```

Query operations can also be run with HTTP GET via `c.Get`. Thanks to the `Kind` type parameter of `client.Operation`, passing a mutation to `Get` is a compile error.

v0 also generated `DocumentOperationNames`, a map from each `<OperationName>Document` constant to its operation name. v1 does not generate it. Use the `Name` and `Document` fields of `<OperationName>Op` instead.

```go
// v0
name := generated.DocumentOperationNames[generated.GetUserDocument]

// v1
name := query.GetUserOp.Name
document := query.GetUserOp.Document
```

## 5. From Interceptor to http.RoundTripper

v0's `RequestInterceptor`:

```go
type RequestInterceptor func(ctx context.Context, req *http.Request,
    gqlInfo *clientv2.GQLRequestInfo, res any, next clientv2.RequestInterceptorFunc) error
```

A typical v0 example that adds a header:

```go
authInterceptor := func(ctx context.Context, req *http.Request,
    gqlInfo *clientv2.GQLRequestInfo, res any, next clientv2.RequestInterceptorFunc) error {
    req.Header.Set("Authorization", "Bearer "+token)
    return next(ctx, req, gqlInfo, res)
}
c := clientv2.NewClient(http.DefaultClient, endpoint, nil, authInterceptor)
```

In v1, replace it with an `HTTPOption` (`func(*http.Client) *http.Client`) and your own `http.RoundTripper`. gqlgenc provides no helpers such as `WithRoundTripper` / `WithHTTPClient` / `WithHTTPHeader`. `NewClient`, `Post`, `Get` and `Subscribe` take `...client.Option`, an interface that `HTTPOption` and the result of `client.MarshalOptions` implement; convert a bare function value with `client.HTTPOption(f)`.

```go
// Add headers, authentication and the like in your own http.RoundTripper. The RoundTripper
// is called per request, so it also handles rotating tokens and values from ctx
type authTransport struct{ base http.RoundTripper }

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
    req = req.Clone(req.Context()) // a RoundTripper does not modify the original request
    req.Header.Set("Authorization", "Bearer "+tokenFrom(req.Context()))
    return t.base.RoundTrip(req)
}

// gqlgenc provides no helpers, so write the HTTPOption that wraps the transport yourself.
// Copy the client before replacing the transport so the shared http.Client is not modified.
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

// To add it per call, pass it as an option to Post / Get / Subscribe
c.Post(ctx, op, vars, withTransport(func(base http.RoundTripper) http.RoundTripper {
    return authTransport{base: base}
}))
```

The arguments of v0's `RequestInterceptor` (`func(ctx, req, gqlInfo, res, next) error`) map as follows.

- `ctx` / `req` — use `req` (and `req.Context()`) as is
- `gqlInfo` (the parsed Query / Variables / OperationName) — the transport sees the serialized JSON body. If needed, decode the body as `{"query": ..., "variables": ..., "operationName": ...}`
- `res` (the decoded response) — decoding happens after the transport, so the typed `res` is not visible from the transport. To modify the response, rewrite the JSON of the response body; the change is reflected in the decoded result
- `ChainInterceptor` — pass several HTTPOptions wrapped with `withTransport` to `NewClient` instead. The one passed later becomes the outer one (the one run first)

See the "Customizing HTTP (Headers and Authentication)" section of [README.md](./README.md) for details.

If you want to keep writing interceptors, see "[Building Your Own Interceptor](./README.md#building-your-own-interceptor)" in README.md. It shows how to build one in two layers with the public API: an interceptor in the shape of the v0 interceptor on top of `http.RoundTripper` (the parsed request and `next`), and a function that wraps `Post` (`PostWithInterceptors`), which sees the typed variables, the decoded response (the counterpart of v0's `res`), and the errors as `gqlerror.List`.

## 6. Error handling

In v0, you extracted `clientv2.ErrorResponse` (`NetworkError *HTTPError` / `GqlErrors *GqlErrorList`) with `errors.As`.

In v1, `GqlErrorList` is removed. Extract `*client.HTTPError` and `gqlerror.List` (`github.com/vektah/gqlparser/v2/gqlerror`) directly with `errors.As`.

```go
res, err := c.Post(ctx, query.GetUserOp, query.GetUserVars{ID: "user-1"})
if err != nil {
	// HTTP status errors and GraphQL errors can be extracted by type with errors.As
	var httpErr *client.HTTPError
	if errors.As(err, &httpErr) {
		fmt.Println("http status:", httpErr.Code)
	}
	var gqlErrs gqlerror.List
	if errors.As(err, &gqlErrs) {
		fmt.Println("graphql errors:", gqlErrs)
	}
	// Even on GraphQL errors, res may hold partial data
}
```

Even on GraphQL errors, partial data is stored in `res`.

## 7. Changes to the generated response types

The main points that affect migration are:

- Fragments are now named fields instead of embedded ones. Access changes from `t.Name` to something like `t.UserFragment1.Name`
- Inline fragments become pointer fields to named types `ParentTypeName_TypeCondition` (e.g. `UserOperation_User_User`), non-nil only when `__typename` matches. Callers need nil checks
- Response types are always exported types (type names separated by underscores)
- Nil-safe getters are not generated by default. Set `generate.query.getters: true` if you need them
- A getter of a struct field returns a pointer, as in v0, but a getter of a named scalar (such as `domain.ID`) returns the value (v0 returned `*domain.ID`). Interfaces that expect `GetID() *domain.ID` need to be changed to `GetID() domain.ID`
- The pointer returned by a getter of a struct field is never nil: on a nil receiver it points to a new zero value. Fragments are now struct fields of a wrapper type, so the getter of a fragment (such as `x.GetProductFragment()`) returns an empty fragment, not nil, when the wrapper is nil (for example, when the server returned `null`). In v0, the fragment value itself could be nil, and callers could check for nil. When you rewrite such a value into a getter call, check the wrapper for nil before calling the getter
- The `graphql` tag is gone from struct tags; only the `json` tag remains

A GraphQL query and the v0 / v1 generated code compared (the UserOperation example):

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

Code generated by v1.0.0-alpha1:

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

Code generated by v0.32.0:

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

## 8. Changes in behavior on the wire

- A nil slice is sent as `[]` and a nil map as `{}` (v0 sent `null`). To keep sending `null`, pass `client.MarshalOptions(json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true))` to `NewClient` (see "[Encoding Variables](./README.md#encoding-variables-marshaloptions)" in the README). For one field, a pointer type (a nil `*[]T`) is sent as `null` too. The `format:emitnull` struct tag option is not available in the standard library's `encoding/json/v2`, and encoding fails with it
- The three states undefined / null / value can now be expressed with `graphql.Omittable` + `omitzero` (nullable variables and input fields)
- Query documents are sent minified. The generated `<OperationName>Document` constant (and `<OperationName>Op.Document`) is itself one line, without the line breaks and tab indentation of v0's constant (e.g. `query GetUser($id: ID!) { user(id: $id) { id } }`). Tests that compare a request body or a document with a string copied from v0's output need the expected value rewritten in the one-line form
- The `Accept` header negotiates `application/graphql-response+json`
- `graphql.Upload` automatically becomes multipart even inside nested inputs and lists
- `MarshalGQL` / `UnmarshalGQL` (gqlgen's `graphql.Marshaler` / `graphql.Unmarshaler`, and `MarshalGQLContext`) are no longer called. v0 encoded variables with `MarshalGQL` in preference to `MarshalJSON`, and decoded responses with `UnmarshalGQL`. v1 encodes and decodes only with json/v2, which uses `MarshalJSON` / `UnmarshalJSON`, `MarshalText` / `UnmarshalText`, or the default encoding of the type. A custom scalar bound with `bind.type.packages` or `bind.type.named` whose `MarshalGQL` writes a different value from its JSON encoding is sent with the JSON encoding, and a response decoded into it is not converted. For example, a `type Topic string` whose `MarshalGQL` maps the Go value `"product-create"` to the enum value `"PRODUCT_CREATE"` is sent as `"product-create"`, and the response `"PRODUCT_CREATE"` is decoded as is. Give such a type `MarshalJSON` / `UnmarshalJSON` that write and read the same value as `MarshalGQL` / `UnmarshalGQL`. Enums generated by gqlgen already have `MarshalJSON` / `UnmarshalJSON` and need no change

## 9. Subscription (new in v1)

v0 did not support it. In v1, pass a WebSocket URL (`ws://` / `wss://`) to `NewSubscriptionClient`, and `Subscribe` returns an `iter.Seq2`. It uses the [graphql-transport-ws](https://github.com/enisdenjo/graphql-ws) protocol.

```go
c := client.NewSubscriptionClient("wss://api.example.com/graphql")

for res, err := range c.Subscribe(ctx, query.OnMessageOp, query.OnMessageVars{RoomID: "1"}) {
	if err != nil {
		// handle the error
		break
	}
	fmt.Println(res.OnMessage.Body)
}
```

You can use the same `client.Operation` values (`<OperationName>Op`) as for query / mutation.
