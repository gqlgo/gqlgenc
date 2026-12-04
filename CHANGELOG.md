# Changelog

## v1.0.0-alpha1

This is a complete rewrite of v0.x. For the full picture of the changes, see [gqlgo/gqlgenc#281](https://github.com/gqlgo/gqlgenc/pull/281).

For migration steps from v0, see [MIGRATION.md](./MIGRATION.md).

### Requirements

- Go 1.27 or later is required (`encoding/json/v2` and generic methods are stable in Go 1.27). The `toolchain go1.27.4` directive in go.mod lets the `go` command of Go 1.21 or later resolve the toolchain automatically
- The module path has changed from `github.com/Yamashou/gqlgenc` to `github.com/Yamashou/gqlgenc/v3`

### Breaking Changes

#### JSON processing fully migrated to encoding/json/v2

- JSON encoding and decoding have been fully migrated to `encoding/json/v2` / `encoding/json/jsontext`
- The `graphqljson` package, a custom runtime decoder, has been removed. Responses are now decoded by the per-type `UnmarshalJSONFrom` that querygen generates (see "New Features")
- The custom JSON encoding (`MarshalJSON`) of the v0 client has been removed; request bodies are encoded directly with `json.MarshalWrite`. Encoding of `graphql.Omittable` relies on support in gqlgen itself ([99designs/gqlgen#3659](https://github.com/99designs/gqlgen/pull/3659), [#3660](https://github.com/99designs/gqlgen/pull/3660), [#3663](https://github.com/99designs/gqlgen/pull/3663), [#3675](https://github.com/99designs/gqlgen/pull/3675)) and on json/v2's `omitzero`
- Because of changes in json/v2's default behavior, when encoding request variables and the like, a nil slice is sent as `[]` instead of `null`, and a nil map as `{}` (v0, which used v1 json, sent `null`). Be careful, because in GraphQL a server may distinguish between `null` and an empty list `[]`. To keep sending `null`, pass `client.MarshalOptions(json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true))` to `NewClient`; for one field, a pointer type (a nil `*[]T`) is sent as `null` too. The `format:emitnull` struct tag option is not available in the standard library's `encoding/json/v2`
- Subscriptions encode `graphql.Omittable` with the same marshaler as `Post`, so the value inside follows the json/v2 defaults (and `MarshalOptions`) instead of v1 json

#### Configuration file redesigned into a gqlgenc-specific format

- gqlgenc has its own configuration schema and exposes only the settings needed for client generation. The raw gqlgen config is not exposed; gqlgen settings that v3 always needs, such as json/v2 tags, `graphql.Omittable`, and `omitzero`, are fixed internally (toggles such as `nullable_input_omittable` / `enable_model_json_omitzero_tag` / `struct_fields_always_pointers` have been removed)
- The top level has four sections: `schema` (source and schema settings) / `query` (query source) / `bind` (resolving GraphQL to Go types) / `generate` (output files)
- Specify the schema with exactly one of `schema.files` (local) or `schema.endpoint` (fetched via introspection; specify the URL and headers). Specifying both, or neither, is an error
- Output files are `generate.query.file` (response types) / `generate.client.file` (variables and Operation values) / `generate.model.file` (input and enum models; optional), and the package of each file is derived from its directory name
- Binding to existing Go types is split into `bind.type.packages` (by schema type name) and `bind.fragment.packages` (by fragment name). Individual bindings use `bind.type.named`, and Federation uses `schema.federation.version`
- The only key allowed per type in `bind.type.named` is `model` (a single Go type to bind to). The other keys of gqlgen's `models` (`forceGenerate`, `fields`, `enum_values`, `extraFields`, `embedExtraFields`) and the list form of `model` are errors. A type without `model` is also an error
- Generation of nil-safe getters is toggled with `generate.query.getters: true`. Response types are always generated as exported types (the old `export_query_type` toggle has been removed)
- Unknown fields in the configuration file are an error
- A package in `bind.type.packages` or `bind.fragment.packages` that does not exist (a package that belongs to no module) is an error. Previously, generation succeeded without binding any types. This matches gqlgen's handling of `autobind`
- A package in `bind.type.packages` or `bind.fragment.packages` with a file that cannot be parsed is an error. Such a file contributes none (an empty file) or only some (a truncated file) of its declarations, so the types it declares were silently generated locally instead of being bound. This happens, for example, when another `go generate` rewrites a generated file in the bound package at the same time. Type errors in the bound package are still allowed
- A Go type in `bind.type.packages` named after a built-in scalar (`ID`, `String`, `Int`, `Float`, `Boolean`, ...) takes precedence over gqlgen's built-in binding, as with v0 and gqlgen's `autobind` (e.g. `ID` is bound to `domain.ID`, not `string`). `bind.type.named` and `@goModel` still take precedence over `bind.type.packages`
- When an output directory contains only the previous generated files, the package name is taken from their package clause, as with any other Go file in the directory. Regenerating such a directory whose package clause differs from the directory name (e.g. `directive_test_x` with `package directivetestx` from v0) no longer fails with `exec and model define the same import path ... with different package names`
- All options under v0's `generate` have been removed as part of the section reorganization. This covers `prefix` / `suffix` / `unamedPattern` (customizing generated type names), `client` / `clientInterfaceName` (the client generation toggle and interface name), `clientV2`, `enableClientJsonOmitemptyTag` / `enableClientJsonOmitzeroTag` (JSON tag toggles; v1 always uses `omitzero`), and `onlyUsedModels` (in v1 this is `generate.model.onlyUsed`, enabled by default; see "Model generation limited to Input and Enum types")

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

#### Code generation split into querygen and clientgen

- querygen: generates per-operation response types, `UnmarshalJSONFrom` (only for types that contain fragments), and query document constants (`<OperationName>Document`). Nil-safe getters are generated only when `generate.query.getters: true`
- clientgen: generates typed variables structs (`<OperationName>Vars`) and `client.Operation` values (`<OperationName>Op`)
- The `Client` struct that v0's clientgen generated, with a method per operation (e.g. `func (c *Client) GetUser(ctx, ...)`), and the interface generated with `clientInterfaceName` have been removed. v1 generates `client.Operation` values, which you pass to the runtime's generic methods `Post` / `Get` / `Subscribe` to execute (see "Typed operations and Client.Post")
- When using `generate.client.file`, `generate.query.file` must be specified. The outputs can go to different packages (e.g. response types in the domain package and the client in the query package). Because the import of the response type package referenced by `client.Operation` values is explicitly reserved, there is no problem of a missing import breaking compilation for operations whose variables do not reference types in that package (e.g. variables of built-in scalars only). Output to the same directory (the same package) is also supported; in that case, response types and Document constants are not qualified by the package name, and the import of the query package is not reserved
- The old `clientgenv2` / `generator` / `parsequery` / `querydocument` packages have been reorganized into `plugins` (modelgen / querygen / clientgen) / `codegen` / `queryparser`
- goimports is applied to the generated files

#### Runtime redesigned as the client package (clientv2 removed)

- `NewClient(client HttpClient, baseURL string, options *Options, interceptors ...RequestInterceptor)` is now `NewClient(endpoint string, options ...Option)`
- `RequestInterceptor` and `NewClientWithUnsafeRequestInterceptor` have been removed. gqlgenc does not take responsibility for configuring `http.Client`, and leaves all HTTP customization (adding headers, authentication, logging, test transports, and so on) to the user. No helpers such as `WithRoundTripper` / `WithHTTPClient` / `WithHTTPHeader` are provided. `Option` is an interface implemented by `HTTPOption` and by the result of `MarshalOptions`. `HTTPOption` has the type `func(*http.Client) *http.Client`, so you can freely build and return the `http.Client` to use (write the HTTPOption that wraps the transport yourself; a RoundTripper is called on every request, so it also supports dynamic tokens, and passing it to `Post` / `Get` / `Subscribe` applies it only to that call). For migration examples from v0's Interceptor and how each argument maps, see "Customizing HTTP (Headers and Authentication)" in [README.md](./README.md). To keep writing interceptors, see "[Building Your Own Interceptor](./README.md#building-your-own-interceptor)", which builds them with the public API in two layers: on `http.RoundTripper` (the parsed request and `next`), and as a function that wraps `Post` (`PostWithInterceptors`; the typed variables, the decoded response, and `gqlerror.List`)
- Subscriptions have been separated from query / mutation into a distinct `SubscriptionClient` (`NewSubscriptionClient`). `Subscribe` is a method of this type and is not part of `Client`. Pass the WebSocket URL (`ws://` / `wss://`) directly to `NewSubscriptionClient`. Accordingly, `WithWebSocketEndpoint` and the http(s) to ws(s) conversion have been removed
- The `Options` struct (`ParseDataAlongWithErrors` and others) has been removed
- v0's `GqlErrorList` type and `HttpClient` interface have been removed. GraphQL errors are stored as gqlgen's `gqlerror.List` in `ErrorResponse.GqlErrors` and can be extracted with `errors.As`
- The response body's `data` and `errors` are read in a single pass. HTTP errors and GraphQL errors are returned as an error that holds `NetworkError` / `GqlErrors`. gzip-compressed responses are also supported
- Even if `data` does not match the response type, the accompanying GraphQL errors (`errors`) are returned with priority instead of being swallowed by a decode error
- When the HTTP status is abnormal (non-2xx), `HTTPError.Message` embeds only the first 1 KiB of the response body, and the full body is kept in the new `HTTPError.Body` field (to keep huge or sensitive error pages from polluting error strings and logs)
- For operations whose variables contain `graphql.Upload`, `Post` automatically builds a multipart request (graphql-multipart-request-spec). Because Uploads are detected during encoding, unlike v0, Uploads in nested input objects and in lists are also supported. Since Uploads are detected while the request body is encoded, Uploads inside array elements and nested inputs are also recognized ([gqlgo/gqlgenc#292](https://github.com/gqlgo/gqlgenc/issues/292))

#### Structural changes to generated Go types

To make the mapping between GraphQL queries and Go types consistent, the generation rules have changed as follows.

1. Fragments (FragmentSpread) are always generated and used as standalone types
2. Fragments are placed as named fields (not embedded). Access them as `t.<FragmentName>.<Field>`
3. Fragments are generated as exported types
4. Fragments are always non-optional (non-pointer)
5. Inline fragments are also generated as standalone named types. The type name is `ParentTypeName_TypeCondition` (e.g. `UserOperation_User_User`)
6. Inline fragment types are exported. Because they are named types, callers can construct values without writing json tags (with anonymous structs, Go's type identity rules required a literal that matched even the tags)
7. An inline fragment becomes a pointer field named after the type condition, and holds a value only when the response's `__typename` matches the type condition (nil otherwise). gqlgenc adds `__typename` automatically to selection sets that contain inline fragments, so you do not need to select it in your query
8. Query response types are generated as exported types (type names are underscore-separated, e.g. `GetUser_User`)
9. Whether a field is optional (a pointer) follows the NonNull definition in the GraphQL schema. List elements of object types are always pointers
10. Fields with `@skip(if:)` / `@include(if:)` are generated as pointers (nullable) even if the schema says non-null. They may be missing from the response depending on the condition, so this lets a missing field be represented as `nil`; `@skip` / `@include` are kept in the query sent to the server

Accordingly, the generated code has changed as follows.

- The `graphql` tag has been removed from struct tags; only the `json` tag is generated
- `omitempty` is not added to `json` tags (`EnableModelJsonOmitemptyTag` is disabled). In json/v2, omitting undefined values is handled by `omitzero`, so `omitempty` is unnecessary; nullable fields of input types, models, and OperationVars all consistently use only `omitzero`. Query response types do not get `omitzero` either (re-marshaling of types that contain fragments is done by the generated `MarshalJSONTo`, including omission of zero values; see "MarshalJSONTo generation for types containing fragments")
- Fields for fragments (named fields) and inline fragments get `json:"-"`, and the generated `UnmarshalJSONFrom` decodes them from the same JSON data
- Fragments are generated as named fields rather than embedded. Embedding would make same-named fields of multiple fragments ambiguous through Go's field promotion (`t.X` becomes an ambiguous selector compile error), and callers could not read them. Access is always `t.<FragmentName>.<Field>`
- Nil-safe getters for response types are no longer generated by default. Getters are not used to satisfy interfaces and, in the normal case, are equivalent to direct field access, so the default is false to reduce the amount of generated code. If you still need getters, specify `generate.query.getters: true`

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

Generated code in v1.0.0-alpha1:

```go
type UserOperation struct {
	User UserOperation_User `json:"user"`
}

type UserOperation_User struct {
	User          *UserOperation_User_User `json:"-"`
	UserFragment1 UserFragment1            `json:"-"`
	Typename      string                   `json:"__typename"`
}

type UserOperation_User_User struct {
	UserFragment1 UserFragment1 `json:"-"`
}

type UserFragment1 struct {
	Name string `json:"name"`
}
```

Generated code in v0.32.0:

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

#### Model generation limited to Input and Enum types

- When `generate.model.file` is specified, modelgen generates **only the Input and Enum types used in queries**. It does not generate Object / Interface / Union types. The client decodes responses into the dedicated types querygen generates, and response types you want to reuse are bound to existing Go types with `@goFragment` / autobind, so Object type models from the schema are unnecessary. Usage is determined from the Input types in variable definitions (following nested Inputs recursively) and the Enum types in selection sets. This is equivalent to v0's opt-in `onlyUsedModels`, and the Enum type filtering includes a change equivalent to [gqlgo/gqlgenc#309](https://github.com/gqlgo/gqlgenc/pull/309). The usage filter can be disabled with `generate.model.onlyUsed` (default `true`); specifying `false` generates all Input / Enum types in the schema
- If the client and server share the same model package, do not specify `generate.model.file` and do not run modelgen (model_gen.go is generated by gqlgen on the server side, and gqlgenc references it via autobind). If they do not share it, specify `generate.model.file` to generate the Input / Enum types

#### Simplified CLI

- The dependency on urfave/cli has been removed. The `generate` / `version` subcommands and the `--configdir` flag have been removed; run `gqlgenc` in the directory containing the configuration file (`.gqlgenc.yml`), or pass the path of the configuration file as an argument (the only flag is `-version`)
- `gqlgenc -h` (usage) shows an overview of the tool, how to run it, and its flags

### New Features

#### Support for application/graphql-response+json

- The request's `Accept` header sends `application/graphql-response+json, application/json;q=0.9`, the value the GraphQL over HTTP specification recommends when the client does not know whether the server supports the new media type
- With the traditional `application/json` format, there is no guarantee that a non-2xx body is a GraphQL response, so servers had to always return 200 OK, even for validation errors. With `application/graphql-response+json`, a spec-compliant server can return appropriate HTTP status codes, such as 400 for parse and validation errors and 401 for authentication errors
- Because errors are expressed through HTTP status codes, intermediate layers that do not know GraphQL, such as load balancers and APM, can observe error rates, and retries and cache control work correctly based on status codes (this also prevents accidents where error responses are cached by a CDN as successes)
- A non-2xx response with `Content-Type: application/graphql-response+json` is guaranteed to be a legitimate response produced by the GraphQL server itself, so its body can be parsed safely, distinguished from error pages produced by proxies or LBs. Response parsing attempts to parse the body regardless of the status code, so when a spec-compliant server returns 400 + `errors`, `ErrorResponse` holds both `NetworkError` and `GqlErrors`, and each can be extracted with `errors.As`
- Listing both formats in `Accept` works as content negotiation: servers that support the new spec respond with `application/graphql-response+json`, and older servers respond as before with `application/json` + always 200. The client's parsing is the same for both formats, so it works regardless of the server's level of support

#### Generation of type-safe UnmarshalJSONFrom

- querygen generates `UnmarshalJSONFrom` (json/v2's `UnmarshalerFrom`) only for types that contain fragments. Regular fields go through an alias type without methods (`type plain T`) and are left to json/v2's default decoding; only fragment spreads and inline fragments (discriminated by `__typename`) are decoded additionally. Types that contain no fragments get no method and are handled by default decoding. The reflection-based general-purpose runtime decoder (the old graphqljson) is no longer needed
- `__typename` is automatically injected into selection sets that contain inline fragments (`... on Type`). Interface / union responses are decoded by discriminating on `__typename`, so they decode correctly even without explicitly selecting `__typename` in the query (injection happens after parsing and before validation, producing the same result as if the user had written it by hand)
- Union / interface responses are now decoded only into the inline fragment type whose type condition matches `__typename`. The old graphqljson did not discriminate types and decoded the same JSON data into every inline fragment with same-named fields, so fields of types whose `__typename` did not match were also populated
- With the move to json/v2's default decoding, the problem where the old graphqljson could not decode free-form scalars such as `scalar Map` (`map[string]any`) ([gqlgo/gqlgenc#76](https://github.com/gqlgo/gqlgenc/issues/76)) has been resolved
- When different fields, such as `foo_bar` and `fooBar`, convert to the same Go field name, a clear error prompting you to add an alias in the query is returned instead of generating broken code ([gqlgo/gqlgenc#108](https://github.com/gqlgo/gqlgenc/issues/108))
- Binding to an int-based Go enum with gqlgen's `@goModel` / `@goEnum` directives ([gqlgo/gqlgenc#229](https://github.com/gqlgo/gqlgenc/issues/229)) works if the bound type implements `json.Marshaler` / `json.Unmarshaler`. The wire representation of a GraphQL enum is its name as a string, so the type must implement the mapping between names and values (example implementation: `domain.Level` in testdata)

#### MarshalJSONTo generation for types containing fragments (round trip for JSON persistence)

- Types for which `UnmarshalJSONFrom` is generated (types containing fragments) also get a symmetric `MarshalJSONTo` (json/v2's `MarshalerTo`). Fragment fields have `json:"-"` and are not output by default marshaling, but `MarshalJSONTo` flattens regular fields, fragment spreads, and populated inline fragments into a single JSON object, so a round trip works: serialize a response type to JSON with json/v2, save it, and restore it later (persistence into task queue payloads and the like)
- Duplicate keys are resolved following GraphQL's selection merging (objects are merged recursively, and arrays of the same length are merged element by element, using the runtime's `client.MergeJSONObject`)
- The same value always produces the same JSON. Members of the object that combines fragments are ordered by key in ascending order
- Zero-valued fields are omitted from the output. Fields not included in the response (such as non-shared fields of fragments for union / interface members) are zero values after decoding, and outputting them as is would cause failures on the restoring side, such as enum validation. The output is "JSON that restores to the same Go value", not a reproduction of the server's response itself
- Both encoding and decoding use json/v2 interfaces, so use `encoding/json/v2` for Marshal / Unmarshal when persisting (v1's `encoding/json` does not call `MarshalJSONTo` / `UnmarshalJSONFrom`)

#### Typed operations and Client.Post

- clientgen generates, for each operation, a typed variables struct (`<OperationName>Vars`) and a `client.Operation[Vars, Res]` value (`<OperationName>Op`), which you can execute with the `Client.Post` method. The method's type parameters use Go 1.27's generic methods ([golang/go#77273](https://github.com/golang/go/issues/77273)). Mistakes in variable names and types are caught at compile time, and middleware that spans all operations can be written as a generic function that takes a `client.Operation`

#### Subscription support

- Create a client for subscriptions with `NewSubscriptionClient(endpoint string, options ...Option)` and execute with `(*SubscriptionClient).Subscribe[Vars, Res]`. Pass a WebSocket URL (`ws://` / `wss://`) directly as the endpoint. It connects over WebSocket with the [graphql-transport-ws](https://github.com/enisdenjo/graphql-ws) protocol and returns results incrementally as a Go 1.27 `iter.Seq2[*Res, error]` ([gqlgo/gqlgenc#32](https://github.com/gqlgo/gqlgenc/issues/32))
- The same `client.Operation` values as for `query` / `mutation` can be used, so clientgen needs no subscription-specific generation

#### HTTP GET and type constraints on operation kinds

- `(*Client).Get[Vars, Res]` executes a query operation as an HTTP GET. Following the [GraphQL-over-HTTP specification](https://graphql.github.io/graphql-over-http/draft/), variables are JSON-encoded into the URL. This can be used for caching in CDNs and proxies
- A `Kind` type parameter representing the operation kind (`client.Query` / `client.Mutation` / `client.Subscription`) has been added to `client.Operation`. clientgen embeds the kind of each operation, so misuse such as passing a mutation to `Get` or a subscription to `Post` is a compile error (this expresses in types the GraphQL spec constraint that a mutation cannot be executed over GET)

#### json/v2 options for encoding variables (MarshalOptions)

- `client.MarshalOptions(opts ...json.Options)` returns an `Option` that adds `encoding/json/v2` options to the encoding of variables in `Post` / `Get` / `Subscribe`. Pass it to `NewClient` / `NewSubscriptionClient` for every call, or to a call on top of the client's. For example, `json.FormatNilSliceAsNull(true)` and `json.FormatNilMapAsNull(true)` send nil slices and maps as `null`, as v0 did
- Marshalers passed with `json.WithMarshalers` are joined with gqlgenc's own, which take precedence for `graphql.Upload` and `graphql.Omittable`, so file uploads keep working. See "[Encoding Variables](./README.md#encoding-variables-marshaloptions)" in the README

#### Distinguishing undefined and null (Omittable / omitzero)

- Input types containing `graphql.Omittable[T]` generated by gqlgen's model_gen can be sent as variables as is, distinguishing unset (undefined: not included in the JSON) from an explicit null ([gqlgo/gqlgenc#269](https://github.com/gqlgo/gqlgenc/issues/269))
- You can choose undefined / null / a value per field and per call: `graphql.Omittable[*string]{}` (omitted = not included in the JSON), `graphql.OmittableOf[*string](nil)` (explicit null), `graphql.OmittableOf(&v)` (a value). No setting to fix `omitzero` at generation time is needed; `graphql.Omittable[T]` controls this at run time
- clientgen also generates nullable operation variables (e.g. `$size: Int`) as `graphql.Omittable[*T]` + `omitzero`. This allows a variable to be omitted (undefined) so that the schema's defaults (`$x: Int = 5` or a field argument's `= ...`) apply. The same three states as input fields (undefined / null / value) are available, while non-nullable (required) variables remain plain types. Variables with a default value can be omitted even if their type is non-nullable, so they are generated as `graphql.Omittable[T]` + `omitzero` (e.g. `$first: Int! = 5` → `graphql.Omittable[int]`). Generating them as plain types meant a value was always sent, so the variable's default value could not be used
- The gqlgen server side can also distinguish undefined from null in received input ([99designs/gqlgen#3660](https://github.com/99designs/gqlgen/pull/3660)), and can return undefined in responses using `omitempty` + an `IsZero` method in Go 1.24 or later ([99designs/gqlgen#3659](https://github.com/99designs/gqlgen/pull/3659))

#### generate.query.getters option

- Added the `generate.query.getters` option. It selects whether to generate nil-safe getters for all types generated in query_gen.go (response types and generated fragment types) (default false). A getter of a struct field returns a pointer to the field, so getters can be chained (`t.GetUser().GetName()`); getters of other fields (scalars including named scalars such as `domain.ID`, pointers, slices) return the value. v0 also returned named scalars as pointers

#### Support for the @goField directive

- A custom Go type specified with `@goField(type: "...")` in the schema is applied both to fields of the Input types that modelgen generates and to leaf fields (scalars and enums without a selection set) of query response types. As in gqlgen, the type string is the whole Go type of the field: write `*` for a nullable field and `[]` for a list (e.g. `"*example.com/domain.UserID"`). Fields with a selection set keep the generated response type

#### @goFragment binding in queries

- Adding `@goFragment(type: "import/path.Type")` to a fragment definition or field selection in a query binds it to the specified existing Go type instead of generating a response type. This is useful for sharing types or for giving them methods that generated types cannot have. `@goFragment` is a directive injected by gqlgenc for client-side code generation only, and is automatically removed from the query sent to the server
- Listing packages in `bind.fragment.packages` automatically binds a fragment to an existing Go type with the same name as the fragment in that package, without writing `@goFragment` (the query counterpart of `bind.type.packages`). Matching is by fragment name, and an explicit `@goFragment(type: ...)` takes precedence. This setting is independent of `bind.type.packages`, which is for server models

#### Error handling

- The error types are exported as `ErrorResponse` / `HTTPError`, and through `Unwrap` you can distinguish GraphQL errors (`gqlerror.List`) and HTTP errors with `errors.As`. `Client.Post` returns partial data even on GraphQL errors. A per-call `Option` applies only to that request and does not mutate the client

#### Skipping model generation (sharing server models)

- Omitting `generate.model.file` skips model generation. This supports setups that reference models generated by gqlgen on the server side via `bind.type.packages`. At least one of `generate.model.file` and `generate.query.file` must be specified

#### Batch processing of multiple configuration files

- Specifying multiple configuration files as arguments, as in `gqlgenc <config file>...`, processes them in order in a single process. Loading gqlgen's package information (`go list` and type checking) is shared across the configurations, so this is faster than launching `gqlgenc` per configuration
- When configuration files are given as arguments, relative paths in each configuration are resolved relative to the directory containing that configuration file
- Processing happens in the order given. If one configuration references another configuration's output via `bind.type.packages`, specify the generating one first

### Resolved Issues

The following issues reported against v0.x (gqlgo/gqlgenc) are resolved in v3. See each section for details.

- [gqlgo/gqlgenc#32](https://github.com/gqlgo/gqlgenc/issues/32) Subscription Support — Implemented WebSocket subscriptions over the `graphql-transport-ws` protocol as `(*SubscriptionClient).Subscribe`
- [gqlgo/gqlgenc#46](https://github.com/gqlgo/gqlgenc/issues/46) Generate Getters on Interfaces — On the model side, gqlgen itself generates field getters on interfaces. On the query response side, common fields selected at the interface level are generated directly as fields of the wrapper struct, so they can be accessed without a type switch
- [gqlgo/gqlgenc#76](https://github.com/gqlgo/gqlgenc/issues/76) Cannot decode `scalar Map` (`map[string]any`) — Resolved by moving to json/v2's default decoding (regression test in `Metadata.properties` in testdata)
- [gqlgo/gqlgenc#108](https://github.com/gqlgo/gqlgenc/issues/108) `foo_bar` and `fooBar` map to the same Go field name and cause a duplicate error — A clear error prompting you to add an alias in the query is returned instead of generating broken code
- [gqlgo/gqlgenc#229](https://github.com/gqlgo/gqlgenc/issues/229) gqlgen enum binding (`@goModel` / `@goEnum`) does not work — Works if the bound type implements `json.Marshaler` / `json.Unmarshaler` (example implementation: `domain.Level` in testdata)
- [gqlgo/gqlgenc#292](https://github.com/gqlgo/gqlgenc/issues/292) `Upload` nested in structs or arrays is not recognized — Building the multipart request now collects `graphql.Upload` during json/v2 encoding, so Uploads inside array elements and nested inputs are also detected
- [gqlgo/gqlgenc#269](https://github.com/gqlgo/gqlgenc/issues/269) Distinguishing undefined and null — Resolved by supporting `graphql.Omittable` + `omitzero`
- [gqlgo/gqlgenc#282](https://github.com/gqlgo/gqlgenc/issues/282) Panic with certain queries — Fixed. When the same field was selected more than once (`detail { code } detail { note }`), only the later selection remained and the subfields of the earlier selection were dropped from the generated type; now, as in GraphQL field collection, they become a single field combining the subselections. Multiple inline fragments on the same type are also combined into one branch, and an inline fragment without a type condition (`... { id }`) is treated as having the enclosing type as its type condition (previously, this generated code that did not compile)
- [gqlgo/gqlgenc#322](https://github.com/gqlgo/gqlgenc/issues/322) Existing generated files are deleted when generation fails — Before generating, the previous output is backed up to `<file name>.gqlgenc.bak`, and it is restored when generation fails because of errors in the schema or queries. Outputs whose generated content is the same as before are not rewritten, preserving their modification times. If an interrupted run left backup files behind, they are treated as the last successful output ([gqlgo/gqlgenc#375](https://github.com/gqlgo/gqlgenc/issues/375)). Multiple outputs are committed together only after all of them have been checked ([gqlgo/gqlgenc#376](https://github.com/gqlgo/gqlgenc/issues/376))
- [gqlgo/gqlgenc#325](https://github.com/gqlgo/gqlgenc/issues/325) Inline fragments with a type condition on an interface / union (`... on Node`) are not populated — Because `__typename` is returned as the concrete type's name, decoding uses the `__typename` of the concrete types that satisfy the type condition (Object types implementing the interface, and union members). Types whose spelling changes when converted to Go names (`HttpError` → `HTTPError`) are also discriminated by their GraphQL type names
- [gqlgo/gqlgenc#326](https://github.com/gqlgo/gqlgenc/issues/326) Generated struct tags take the form `"json:\"id\""` — Tags are output as raw strings (`` `json:"id"` ``)
- [gqlgo/gqlgenc#327](https://github.com/gqlgo/gqlgenc/issues/327) A model file containing only the package clause remains when the usage filter excludes all types — A model file with no declarations is not output
- [gqlgo/gqlgenc#373](https://github.com/gqlgo/gqlgenc/issues/373) Responses that return `"errors": null` or `"errors": []` result in an error — An `errors` containing no errors is not treated as an error; `data` is decoded and the call succeeds (when it comes with an HTTP error status, only the network error is returned)
- [gqlgo/gqlgenc#309](https://github.com/gqlgo/gqlgenc/pull/309) Enums are not filtered with `onlyUsedModels` — Filtering of unused models has been adopted as the default behavior

### Internal Improvements

- The internals of code generation have been separated into "GraphQL operation analysis" and "Go type construction" (the codegen package), significantly reducing the number of template lines
- Fixed several panics that occurred with certain queries ([gqlgo/gqlgenc#282](https://github.com/gqlgo/gqlgenc/issues/282))
- With `schema.endpoint` (introspection), for a valid schema whose list/non-null type nesting exceeds the `ofType` depth (7) of the introspection query, an error is now returned instead of crashing with a panic (the message suggests using a local schema via `schema.files` for deeply nested types). Note that introspection responses that violate the specification (LIST/NON_NULL or unknown kinds in `__schema.types`, or missing referenced types) are still detected with a panic
- Added integration tests against a real server generated with gqlgen (field Name / Alias, `graphql.Omittable` in Input, union `__typename` discrimination, nested fragments, default values of field arguments, present / absent with `@skip` / `@include`, and more)
- Migrated tests from testify to table-driven tests + go-cmp
- Loading a local schema now calls `gqlparser` directly instead of going through gqlgen's `LoadSchema()`. gqlgen's `LoadSchema()` unconditionally rebuilds the package cache and launches `go list` for preloading, which caused wasted subprocesses per configuration when batch-processing multiple configuration files (this unifies the handling with the `schema.endpoint` path)
- Name resolution of the packages that generated files import (`encoding/json/jsontext` / `encoding/json/v2` / the `client` package / packages specified in `bind`) is now prefetched before generation in a single `go list` call. Previously, a `go list` subprocess was launched for each referenced package during template rendering
- Type resolution for autobind (`bind.type.packages` / `bind.fragment.packages`) and codegen is now done by a custom lightweight loader (`internal/typebind`) instead of gqlgen's binder. gqlgen's binder loads the bound packages including source parsing and type checking, but gqlgenc only needs to resolve "import path + type name → Go type", so it reads only type information from compiled export data. The benefit grows with larger bound model packages; in a measurement with a bound package of about 1000 files, generation time was reduced by about 28% (when the bound packages are small, the fixed cost of one `go list` call may outweigh the gain). In a self-referencing layout where the model output package is also specified in `bind.type.packages` (where handwritten code in the same package references the generated types), this loader's cache is discarded after modelgen writes its output so that codegen can resolve types against the post-generation state
- Loading the bound packages and initializing gqlgen (loading the graphql / introspection packages) now run concurrently. Both are dominated by waiting on `go list` subprocesses and are independent of each other, so the total time of serial execution is reduced to that of the longer one (in a measurement with a bound package of about 1000 files, generation time was reduced by about 20%)
- Formatting of the generated query and client files has been consolidated into a single parse and print with `go/format.Source`. Previously, the same source was parsed three times and printed twice. Used imports are determined by lexical analysis, and import declarations are written in the same order as goimports (standard packages and others separated by a blank line, ordered by import path). The generated code does not change
- gqlgen's modelgen is now given a schema that contains only Input types, Enum types, and scalars. gqlgen's modelgen also built models for object types, interfaces, and unions that are not generated, rebuilding the index of definitions in the bound packages each time
- Thanks to the two changes above, generation time for a synthetic schema (3,000 object types, 1,000 queries) was reduced by about 39% (3.3 s → 2.0 s), and by about 25% with 1,000 object types and 200 queries (median of 3 runs of `BenchmarkRun`)
- Added `-timing`, which reports the time spent in each stage, the `-cpuprofile`, `-memprofile`, and `-trace` flags, and a benchmark of the whole gqlgenc command (`BenchmarkRun`, `make bench`)
- Errors are wrapped with `%w` so that their causes can be traced
- Set up golangci-lint v2 (`.golangci.yml`) and CI with GitHub Actions
- Simplified decoding of inline fragments to read the type name from the already-decoded `Typename` field instead of re-parsing `__typename` (relying on the automatic injection of `__typename` guaranteeing that the field exists). This removes one JSON re-parse for extracting the type name
- Query document constants (`<OperationName>Document`) are now generated minified (single line, minimal whitespace). This reduces the size of the query string sent with each request. Whitespace has no meaning in GraphQL, and string literals are escaped and normalized, so minification does not change the meaning
- Rewrote the Subscription (WebSocket) tests with Go 1.27's `testing/synctest` + `httptest.NewTestServer` (an in-memory network), eliminating real network connections and real-time waits to make them deterministic (fixing intermittent failures)
- Cleaned up HTTP response parsing (`parseResponse`). The gzip reader is reliably closed with `defer`, the `*http.Response` argument is no longer modified destructively, and unnecessary allocations of error structs on successful responses have been reduced
- Fixed the schema fetched with `schema.endpoint` (introspection) dropping default values of input fields and `@deprecated` on enum values. Default values are interpreted as GraphQL literals, so strings become values with their quotes removed, and lists and objects keep their elements and fields. Dropping default values caused queries that omit required input fields with default values to be rejected by validation
- `schema.endpoint` (introspection) now fetches deprecated arguments and input fields, and whether a directive is repeatable. Previously, spec-compliant servers returned results without deprecated arguments and input fields, and whether a directive was repeatable was not fetched, so queries using deprecated arguments or input fields, and queries that write a repeatable directive twice at the same location, were rejected by validation. Older servers reject introspection queries that use these, so fetching is done in two steps. First, the server is asked which parts it supports, and then an introspection query that uses only the supported parts (`introspection.NewQuery`) is sent. Servers that do not answer that question are sent the same query as before
- Fixed the output of `MarshalJSONTo` for types containing fragments sometimes changing the order of members on each run, even for the same value. json/v2 by default outputs map members in iteration order, so the generated code and the runtime's `client.MergeJSONObject` specify `json.Deterministic` to sort them by key in ascending order. This was also the cause of intermittent failures of `TestMergeJSONObject` in the `client` package
- When another input follows the top-level object in the response body (`{"data":…} trailing`), a decode error is now returned instead of accepting only the leading object and succeeding
- The version shown by `gqlgenc -version` is now taken from the build information (the module version recorded by `go install` / `go tool`) instead of a constant in the source. The constant no longer needs to be rewritten for each release. It can be overridden with `-ldflags "-X main.version=..."`
- The request body for file uploads (multipart) is now streamed with `io.Pipe`, so file contents are not buffered in memory. In addition, `Upload.ContentType` is reflected in the `Content-Type` of each file part (`application/octet-stream` when unspecified)
- Made the handling of graphql-transport-ws for Subscriptions more robust. When the server closes the WebSocket normally (1000 / 1001) without sending `complete`, this is treated as completion rather than an error, and a `ping` received during the handshake (while waiting for `connection_ack`) is answered with `pong` while continuing to wait
- Fixed subfields that appear only in the conditional selection (`success`) being generated with non-null types when the same field is selected both conditionally and unconditionally (`payload @include(if: $x) { success } payload { message }`). When the condition is false, the server returns `payload` but not `success`, so the missing value was misread as a zero value. Subfields of conditional selections are now generated as pointers
- Fixed selections whose Go names collide being silently dropped from the generated type instead of causing an error. A field aliased `Item` and `... on Item`, or a fragment `Item` and `... on Item`, both become the Go field `Item`, and only one of them remained. This is now an error at generation time
- Fixed broken code being generated when separate selections use the same Go type name. The same name for an operation and a fragment (`query Payload` and `fragment Payload`) declared the type twice and failed to compile, and when a fragment's name was the same as a nested type's name (`fragment Q_Payload` and `query Q { payload { message } }`), the later type overwrote the earlier one and `message` was dropped. This is now an error at generation time
- Fixed the duplicate operation name check not actually detecting anything. Operations that collide after normalization to Go names (e.g. `getUser` and `GetUser` both become `GetUser`) are now an error at generation time (previously, generation succeeded and the generated code failed to compile)
- When a generated file cannot be read as Go source (for example, when a bound type could not be resolved and `*invalid type` was output in a type position), generation now fails and the previous output is restored. Even when gqlgen fails to format its output (gofmt), it only writes `gofmt failed on ...` to standard error and outputs the unreadable code as is, so previously generation ended as a success and the generated code failed to compile. The error includes the position and line of the first syntax error, and the load errors of the packages used for binding (if any)
- When a bound package (`bind.type.packages` / `bind.fragment.packages` / `@goModel`) has load errors (compile errors, all files excluded by build constraints, and so on), the errors for types that cannot be bound (`no Go model is bound for GraphQL type ...`, `unable to find type ...`, `package could not be loaded ...`) now include that package's load errors. This lets you distinguish them from a configuration mistake where the type does not exist in the bound package
- Response type generation now has querygen read directly the intermediate representation that codegen builds (a list of type names and fields; each field has its selection kind and the concrete types that satisfy an inline fragment's type condition). Previously, codegen discarded the selection kind and converted to a `go/types` struct, and querygen re-inferred the kind from the shape of the struct (exported, `json:"-"`, pointer). The internal struct tags used to pass information that could not be inferred, and the processing left over from when fragments were embedded fields, are gone. The generated code does not change, except that no `__typename` case is created for inline fragments whose type condition is satisfied by no concrete type (such as an interface with no implementing types)
- `config.Config` is now a single-level struct that holds only the configuration values. Previously, it had two levels, the gqlgenc configuration and the gqlgen configuration, and also held loading results such as the schema, the query ASTs, and the type binder. Schema loading (`loadSchema`), type binding (`bindTypes`), and query loading (`queryparser.Load`) are called in order by `run.go`, passing results to the next stage as return values. The mechanism that injected remote schema fetching as a function, so that the `config` package would not depend on `client`, is also gone
- querygen and clientgen no longer take the form of gqlgen plugins (`plugin.ConfigMutator`); their `Generate` functions are called directly (they never went through gqlgen's plugin mechanism). The `introspection/internal/transport` package, which existed only for introspection to add headers, has also been removed
- The code that produces generated code (`config`, `codegen`, `plugins/querygen`, `plugins/clientgen`, `internal/typebind`) no longer imports gqlgen packages. gqlgenc has its own conversion from GraphQL names to Go names (`gosrc.ToGo`), resolution of output package names and import paths (`config.PackageConfig`), the binding table (a `map[string]string` from schema type names to Go types), and management and writing of imports for generated files (`gosrc.Imports`, `gosrc.WriteFile`). gqlgen is used for type binding (`Init()` called by `schema.go` and the federation directive definitions), model generation (`plugins`, `plugins/modelgen`), and the runtime's `graphql.Omittable` and `graphql.Upload` (`client`). The generated code does not change. The `gofmt failed on ...` message that was written to standard error when formatting of query and client failed no longer appears (the output check returns an error instead)

### Performance

#### Code generation speed on par with v0

Compared with v0.33.0 on a production-scale schema (an E2E client configuration with a large GraphQL schema + Go package loading via `bind.type.packages`), there was no significant difference in generation time (Apple M2, with build cache, median of 3 runs each: v0 1.31 s / v1 1.22 s). Most of the generation time is spent in processing common to both (loading the schema, gqlgen's `Init()`, and package loading with `go/packages` for autobind), so the rework into querygen / clientgen does not change generation speed.

#### Union decoding benchmark

`BenchmarkDecodeUnion` in `decode_bench_test.go` compares union decoding with the generated `UnmarshalJSONFrom` against the theoretical lower bound of decoding the same JSON into a flat struct with json/v2's default single pass (Apple M2).

| Case | n=100 | n=1000 |
|---|---|---|
| Generated union (`UnmarshalJSONFrom`) | 74.7µs / 259 allocs | 864µs / 2512 allocs |
| json/v2 flat single pass (theoretical lower bound) | 27.9µs / 159 allocs | 269µs / 1512 allocs |

Generated union decoding buffers values and re-tokenizes them for the plain path and the matching inline fragment branches, so it costs about 2.7 to 3.2 times the theoretical lower bound (on the other hand, the number of allocated bytes is lower than for the flat struct). A benchmark directly comparing decoding speed with the v0 runtime (encoding/json v1 + graphqljson) has not been set up yet.

### Unsupported Features

- gqlgen's `struct_fields_always_pointers: true` (gqlgen's default), which makes model fields always pointers, is not supported (gqlgenc fixes it to `false` internally)
- `omitempty` in `json` tags is not supported (json/v2 uses `omitzero`)
- `graphql.Omittable` in query responses is not supported
- Introspection with `schema.endpoint` cannot fetch types whose list / non-null nesting exceeds the `ofType` depth (7) of the introspection query (specify a local schema with `schema.files`)

### Remaining Work at the Alpha Release

- Improve README.md
- Documentation explaining how querygen and clientgen write the generated code (they no longer use templates)
- Improve code comments
- Reference tests through Examples
