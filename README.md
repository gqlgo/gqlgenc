# gqlgenc

English | [日本語](./README.ja.md)

A code generator and runtime library for GraphQL clients in Go, based on [gqlgen](https://github.com/99designs/gqlgen).

## Overview

gqlgenc generates type-safe Go client code from a GraphQL schema and queries (operations). It takes a Query First approach: it generates code from queries, instead of a Code First approach that starts from code.

- Based on gqlgen. gqlgenc uses gqlgen's modelgen plugin as is for model generation, and its configuration follows the gqlgen format
- The generated code and the runtime use `encoding/json/v2` / `encoding/json/jsontext`

For migration steps from v0, see [MIGRATION.md](./MIGRATION.md).

## v1 Design Principles

- Simple generated code
- Simple implementation code
- Minimal config, convention over configuration
- Adoption of modern language features
- **gqlgenc does not own the `http.Client`; it gives users full control** — HTTP concerns (headers, authentication, timeouts, logging, retries, and so on) belong to the standard `net/http` (`http.RoundTripper`) and your own `HTTPOption`. The GraphQL client itself has no HTTP option helpers at all

## Requirements

- Go 1.27 or later. Go 1.27 is not officially released yet, so gqlgenc uses the release candidate toolchain (go1.27rc1). Because go.mod specifies `toolchain go1.27rc1`, any `go` command from Go 1.21 onward downloads the required toolchain automatically. To install it manually:

```shell
go install golang.org/dl/go1.27rc1@latest
go1.27rc1 download
```

## Installation

```shell
go install github.com/Yamashou/gqlgenc/v3@latest
# To add it as a go tool dependency
go get -tool github.com/Yamashou/gqlgenc/v3@latest
```

> The `toolchain go1.27rc1` directive in gqlgenc's go.mod resolves the toolchain automatically. Once Go 1.27 is officially released, the `toolchain` directive will no longer be necessary.

## Usage

### 1. Write a configuration file

gqlgenc reads `.gqlgenc.yml` / `gqlgenc.yml` / `.gqlgenc.yaml` / `gqlgenc.yaml` in the current directory (if none is found, it walks up the parent directories in order). You can also pass configuration file paths as arguments; if you pass several, gqlgenc processes them in order in a single process (see below).

Example that generates from local schema files:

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

To fetch the schema from a remote server via introspection, specify `schema.endpoint` instead of `schema.files`.

```yaml
schema:
  endpoint:
    url: https://api.example.com/graphql
    headers:
      Authorization: "Bearer ${TOKEN}" # Environment variables are expanded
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

Fetching from `schema.endpoint` happens in two steps. First, gqlgenc asks the server which parts of introspection it supports. Next, it sends an introspection query that uses only the supported parts. From servers that support them, gqlgenc also fetches deprecated arguments and input fields, and whether each directive is repeatable. Older servers reject queries that use these, so for servers that do not answer the capability query, gqlgenc sends a query without them.

> **Note (introspection limitation):** Introspection via `schema.endpoint` fails with an error when a type's list / non-null nesting exceeds the `ofType` depth (7) of the introspection query (for example, deeply nested list types). In that case, specify a local schema with `schema.files`.

### 2. Generate code

Run the command in the directory that contains the configuration file.

```shell
gqlgenc
```

You can also pass configuration file paths as arguments. If you pass several, gqlgenc processes them in order in a single process.

```shell
gqlgenc ./service-a/.gqlgenc.yml ./service-b/.gqlgenc.yml
```

When gqlgenc processes several configurations, it shares gqlgen's package loading (`go list` and type checking, used by `bind.type.packages` and others, which takes most of the generation time) across configurations, so this is faster than starting `gqlgenc` once per configuration. Note the following:

- Relative paths in a configuration (`schema.files` / `query.files` / `generate.*.file`, and so on) resolve against the directory of each configuration file
- gqlgenc processes the configurations in the order you specify. If one configuration's output (for example, `generate.model.file`) is referenced by another configuration via `bind.type.packages`, specify the generating configuration first

### 3. Use the generated client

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
		// HTTP status errors and GraphQL errors can be extracted by type with errors.As
		var httpErr *client.HTTPError
		if errors.As(err, &httpErr) {
			fmt.Println("http status:", httpErr.Code)
		}
		var gqlErrs gqlerror.List
		if errors.As(err, &gqlErrs) {
			fmt.Println("graphql errors:", gqlErrs)
		}
		// Even on GraphQL errors, res may contain partial data
	}
	_ = res
}
```

For a complete working example, see `testdata/integration/basic/` and `run_test.go`.

## Configuration Specification

The configuration file is YAML. On load, `os.ExpandEnv` expands environment variables (`${VAR}` / `$VAR`). Unknown keys cause an error. gqlgenc fixes internally the gqlgen settings that v3 always needs, such as json/v2 tags and Omittable, and limits the user-facing items to what client generation requires.

The configuration has four sections: `schema` (source and schema settings) / `query` (query source) / `bind` (resolving GraphQL to Go types) / `generate` (output files). gqlgenc derives the package of each generated file from the directory name of its `file`.

```yaml
# ── Schema (source and schema settings) ──
schema:
  # []string (glob allowed, ** supported) Local schema files. Mutually exclusive with endpoint
  files:
    - ./schema/*.graphql

  # url / headers Endpoint to fetch the schema from via introspection. Mutually exclusive with files
  endpoint:
    url: https://api.example.com/graphql
    headers:
      Authorization: "Bearer ${TOKEN}"

  # int (default: 0 = disabled) Support for schemas that contain Apollo Federation directives
  federation:
    version: 2

# ── Query (source) ──
query:
  # []string (required, glob allowed) Paths of query files
  files:
    - ./query/*.graphql

# ── Bind (resolving GraphQL to Go types; affects both model and query generation) ──
bind:
  # Binding for schema types
  type:
    # []string Bind automatically if a Go type with the same name exists in the given packages (equivalent to gqlgen's autobind)
    packages:
      - github.com/example/myapp/domain
    # map Explicit binding from GraphQL type name to Go type. The only key per type is model (one Go type)
    named:
      Email:
        model: github.com/example/myapp/domain.Email
  # Binding for fragments
  fragment:
    # []string If a Go type with the same name as the fragment exists in the given packages, bind to it instead of generating a response type
    # (package-based version of @goFragment). Independent of bind.type.packages
    packages:
      - github.com/example/myapp/domain

# ── Generate (output files; package is derived from the directory name of each file) ──
generate:
  # model_gen.go for input types and enum types. Omit file to skip model generation
  # (when you share models generated by server-side gqlgen via bind.type.packages)
  model:
    file: ./gen/models_gen.go
    # bool (default: true) Generate only the Input / Enum types used by queries.
    # Set to false to generate all Input / Enum types in the schema
    onlyUsed: true
  # Response types, UnmarshalJSON, and query document constants
  query:
    file: ./gen/query_gen.go
    # bool (default: false) Generate nil-safe getter methods (Get<Field>()) on generated types.
    # Applies uniformly to all types generated in query_gen.go (response types and generated fragment types)
    getters: false
  # Typed variables structs and client.Operation values. If specified, generate.query.file is also required
  client:
    file: ./gen/client_gen.go
```

### Validation Rules

- You must specify exactly one of `schema.files` and `schema.endpoint` (specifying both or neither is an error)
- `query.files` is required
- At least one of `generate.query.file` and `generate.model.file` is required (with neither, there is nothing to generate, so it is an error)
- If you specify `generate.client.file`, you must also specify `generate.query.file`
- `generate.query.file` and `generate.client.file` may be in the same directory (same package) or in different directories. In the same package, client_gen.go references the response types and Document constants without a package qualifier
- Duplicate operation names across all queries cause an error

## Generated Code

When generation runs, gqlgenc first deletes the existing generated files (model / querygen / clientgen). After generation, goimports formats them.

### model_gen.go (modelgen)

When you specify `generate.model.file`, gqlgenc uses gqlgen's standard modelgen plugin and, through a MutateHook, generates **only the Input types and Enum types used by queries**. It does not generate Object / Interface / Union types.

- Dedicated types in query_gen.go express the response shape, and response types you want to reuse are bound to existing Go types via `@goFragment` / autobind, so the client never references the schema's Object type models
- gqlgenc determines usage from the Input types of variable definitions (recursively following nested Inputs) and the Enum types referenced in selection sets
- When queries use neither Input types nor Enum types and there is no type to generate, gqlgenc does not output the model file (it does not leave a file with only a package clause; if a previous generation produced a model file, gqlgenc deletes it)

Usage depends on whether you specify `generate.model.file`.

| Aspect | `generate.model.file` specified | `generate.model.file` omitted |
| --- | --- | --- |
| gqlgenc model generation | Yes (modelgen runs) | No |
| Generated types | **Only Input and Enum types** used by queries | None |
| Object / Interface / Union | Not generated | Not generated |
| Source of models | Use what gqlgenc generates | Reference existing models (generated by server-side gqlgen, etc.) via `bind.type.packages` |
| Main use case | Client and server **do not share** models | Client and server **share** models |

Because gqlgen generates `MarshalJSON` / `UnmarshalJSON` for enums ([gqlgen#3663](https://github.com/99designs/gqlgen/pull/3663)), you can serialize them with json.Marshal as is.

The generated enum `UnmarshalJSON` rejects unknown values via `IsValid()`. Therefore, **if an enum value is added to the server-side schema after code generation, the entire response containing that value fails to decode** (this is not forward-compatible behavior that passes unknown enums through). When the server adds enum values, regenerate the client. This behavior is the trade-off for strong type safety.

### query_gen.go (querygen)

For each operation, gqlgenc generates the following.

- Response types: nested structs that match the structure of the selection set. Each field has a json tag. Only when you specify `generate.query.getters: true`, gqlgenc also generates nil-receiver-safe getter methods for each field (by default it does not, and you access fields directly). Getters apply uniformly to all types generated in query_gen.go (operation response types and generated fragment types). A getter of a struct field returns a pointer to the field so that getters can be chained (`t.GetUser().GetName()`); getters of other fields return the value
- Fragment support:
  - A fragment spread is represented as a named field (with the same name as the type) tagged `json:"-"`, and UnmarshalJSONFrom decodes it directly from the same JSON data. **It is not an embedded field** (see "Why Fragment Spreads Are Not Embedded" below for the reason). Access is always `t.<FragmentName>.<Field>`
  - Each inline fragment (`... on Type`) branch is generated as a named exported type `ParentTypeName_TypeCondition` (for example, `UserOperation_User_User`), and is decoded into the corresponding field based on the value of `__typename`. Because these are named types, callers can construct values without writing json tags. Even if the query has no `__typename`, gqlgenc automatically adds `__typename` at generation time to selection sets that contain inline fragments, so interface / union decoding always works
    - When the type condition is an interface / union (`... on Node`), the branch receives a value for the `__typename` of any concrete type that satisfies the type condition (Object types that implement the interface, members of the union). When one concrete type satisfies several type conditions (`... on Node` and `... on Image`), all matching branches receive a value
    - Writing a type condition on the same type more than once (`... on Item { id } ... on Item { name }`) produces one branch that merges the selections. An inline fragment without a type condition (`... { id }` / `... @include(if: $x) { id }`) is treated as a type condition on the enclosing type
  - Selecting a field with the same response key more than once (`detail { code } detail { note }`) produces one field that merges the subselections, as in GraphQL field collection
  - Selections whose Go names collide cause an error at generation time. A field aliased `Item` and `... on Item`, or a fragment `Item` and `... on Item`, both become the Go field `Item`, and one of them would be dropped from the generated type. The same name for an operation and a fragment (`query Payload` and `fragment Payload`), or a fragment name and a nested type name (`fragment Q_Payload` and `Q_Payload` from `query Q { payload { ... } }`), become the same Go type name. Resolve these by adding an alias in the query or renaming the operation or fragment
  - Adding `@goFragment(type: "import/path.Type")` to a fragment definition or field selection binds it to the specified existing Go type instead of generating a type (`fragment X on T @goFragment(type: "...") { ... }`). Decoding of the bound type is left to the json/v2 default (or the type's own `UnmarshalJSON`). `@goFragment` is only for client-side code generation, and gqlgenc removes it from the query sent to the server
  - If you list packages in `bind.fragment.packages` and a Go type with the same name as a fragment exists in one of those packages, gqlgenc automatically binds the fragment to that existing type without `@goFragment` (the query version of `bind.type.packages`; it matches by fragment name). An explicit `@goFragment(type: ...)` takes precedence
- `UnmarshalJSONFrom` (json/v2's `UnmarshalerFrom`) is generated only for types that contain fragments. Regular fields go through an alias type without methods (`type plain T`) and are left to json/v2's default decoding; the method additionally decodes only fragment spreads and `__typename` branches. For types without fragments, gqlgenc does not generate the method at all, and default decoding handles them
- `MarshalJSONTo` (json/v2's `MarshalerTo`) is generated as a pair with `UnmarshalJSONFrom`. It flattens the output into one JSON object, including the fragment fields (`json:"-"`), so a round trip that serializes a response type to JSON with json/v2 and restores it works. Zero-value fields are omitted, so the output is "JSON that restores to the same Go value", not a reproduction of the server response itself. The same value always produces the same JSON (members of the object that merges fragments are sorted by key in ascending order). v1 `encoding/json` does not call `MarshalJSONTo`, so use `encoding/json/v2` for persistence
- Query document constants (`<OperationName>Document`)
- Fields with `@skip(if:)` / `@include(if:)` are generated as pointers (nullable) even if the schema says non-null. Because these fields may be missing from the response depending on the condition, a pointer lets `nil` represent the absence. `@skip` / `@include` themselves stay in the query sent to the server. When you select the same field both with a conditional selection and an unconditional selection (or selections with different conditions) (`payload @include(if: $x) { success } payload { message }`), `payload` may be returned without `success`, so the subfields of the conditional selection also become pointers (except those that also appear in the unconditional selection)

### Why Fragment Spreads Are Not Embedded

gqlgenc generates fragment spreads as **named fields, not embedded fields** (`<FragmentName> <FragmentType> json:"-"`).

```go
type OptionalProfile struct {
	PublicProfileFields  PublicProfileFields  `json:"-"` // { id, status }
	PrivateProfileFields PrivateProfileFields `json:"-"` // { id, age }
}
```

With embedding, Go's field promotion applies, and **when several fragments have a field with the same name, the selector becomes ambiguous (ambiguous selector) and compilation fails**. In the example above, if both `PublicProfileFields` and `PrivateProfileFields` have `id`, embedding makes `op.id` a compile error under Go's rule "if there is no unique field at the shallowest depth, the selector is illegal" (fields that exist in only one of them, such as `Status` / `Age`, are unique and can be promoted, so `op.Status` compiles). Also, a directly selected field shadows and wins over a fragment field with the same name, which makes the origin of the value non-obvious.

To avoid these problems, gqlgenc does not embed, and access is always `t.<FragmentName>.<Field>` (for example, `op.PublicProfileFields.ID`). Even with named fields, `UnmarshalJSONFrom` expands each fragment separately from the same JSON data, so values are filled in correctly (you give up only the "shortened access through promotion" of embedding, and decoding stays correct).

### Adding the omitzero Tag (input / model / query)

gqlgenc adds the `omitzero` json tag to **nullable fields** in `model_gen.go` (gqlgen modelgen), for both input types and object types (gqlgenc always enables this internally). It does not add it to the response types in `query_gen.go` (re-marshaling of types that contain fragments is done by the generated `MarshalJSONTo`, which omits zero values).

| Target | `omitzero` | Reason |
|---|---|---|
| **input model** (nullable fields of input types in `model_gen.go`) | Added | Meaningful because they are sent as variables (unset means omitted = undefined) |
| **model** (nullable fields of object/output types in `model_gen.go`) | Added | Standard gqlgen behavior. The client decodes responses into the query response types, so output models themselves are never marshaled and the practical effect is small |
| **query** (response types in `query_gen.go`) | Not added | The generated `MarshalJSONTo` re-marshals with zero-value omission, so the tag is unnecessary |

In addition to adding `omitzero`, gqlgenc always enables internally that nullable input fields become `graphql.Omittable[T]` (three states that distinguish unset (undefined) / explicit null / value; see "Specifying undefined / null / Value for Variables (Omittable)" below), so no configuration is needed for either.

### client_gen.go (clientgen)

For each operation, gqlgenc generates a typed variables struct (`<OperationName>Vars`) and a `client.Operation` value (`<OperationName>Op`). You execute the operation with the `Post` method, and mistakes in variable names or types become compile errors.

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

### Specifying undefined / null / Value for Variables (Omittable)

Nullable input fields and nullable operation variables are generated with the `graphql.Omittable[T]` type (gqlgenc always enables this internally; the json tag gets `omitzero`). As a result, without fixing the behavior at generation time, **you can choose undefined (omitted) / null / value at runtime, per field/variable and per call**.

```go
type UpdateUserInput struct {
	ID       UserID                                `json:"id"`            // Required → always sent
	Name     graphql.Omittable[*string]            `json:"name,omitzero"` // nullable → variable
	Settings graphql.Omittable[*UserSettingsInput] `json:"settings,omitzero"`
}
```

```go
name := "Alice"

// Omitted (undefined): not included in JSON → the server treats it as the schema default / unspecified
Name: graphql.Omittable[*string]{},
// Explicit null: "name":null
Name: graphql.OmittableOf[*string](nil),
// Value: "name":"Alice"
Name: graphql.OmittableOf(&name),
```

Each field is independent, so combinations such as "Name omitted, Settings null, Tags with a value" are possible. You do not need a toggle that fixes `omitzero` at generation time; `graphql.Omittable[T]` controls it at runtime.

Notes:

- The same mechanism applies to **operation variables**. Nullable variables (for example, `$size: Int` → `Vars.Size graphql.Omittable[*int]`) can also distinguish undefined (omitted) / null / value, and when omitted, the schema default (`$x: Int = 5` or a field argument's `= ...`) applies. Non-nullable (required) variables (for example, `$id: ID!` → `Vars.ID string`) use the plain type and are always sent. Variables with a default value can be omitted even if their type is non-nullable, so they become `graphql.Omittable[T]` (for example, `$first: Int! = 5` → `Vars.First graphql.Omittable[int]`; when omitted, the server uses the default value 5).
- For both input objects and variables, non-nullable (required) ones (for example, `id: ID!`) cannot be omitted and are always sent.

## Runtime (client Package)

### API

- `client.NewClient(endpoint string, options ...Option) *Client` — Client for query / mutation (`Post` / `Get`)
- `client.NewSubscriptionClient(endpoint string, options ...Option) *SubscriptionClient` — Client for subscription (`Subscribe`). Pass the WebSocket URL (`ws://` / `wss://`) directly as the endpoint
- `client.Option` — Configures a client. Pass it to `NewClient` / `NewSubscriptionClient`, or pass it to `Post` / `Get` / `Subscribe` to apply it **only to that call**, on top of the client's. An `Option` is either an `HTTPOption` or the result of `MarshalOptions`; code outside gqlgenc cannot implement it. A nil `Option` is ignored
- `client.HTTPOption` (`func(*http.Client) *http.Client`) — A function that returns the `http.Client` to use. gqlgenc provides no HTTP helpers at all; users write their own. If the `HTTPOption` copies the `http.Client` and returns the copy, it does not pollute the base client or a shared `http.Client` (such as `http.DefaultClient`). A function value of the bare type `func(*http.Client) *http.Client` is converted with `client.HTTPOption(f)`
- `client.MarshalOptions(opts ...json.Options) Option` — Adds `encoding/json/v2` options used to encode the variables (see "[Encoding Variables](#encoding-variables-marshaloptions)")
- `client.Operation[Kind, Vars, Res]` / `(*Client).Post[Kind, Vars, Res](ctx, op, vars, options...)` — A generic method that executes an Operation value generated by clientgen with typed variables (uses Go 1.27 generic methods). `Kind` is one of `client.Query` / `client.Mutation` / `client.Subscription`, and `Post` accepts only query / mutation
- `(*Client).Get[Vars, Res](ctx, op, vars, options...)` — Executes a query operation with HTTP GET. Variables are JSON-encoded into the URL. Per the GraphQL specification, GET cannot be used for mutations, and the type constraint on `Kind` prevents this at compile time
- `(*SubscriptionClient).Subscribe[Vars, Res](ctx, op, vars, options...) iter.Seq2[*Res, error]` — Executes a subscription operation over WebSocket and returns an iterator that yields results one by one

Working code examples for each are in the Example tests of the `client` package (`client/example_test.go` and `client/example_option_test.go`). They cover `Post`, file upload, `Get`, extracting GraphQL errors and HTTP errors, `Subscribe`, how to write an `HTTPOption`, and `MarshalOptions`, and `go test` checks their output.

### Customizing HTTP (Headers and Authentication)

**Design principle**: gqlgenc does not take responsibility for configuring the `http.Client`; it gives users full control. Adding headers, authentication, timeouts, logging, retries, test transports, and so on are all done with the standard `net/http` (`http.RoundTripper`) and your own `HTTPOption`. The GraphQL client itself provides **no HTTP option helpers at all**, such as `WithRoundTripper` / `WithHTTPClient` / `WithHTTPHeader` (the v0 Interceptor is also removed). `HTTPOption` is `func(*http.Client) *http.Client`, so you can freely build and return the `http.Client` to use.

```go
// Add headers, authentication, and so on with your own http.RoundTripper. A RoundTripper is
// called for each request, so it also handles rotating tokens and values derived from ctx
type authTransport struct{ base http.RoundTripper }

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
    req = req.Clone(req.Context()) // A RoundTripper must not modify the original request
    req.Header.Set("Authorization", "Bearer "+tokenFrom(req.Context()))
    return t.base.RoundTrip(req)
}

// gqlgenc provides no helpers, so write the HTTPOption that wraps the transport yourself.
// Copy the client before replacing the transport so the shared http.Client is not polluted.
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

// To apply it per call, pass it as an option to Post / Get / Subscribe
c.Post(ctx, op, vars, withTransport(func(base http.RoundTripper) http.RoundTripper {
    return authTransport{base: base}
}))

// To use your own http.Client (with a timeout, etc.) entirely, write an HTTPOption that returns it.
// A function literal is converted to HTTPOption, because Option is an interface
c2 := client.NewClient(endpoint, client.HTTPOption(func(*http.Client) *http.Client {
    return &http.Client{Timeout: 10 * time.Second}
}))
```

You can also write a helper (`withHeader`) that returns an `HTTPOption` adding headers, using `withTransport`.

```go
// Adapter for writing an http.RoundTripper as a function literal
type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// Helper that returns an HTTPOption adding arbitrary HTTP headers
withHeader := func(headers http.Header) client.HTTPOption {
    return withTransport(func(base http.RoundTripper) http.RoundTripper {
        return roundTripperFunc(func(req *http.Request) (*http.Response, error) {
            req = req.Clone(req.Context()) // A RoundTripper must not modify the original request
            for key, values := range headers {
                for _, value := range values {
                    req.Header.Add(key, value)
                }
            }
            return base.RoundTrip(req)
        })
    })
}

// Set fixed headers for the whole client
c3 := client.NewClient(endpoint, withHeader(http.Header{
    "X-Api-Key":        {"my-api-key"},
    "X-Client-Version": {"1.2.3"},
}))

// To apply it per call, pass it to Post / Get / Subscribe
c3.Post(ctx, op, vars, withHeader(http.Header{"X-Request-Id": {requestID}}))
```

The GraphQL request/response Interceptor from v0 is also implemented with `http.RoundTripper`. A GraphQL request is the JSON in the HTTP body (`{"query": ..., "variables": ..., "operationName": ...}`), and a GraphQL response is the JSON in the response body (`{"data": ..., "errors": ...}`), so a transport can observe and modify both. To combine several processing steps, wrap `withTransport` in layers; this is equivalent to the v0 Interceptor chain.

```go
// Read the request body and restore it so later stages can read it again.
// Reusable in transports that observe or modify the body
func readRequestBody(req *http.Request) ([]byte, error) {
    if req.Body == nil {
        return nil, nil // When executed with Get, there is no body and the query is in req.URL.RawQuery
    }
    body, err := io.ReadAll(req.Body)
    if err != nil {
        return nil, err
    }
    req.Body.Close()
    req.Body = io.NopCloser(bytes.NewReader(body))
    return body, nil
}

// Read the response body and restore it so later stages can read it again
func readResponseBody(resp *http.Response) ([]byte, error) {
    body, err := io.ReadAll(resp.Body)
    resp.Body.Close()
    if err != nil {
        return nil, err
    }
    resp.Body = io.NopCloser(bytes.NewReader(body))
    return body, nil
}

// Equivalent to the v0 Interceptor: observe and modify the GraphQL request/response JSON
type loggingTransport struct{ base http.RoundTripper }

func (t loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
    req = req.Clone(req.Context()) // A RoundTripper must not modify the original request

    // Request side: {"query": ..., "variables": ..., "operationName": ...}
    reqBody, err := readRequestBody(req)
    if err != nil {
        return nil, err
    }
    log.Printf("graphql request: %s", reqBody)

    resp, err := t.base.RoundTrip(req)
    if err != nil {
        return nil, err
    }

    // Response side: {"data": ..., "errors": ...}
    respBody, err := readResponseBody(resp)
    if err != nil {
        return nil, err
    }
    log.Printf("graphql response: %s", respBody)
    return resp, nil
}

// A constructor whose return type is http.RoundTripper
// can be passed to withTransport directly
func newLoggingTransport(base http.RoundTripper) http.RoundTripper {
    return loggingTransport{base: base}
}

c4 := client.NewClient(endpoint, withTransport(newLoggingTransport))
```

The arguments of the v0 `RequestInterceptor` (`func(ctx, req, gqlInfo, res, next) error`) map as follows.

- `ctx` / `req` — Use `req` (and `req.Context()`) as is
- `gqlInfo` (parsed Query / Variables / OperationName) — A transport sees the serialized JSON body. If needed, decode the body as `{"query": ..., "variables": ..., "operationName": ...}` and refer to it
- `res` (decoded response) — Decoding happens after the transport, so the typed `res` is not visible from the transport. To modify the response, rewrite the JSON of the response body; the change is reflected in the subsequent decoding result
- `ChainInterceptor` — Replace it by passing several HTTPOptions wrapped with `withTransport` to `NewClient`. The one passed later becomes the outer one (the one that runs first)

Note that if you set `Accept-Encoding: gzip` yourself, the response body the transport sees stays compressed (gqlgenc decompresses it after the transport). If you do not set it, Go's `http.Transport` decompresses it transparently, so you can read it as JSON directly.

In tests, swap in an in-memory transport with an `HTTPOption` that returns it (such as `withTransport` above).

#### Building Your Own Interceptor

gqlgenc has no interceptor, but you can build one with the public API in either of two layers. Choose the layer by what the interceptor needs to see.

| Layer | Sees | Use for |
|---|---|---|
| Transport (`http.RoundTripper`) | The HTTP request and response: headers, URL, status, raw JSON body (`errors`, `extensions`) | Headers, authentication, logging, retries on HTTP status, rate limits |
| Call (a function that wraps `Post`) | The operation name, the typed variables, the decoded response, and the errors as `gqlerror.List` / `*client.HTTPError` | Post-processing decoded responses, retries on GraphQL error codes, per-operation handling |

**Transport layer.** An interceptor in the shape of the v0 interceptor: it receives the parsed GraphQL request and calls `next` to send it. Calling `next` more than once retries the request (`req.GetBody` rewinds a POST body). The decoded response is not visible here, because decoding happens after the transport.

```go
// GraphQLRequest is the GraphQL request an interceptor sees
type GraphQLRequest struct {
    Query         string         `json:"query"`
    Variables     jsontext.Value `json:"variables"`
    OperationName string         `json:"operationName"`
}

// Interceptor receives the parsed request and calls next to send it
type Interceptor func(req *http.Request, gql GraphQLRequest, next func(*http.Request) (*http.Response, error)) (*http.Response, error)

// parseGraphQLRequest reads the GraphQL request from a POST body (JSON) or from the GET query parameters
func parseGraphQLRequest(req *http.Request) (GraphQLRequest, error) {
    var gql GraphQLRequest
    if req.Method == http.MethodGet {
        q := req.URL.Query()
        gql.Query, gql.OperationName = q.Get("query"), q.Get("operationName")
        gql.Variables = jsontext.Value(q.Get("variables"))
        return gql, nil
    }
    if strings.HasPrefix(req.Header.Get("Content-Type"), "multipart/form-data") {
        return gql, nil // Uploads: the request is in the "operations" part; not parsed in this example
    }
    body, err := readRequestBody(req) // defined above
    if err != nil {
        return gql, err
    }
    err = json.Unmarshal(body, &gql)
    return gql, err
}

// withInterceptors chains interceptors into one transport. The first interceptor runs first (outermost)
func withInterceptors(interceptors ...Interceptor) client.HTTPOption {
    return withTransport(func(base http.RoundTripper) http.RoundTripper {
        return roundTripperFunc(func(req *http.Request) (*http.Response, error) {
            req = req.Clone(req.Context()) // A RoundTripper must not modify the original request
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

// An interceptor that logs the operation name, the status code, and the duration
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

**Call layer.** A function that wraps `Post` sees the decoded response and the parsed errors, so it needs no body parsing. `Operation` carries the operation kind as a type parameter, so the wrapper accepts queries and mutations with its own constraint; `Post` accepts that constraint because its type set is the same.

```go
// CallInterceptor receives the operation name, the typed variables, and the decoded response
type CallInterceptor func(ctx context.Context, opName string, vars any, next func(context.Context) (any, error)) (any, error)

// PostWithInterceptors runs a query or mutation operation with c.Post through the interceptors.
// The first interceptor runs first (outermost)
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

// An interceptor that retries up to 3 times while every GraphQL error has the code "NETWORK".
// Mutations are not idempotent, so pass it only when running queries
// (or write a query-only wrapper that takes client.Operation[client.Query, Vars, Res])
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

The two layers can be combined: pass `withInterceptors(...)` to `NewClient` for HTTP concerns, and wrap the calls with `PostWithInterceptors` for typed concerns.

### Request Specification

- Sent with HTTP POST
- `Content-Type: application/json;charset=utf-8`
- `Accept: application/graphql-response+json;charset=utf-8` and `application/json;charset=utf-8`
- The body is `{"query": ..., "variables": ..., "operationName": ...}` encoded with json/v2

When executing with GET (the `Get` method), gqlgenc follows the [GraphQL-over-HTTP specification](https://graphql.github.io/graphql-over-http/draft/) and encodes `query` / `operationName` / `variables` (a JSON string) into the URL query string. There is no body, so no `Content-Type` is set, and variables that contain `graphql.Upload` cause an error (the same applies to an Upload wrapped in `graphql.Omittable`). GET is useful for caching at CDNs and proxies, but watch out for URL length limits with large queries and variables.

### Encoding Variables (MarshalOptions)

Variables are encoded with the `encoding/json/v2` defaults, so a nil slice is sent as `[]` and a nil map as `{}` (v0, which used `encoding/json`, sent `null`). `MarshalOptions` adds `encoding/json/v2` options to the encoding of `Post`, `Get` and `Subscribe`. It does not change how responses are decoded.

```go
// Send nil slices and maps as null, as v0 did, in every call of the client
nilAsNull := client.MarshalOptions(json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true))
c := client.NewClient(endpoint, nilAsNull)

// Options passed to a call apply on top of the client's; a later option of the same kind wins
c.Post(ctx, op, vars, client.MarshalOptions(json.FormatNilSliceAsNull(false)))
```

- The options reach values inside `graphql.Omittable` too
- Marshalers passed with `json.WithMarshalers` are joined with gqlgenc's own, which take precedence for `graphql.Upload` and `graphql.Omittable`, so file uploads keep working
- The options apply to the whole request object (`query` / `variables` / `operationName`). The options change the JSON the server receives, so do not pass ones the server cannot read, such as `json.StringifyNumbers`
- The `format` struct tag option of `encoding/json/v2` (`format:emitnull` and so on) is not available in the standard library (encoding fails with "unsupported `format` tag option"). To send `null` for one field without `MarshalOptions`, use a pointer type (a nil `*[]T`)

### File Upload

When variables contain `graphql.Upload` (`github.com/99designs/gqlgen/graphql`), `Post` automatically builds a multipart/form-data request following the [graphql-multipart-request-spec](https://github.com/jaydenseric/graphql-multipart-request-spec). Uploads are detected while encoding the variables, so this works even when they are inside nested input objects or lists, or inside the `graphql.Omittable[*graphql.Upload]` generated for nullable variables and input fields. When there is no Upload, the request is a normal JSON request. An Upload whose `File` is nil (for example, when you forget to set a required `Upload!` variable) and an Upload whose `ContentType` contains a newline cause an error without sending the request.

The request body is streamed with `io.Pipe`, so the file content is not buffered in memory (memory usage stays constant even for large files). The `Content-Type` of each file part is `Upload.ContentType` if specified, and `application/octet-stream` otherwise.

### Response Parsing and Errors

- Responses with `Content-Encoding: gzip` are decompressed transparently
- gqlgenc scans the response body, extracts the raw JSON of `data`, and decodes `errors` as a `gqlerror.List` (vektah/gqlparser). It decodes `data` into the response type after it finishes reading `errors`, so even if `data` does not match the type, the accompanying GraphQL errors are not swallowed by a decode error; GraphQL errors are returned with priority
- On error, an `ErrorResponse` is returned, and you can extract `*client.HTTPError` (HTTP status error) or `gqlerror.List` (GraphQL errors) with `errors.As`
- Even on GraphQL errors, the decoded partial data is returned as the return value of `Post` (because GraphQL allows data and errors to coexist)
- Even if the HTTP status is 2xx, a response that cannot be parsed as a GraphQL response is an error
- When the HTTP status is an error (non-2xx), `HTTPError.Message` embeds only the first 1 KiB of the response body (so that huge or sensitive error pages do not pollute error strings or logs), and `HTTPError.Body` keeps the full body
- Decoding assumes the response follows the schema's nullability. If the server returns `null` for a field the schema declares non-null, json/v2 silently decodes it to the zero value (empty string, 0, and so on) and does not distinguish `null` from "missing field". The client cannot detect schema drift where the server-side schema changes from non-null to null after code generation
- Interface / union decoding assumes the response contains `__typename` (gqlgenc adds it to the query automatically at generation time; see "query_gen.go (querygen)" above). If the server does not return `__typename`, no inline fragment branch matches, and the corresponding fields stay at their zero value (nil for pointers) (this is not an error)

### Subscription

Execute subscription operations with the `Subscribe` method of the subscription-only `SubscriptionClient` (created with `NewSubscriptionClient`). It connects over WebSocket with the [graphql-transport-ws](https://github.com/enisdenjo/graphql-ws) protocol and yields results one by one as `iter.Seq2[*Res, error]`. It is a different type from the query / mutation `Client`.

```go
c := client.NewSubscriptionClient("wss://api.example.com/graphql")

for res, err := range c.Subscribe(ctx, query.OnMessageOp, query.OnMessageVars{RoomID: "1"}) {
	if err != nil {
		// Error handling
		break
	}
	fmt.Println(res.OnMessage.Body)
}
```

- A connection opens for each call and ends on the server's `complete`, `error`, a normal WebSocket close (1000 / 1001), or completion of `ctx` (the connection also closes when you exit the `range`). A server that closes normally without sending `complete` does not cause an error
- If `ctx` is canceled, the iterator ends without yielding a cancellation error
- If the server sends `ping` during the handshake (while waiting for `connection_ack`), the client responds with `pong` and keeps waiting for `connection_ack`
- You can use the same `client.Operation` values (`<OperationName>Op`) as for `query`/`mutation`. clientgen generates `<OperationName>Vars` / `<OperationName>Op` for subscriptions just like other operations

### Operation Kinds and Type Safety

clientgen embeds the kind of each operation (query / mutation / subscription) in the `Kind` type parameter of `client.Operation`. As a result, a mismatch between the execution method and the operation kind is a compile error.

```go
var UserOperationOp = client.Operation[client.Query, ...]{...}
var UpdateUserOp    = client.Operation[client.Mutation, ...]{...}
var CountOp         = client.Operation[client.Subscription, ...]{...}
```

- `Get` accepts only `client.Query` (a mutation over GET violates the GraphQL specification)
- `Post` accepts `client.Query` / `client.Mutation` (not subscriptions)
- `Subscribe` accepts only `client.Subscription`

### Distinguishing null and undefined

Nullable fields of input types become `graphql.Omittable[T]` (gqlgenc always enables this internally), so you can send null and undefined distinctly.

```go
// undefined: the key itself is not sent
input := UpdateUserInput{
	Name: graphql.Omittable[*string]{},
}

// null: {"name": null} is sent
input := UpdateUserInput{
	Name: graphql.OmittableOf[*string](nil),
}
```

## Architecture and Processing Flow

The `gqlgenc` command processes in the following order.

1. **Load configuration** (`config.LoadConfig`): Find the configuration file, parse the YAML (expanding environment variables and detecting unknown keys), and validate
2. **Back up previous outputs** (`backupOutputs` in `output_backup.go`): Move the configured output files (model / query / client) to `<file name>.gqlgenc.bak`. This prevents gqlgenc from picking up the types of the previous output when it loads the output package as a binding target. If any later step fails, gqlgenc restores the backed-up files (it does not lose the previous output). If the process is killed and backup files remain, the next run treats them as the previous output and cleans them up according to success or failure
3. **Load schema** (`loadSchema` in `schema.go`): Read the files in `schema.files`, or, when `schema.endpoint` is specified, fetch the schema from the server with `introspection.LoadRemoteSchema`. `LoadRemoteSchema` asks which parts of introspection the server supports (deprecated arguments and input fields, repeatable directives) and then sends an introspection query that uses only the supported parts. When `schema.federation.version` is specified, gqlgenc adds the federation directive definitions to the schema
4. **Bind types** (`bindTypes` in `schema.go`): Build the gqlgen configuration, run `Init()`, and bind Go types with the same names from the packages in `bind.type.packages`. Sort the interface implementation lists to make the output deterministic. The gqlgen configuration is not exposed to users; this step fixes it to the values v3 always uses
5. **Load queries** (`queryparser.Load`): Parse the query files, validate them against the schema, and split them into a QueryDocument per operation (including referenced fragments)
6. **Generate code** (`plugins.GenerateCode`): Run modelgen → building operations and response types (codegen) → querygen → clientgen in that order. codegen builds, for each response type, the type name and the list of fields (with the selection kind and the concrete types that satisfy inline fragment type conditions); querygen only reads and writes them out and does not re-determine selection kinds
7. **Validate outputs** (`validateOutputs` in `output_validate.go`): Check that the generated output files parse as Go source. Both gqlgen, which writes the model, and gqlgenc (`WriteFile` in `internal/gosrc`), which writes query and client, output the unformatted content as is when formatting (gofmt) fails. To avoid adopting unreadable code such as `*invalid type`, which appears when a bound type cannot be resolved, this step fails and restores the previous outputs. The error includes the position and line of the first syntax error, and the load errors of packages used for binding (if any)
8. **Commit outputs** (`commitOutputBackups` in `output_backup.go`): Delete a model file that has no declarations left because the usage filter excluded every type, and for outputs whose generated content is the same as before, restore the previous file (the modification time does not change, so downstream builds do not rerun). Only outputs whose content changed are replaced with the generated files

### Sequence Diagram (Code Generation)

```mermaid
sequenceDiagram
    autonumber
    actor U as User
    participant run as run.go
    participant cfg as config
    participant intro as introspection
    participant cl as client
    participant srv as GraphQL server
    participant qp as queryparser
    participant gen as plugins / codegen
    participant out as Generated files

    U->>run: Run gqlgenc
    run->>cfg: FindConfigFile + LoadConfig
    Note over cfg: Find config file / parse YAML<br/>validate / expand schema.files globs
    cfg-->>run: *Config (holds only configuration values)

    run->>out: Back up previous outputs to .gqlgenc.bak (restore on failure)

    alt schema.files (local)
        run->>run: loadSchema: parse schema files into AST
    else schema.endpoint (remote)
        run->>intro: LoadRemoteSchema(endpoint)
        intro->>cl: client.Post(capability query)
        cl->>srv: HTTP POST
        srv-->>cl: Fields and arguments of introspection types
        cl-->>intro: introspection.CapabilityQuery (on failure, continue with no capabilities)
        intro->>cl: client.Post(NewQuery(capabilities))
        cl->>srv: HTTP POST
        srv-->>cl: __schema result
        cl-->>intro: introspection.Query
        intro->>intro: SchemaFromIntrospection → AST
        intro-->>run: schema (AST)
    end
    run->>run: bindTypes: gqlgen Init() / autobind / sort Implements

    run->>qp: Load(schema, query.files)
    qp->>qp: Read query files by glob
    qp->>qp: Parse + inject __typename + declare @goFragment
    qp->>qp: Validate + split per operation
    qp-->>run: QueryDocument / OperationQueryDocuments

    run->>gen: GenerateCode(config, binding results, queries)
    opt generate.model.file specified
        gen->>out: model_gen.go (modelgen)
    end
    gen->>gen: CreateResponseTypes → response types (type names and field lists)
    gen->>gen: Remove @goFragment + minify Document
    opt generate.query.file specified
        gen->>out: query_gen.go (response types + UnmarshalJSONFrom)
    end
    opt generate.client.file specified
        gen->>out: client_gen.go (Vars structs + Op values)
    end

    run->>out: Validate outputs (if any output is not valid Go, fail and restore previous outputs)
    run->>out: Commit outputs (restore previous files for unchanged outputs / delete backups)
```

### Sequence Diagram (Runtime)

```mermaid
sequenceDiagram
    autonumber
    actor App as App
    participant C as client.Client
    participant SC as SubscriptionClient
    participant S as GraphQL server

    Note over App,S: Query / Mutation … client.Client.Post (POST) / Get (GET)
    App->>C: Post / Get(ctx, op, vars)
    C->>C: Encode vars with json/v2<br/>switch to multipart if there is an Upload
    C->>S: HTTP request (query / variables / operationName)
    S-->>C: data + errors (gzip supported)
    C->>C: Parse the response and UnmarshalJSONFrom into *Res
    C-->>App: *Res, error (NetworkError / GqlErrors)

    Note over App,S: Subscription … SubscriptionClient.Subscribe (graphql-transport-ws)
    App->>SC: Get iterator with Subscribe(ctx, op, vars)
    SC->>S: WebSocket Dial
    SC->>S: connection_init
    S-->>SC: connection_ack
    SC->>S: subscribe (query / variables)
    loop For each event
        S-->>SC: next (data)
        SC-->>App: yield(*Res, error)
    end
    S-->>SC: complete
    SC-->>App: End of iteration
```

### Package Structure

| Package | Role |
|---|---|
| `main` | Entry point. Runs the flow above (`run.go`), loads the schema and binds types (`schema.go`), and backs up, validates, and commits outputs (`output_backup.go` and `output_validate.go`). The schema, binding results, and queries are passed to the next stage as the return values of each stage |
| `config` | Loads and validates the configuration file. `Config` holds only configuration values, not loaded results such as the schema or queries. The package name and import path of each output (`PackageConfig`) are determined from the output directory |
| `introspection` | Builds a GraphQL schema (AST) from introspection results. Also handles remote fetching (`LoadRemoteSchema`, reusing `client`) |
| `queryparser` | Loads query files (`Load`), parses and validates them, splits them per operation, and collects used types |
| `codegen` | Builds operations and response types (type names, fields, and selection kinds) |
| `plugins` | Runs code generation (`GenerateCode`). Calls modelgen → codegen → querygen → clientgen in that order |
| `plugins/modelgen` | Wrapper around gqlgen modelgen (filtering unused types) |
| `plugins/querygen` | Generates response types, UnmarshalJSONFrom / MarshalJSONTo, and document constants |
| `plugins/clientgen` | Generates typed Operation values |
| `internal/typebind` | Loads the Go packages used as binding targets and resolves the bound Go types |
| `internal/gosrc` | Tools for writing generated Go source. Converts GraphQL names to Go names (`ToGo`), manages imports of generated files (`Imports`), and formats and writes files (`WriteFile`) |
| `client` | Runtime HTTP client |

### How to Read the Code

When reading the gqlgenc code for the first time, reading backward from output to input makes it easier to follow what each package is for.

1. **Compare input and output** (`testdata/integration/basic/`): The configuration (`.gqlgenc.yml`), schema (`schema/schema.graphql`), and queries (`query/query.graphql`) are the input, and `domain/query_gen.go` and `query/client_gen.go` are the output. `Test_IntegrationTest_*` in `run_test.go` runs generation in this directory, compares the output with `want/*.txt`, and calls a test server with the generated client. The other directories under `testdata/integration/` each cover one feature or error named by the directory
2. **Read the code that writes the output** (`plugins/clientgen` and `plugins/querygen`): `plugins/clientgen/template.tmpl` writes the Vars structs and Operation values in `client_gen.go`. `plugins/querygen/template.tmpl` writes the document constants in `query_gen.go`, and `genCode` in `plugins/querygen/code_generator.go` writes the response type declarations and methods (`writeTypeDecl` for type declarations, `writeUnmarshalMethod` for `UnmarshalJSONFrom`, `writeMarshalMethod` for `MarshalJSONTo`, and `writeGetter` for getters). Both templates are short, and Go code builds the response types, which have many branches
3. **Read the data the output is based on** (`codegen`): The code in step 2 reads `codegen.Operation` (`operation.go`) and `codegen.ResponseType` / `codegen.Field` (`gotype.go`). `GoTypeGenerator.CreateResponseTypes` walks the query selections, and `newField` determines the selection kind (`Scalar`, `Object`, `FragmentSpread`, `InlineFragment`) and the Go type. Read this to learn how type names and the Go types of fields are determined
4. **Read the overall flow** (`run.go` and `plugins/plugins.go`): `generateOutputs` in `run.go` calls steps 3–8 of "Architecture and Processing Flow" above in order. `plugins.GenerateCode` calls modelgen → codegen → querygen → clientgen in that order
5. **Read the runtime that the generated code calls** (`client`): From `Post` and `Get` in `client/operation.go`, go on to request building (`request.go` and `multipart_request.go`) and response parsing (`response.go`). Subscription is in `subscription.go`, and `MergeJSONObject`, which `MarshalJSONTo` of types with fragments calls, is in `merge.go`. Usage is collected in the Examples in `client/example_test.go` and `client/example_option_test.go`, and `go test` checks their output

Where to look when changing the generated code:

| What to change | Where to look |
|---|---|
| Shape of Vars structs and Operation values | `plugins/clientgen/template.tmpl` |
| Declarations, decoding, encoding, and getters of response types | `plugins/querygen/code_generator.go` |
| Type names of response types, Go types of fields, use of bound types | `codegen/gotype.go` |
| Types of operation variables, Document sent to the server | `codegen/operation.go` |
| Imports, formatting, and writing of generated files | `internal/gosrc` |
| Configuration keys and validation | `config` |
| Request format and response parsing | `client` |

The tests in each package are table-driven tests whose case names describe the expected behavior in Japanese. To learn a function's specification, reading the case names in the `*_test.go` files of the same package first is the fastest way.

## Development

```shell
make build # go build ./...
make test  # go test ./...
make lint  # golangci-lint run
make fmt   # golangci-lint fmt
make bench # Measure the total time of the gqlgenc command
```

### Measuring Performance

To investigate why gqlgenc is slow in your own project, run it with the measurement flags. None of the flags change the generated result.

```shell
gqlgenc -timing                    # Write the time of each stage to standard error
gqlgenc -cpuprofile cpu.out        # CPU profile (go tool pprof -http=: cpu.out)
gqlgenc -memprofile mem.out        # Memory allocation profile (go tool pprof -sample_index=alloc_space mem.out)
gqlgenc -trace trace.out           # Execution trace (go tool trace trace.out; stages appear under User-defined regions)
```

The `-timing` table shows the start time, duration, and share of the total for each stage. Nested stages (such as `bindTypes/gqlgen.Init`) are indented. Time spent waiting for `go list` does not appear in the CPU profile, so a stage whose `-timing` duration is longer than its CPU profile total is waiting on a subprocess or another goroutine.

To compare how a change to gqlgenc itself affects speed, use `BenchmarkRun` in `run_bench_test.go`. It writes a synthetic schema and queries to `testdata/bench/<size>/` (not tracked by git), runs generation, and reports the time of each stage as the `<stage>-ms/op` metric.

| Size | Object types | Queries | Notes |
|---|---:|---:|---|
| `small` | 100 | 20 | |
| `medium` | 1,000 | 200 | |
| `large` | 3,000 | 1,000 | |
| `large-all-models` | 3,000 | 1,000 | `generate.model.onlyUsed: false` |

```shell
go test -run '^$' -bench 'BenchmarkRun/medium' -benchtime 3x .
go test -run '^$' -bench 'BenchmarkRun/large$' -benchtime 1x -cpuprofile cpu.out -memprofile mem.out -trace trace.out .
```

Durations are affected by other processes running on the same machine. When comparing before and after a change, run several times under the same conditions and compare with `benchstat`.

## Comparison with genqlient

[Khan/genqlient](https://github.com/Khan/genqlient) is, like gqlgenc, a type-safe Go GraphQL client generator that takes a Query First approach. The basic design is shared: both validate queries against the schema and generate typed response types, both let you distinguish GraphQL errors and HTTP errors with `errors.As`, and both return partial data on GraphQL errors.

The main differences are as follows.

| Aspect | gqlgenc (this branch) | genqlient |
|---|---|---|
| Foundation | Based on [gqlgen](https://github.com/99designs/gqlgen). You can use modelgen, `graphql.Omittable`, and Federation support as is | Its own implementation (independent of gqlgen) |
| Schema source | Local SDL or introspection (`schema.endpoint`) | Local SDL only (fetching via introspection is [not supported](https://github.com/Khan/genqlient/issues/4)) |
| JSON handling | `encoding/json/v2` (Go 1.27 or later) | `encoding/json` (v1) |
| Execution API | Generates typed variables structs and `client.Operation[Kind, Vars, Res]` values, and executes them with the generic `Post` / `Get` / `Subscribe` methods. You can write middleware across all operations as a generic function that takes a `client.Operation` | Generates a Go function per operation (for example, `GetUser(ctx, client, ...) (*getUserResponse, error)`), and variables are passed as function arguments |
| interface / union | Does not generate Go interfaces. Generates inline fragments as pointer fields named after the type condition (named types `ParentTypeName_TypeCondition`), and decodes them by the response's `__typename` (`__typename` is injected automatically even if the query lacks it) | Generates a Go interface for each GraphQL interface and an implementation for each concrete type; shared fields are accessed through getters |
| Fragments | Always generated as exported standalone types and held as named fields (`json:"-"`) (to avoid ambiguous promotion through embedding; access with `t.<FragmentName>.<Field>`) | Generates a type per fragment and embeds it. The `flatten` directive can omit the intermediate type |
| Distinguishing null / undefined | gqlgen's `graphql.Omittable[T]` and json/v2's `omitzero` | The `optional: value / pointer / generic` setting and the `@genqlient(pointer: true, omitempty: true)` directive |
| Customizing generation | Convention over configuration. Options are minimal; type binding uses `bind` (type / package) / `@goField` | Fine-grained control with `@genqlient` comment directives (`pointer` / `alias` / `typename` / `flatten` / `struct` / `bind` / `for`, etc.) and YAML options (`casing` / `context_type` / `client_getter`, etc.) |
| Custom scalars | `bind.type` binding | `bindings` / `package_bindings` |
| File upload | Automatically turns variables containing `graphql.Upload` into a multipart request ([graphql-multipart-request-spec](https://github.com/jaydenseric/graphql-multipart-request-spec)) | Not supported |
| Type safety of operation kinds | Embeds the operation kind (query / mutation / subscription) in the `Kind` type parameter of `client.Operation`, and enforces at compile time that `Get` accepts only queries, `Post` accepts queries / mutations, and `Subscribe` accepts only subscriptions (the types prevent the GraphQL specification violation of executing a mutation over GET) | No distinction of execution methods by operation kind. GET is applied per client with `NewClientUsingGet`, and there is no compile-time check of the kind |
| subscription | Supported over WebSocket (`graphql-transport-ws`). The `Subscribe` method returns `iter.Seq2[*Res, error]` | Supported over WebSocket (`graphql-transport-ws` and others) |
| HTTP | POST (`Post`) and GET (`Get`, queries only). Negotiates `application/graphql-response+json` with the `Accept` header and transparently decompresses gzip responses | POST and GET (`NewClientUsingGet`). `application/json` only |

### Strengths of gqlgenc

- **Integration with gqlgen servers**: If your server is implemented with gqlgen, the server and client can share models, the schema, `graphql.Omittable`, and custom scalar bindings. You do not need to define types twice, and `autobind` lets you use the server-side Go types as is
- **Flexible schema sources**: Supports fetching the schema via introspection in addition to local SDL (genqlient supports only local SDL)
- **File upload**: Automatically turns variables containing `graphql.Upload` into multipart. It also detects Uploads in nested inputs and lists (genqlient does not support this)
- **Type safety of operation kinds**: Detects mismatches between `Get` / `Post` / `Subscribe` and the operation kind at compile time
- **Performance**: json/v2 streaming decoding expands responses into types without intermediate buffers or a generic reflection decoder

### Weaknesses of gqlgenc

- **Dependence on cutting-edge Go features**: Requires Go 1.27 (json/v2 and generic methods). The barrier to adoption is high in production environments that must run on a stable Go release. genqlient runs on stable Go and `encoding/json` (v1)
- **Maturity**: This branch of gqlgenc is a pre-release (`v1.0.0-alpha1`). genqlient is widely used and stable
- **Granularity of control over generated code**: gqlgenc follows "convention over configuration", and the means of finely controlling the shape of generated code are limited to `bind` (type / package) / `@goField`. genqlient can control nullability, omission of intermediate types, and so on per field with `@genqlient` directives (`pointer` / `alias` / `flatten` / `struct` / `bind` / `for` / `typename`)
- **Dependence on gqlgen**: In projects whose server is not gqlgen (another language or framework), you need to understand gqlgen's configuration format and concepts, and the dependency is pure overhead. genqlient is independent of gqlgen and self-contained
- **Handling of interfaces**: genqlient generates Go interfaces and getters for GraphQL interfaces, so you can read common fields generically without a type switch. gqlgenc's response types use wrapper structs, and some cases require branching on `__typename`

### Choosing Between Them

- **When gqlgenc fits**: Your server is implemented with gqlgen and you want to share type definitions / you can use the latest Go / you need introspection or file upload
- **When genqlient fits**: You must run on stable Go / your server is not gqlgen / you want fine-grained control over generated code with directives / you want a proven, stable tool

### Mapping genqlient Settings and Directives

This table shows how to achieve genqlient's configuration options and `@genqlient` directives in gqlgenc. Because gqlgenc follows "convention over configuration", some of genqlient's fine-grained per-query controls have no equivalent.

#### Global Settings (genqlient.yaml ↔ .gqlgenc.yml)

| genqlient | Role | How to achieve it in gqlgenc |
|---|---|---|
| `schema` | Schema files | `schema.files` (local SDL) / `schema.endpoint` (introspection) |
| `operations` | Query files | `query.files` |
| `generated` / `package` | Output path and package name | `generate.query.file` + `generate.client.file` (split into response types and client). The package is derived from the file's directory name |
| `bindings` (type → Go type) | Bind scalars/types to Go types | `bind.type.named` (`TypeName: { model: ... }`) |
| `package_bindings` | Bind all same-named types in a package at once | `bind.fragment.packages` for query fragments, `bind.type.packages` for server models (both are lists of packages) |
| `bindings.marshaler` / `unmarshaler` | Specify conversion functions for scalars | Implement `MarshalJSON` / `UnmarshalJSON` on the bound Go type |
| `optional: pointer` | Make nullables `*T` | Nullable response fields are `*T` by default (no configuration needed) |
| `optional: generic` | Distinguish undefined / null / value | Inputs are `graphql.Omittable[T]` (gqlgenc always enables this internally) |
| `optional: value` (default) | Treat nullables as zero values | Not supported (gqlgenc makes nullables `*T`) |
| `use_struct_references` | Make nested structs pointers | Not supported (gqlgenc internally fixes `struct_fields_always_pointers` to `false`) |
| `casing` (enum value naming) | Case conversion of Go names for enum values | Handled by gqlgen modelgen (no individual setting) |
| `context_type` | Replace the type of the `ctx` argument | Not supported (fixed to `context.Context`) |
| `client_getter` | Inject a function that obtains the client | Not supported (the design passes the client explicitly to `Post` / `Get` / `Subscribe`) |

#### Per-Field Control (@genqlient Directives ↔ gqlgenc)

| genqlient directive | Role | How to achieve it in gqlgenc |
|---|---|---|
| `pointer: true` | Make a field `*T` (nullable) | Schema-side `@goField(omittable: true)` / type specification in `bind.type`. Per-query specification is not possible (schema-driven) |
| `omitempty: true` | omitempty in the json tag | json/v2's `omitzero` (gqlgenc always adds it to nullable fields of models) |
| `bind: "..."` | Bind a field/fragment to a specific Go type | `@goField(type: "...")` on the schema side; on the query side, `@goFragment(type: "...")` on a fragment definition/field |
| `alias: ...` | Rename a field of the response type | Use a GraphQL alias in the query (`foo: bar`) |
| `flatten` | Omit the intermediate fragment type and embed | Fragment spreads are generated as named fields (access with `t.<FragmentName>.<Field>`)|
| `struct: true` | Generate an anonymous struct instead of a named type | Not supported (the generation scheme is fixed by convention) |
| `typename: "..."` | Specify the Go name of a generated type | Not supported (response types are always exported and named automatically; define a Fragment for parts whose type name you want to choose yourself) |
| `for: "Type.field"` | Specify a type or field by name | Not supported. Specify the target with `@goField` in the schema |

The difference in design philosophy shows directly: genqlient controls the shape of generated code per field with `@genqlient` directives in query comments, while gqlgenc controls it in a schema-driven way with the schema's `@goField` directive and the `bind` (type / package) settings. Scalar/type binding and the null/undefined distinction map almost 1:1, but gqlgenc does not support fine-grained per-query controls such as `struct` / `typename` / `for`.

### Comparing Generated Code

The differences between the code each tool generates for the same query `query GetUser($id: ID!) { user(id: $id) { name email } }`.

genqlient generates a top-level function per operation and takes the variables as function arguments.

```go
// Internal variables struct (unexported)
type __GetUserInput struct {
	Id string `json:"id"`
}

// Response type: named by concatenating the path (GetUser + User)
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

// Top-level function per operation. The query string is embedded in the function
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

gqlgenc generates an exported `Vars` struct and an `Operation` value, and executes them with a shared generic method.

```go
// client_gen.go: exported Vars struct + Operation value (with a kind marker)
type GetUserVars struct {
	ID string `json:"id"`
}

var GetUserOp = client.Operation[client.Query, GetUserVars, domain.GetUser]{
	Name:     "GetUser",
	Document: domain.GetUserDocument,
}
```

```go
// query_gen.go: the query string is a constant, and response types use underscore-separated names
const GetUserDocument = `query GetUser($id: ID!) { user(id: $id) { name email } }`

type GetUser_User struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Getters are nil-safe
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
// Execution: an Operation value and a generic method. Pass the variables directly as a typed struct
res, err := c.Post(ctx, query.GetUserOp, query.GetUserVars{ID: "1"})
```

The main structural differences are as follows.

| Aspect | genqlient | gqlgenc |
|---|---|---|
| Entry point | A top-level function per operation, `GetUser(ctx, client, id)` | `<OperationName>Op` value + shared generic methods `Post` / `Get` / `Subscribe` |
| variables | Unexported `__GetUserInput` + passed as function arguments | Pass the exported `<OperationName>Vars` struct directly |
| Query string | Embedded in the function | `<OperationName>Document` constant |
| Naming of response types | Path concatenation (`GetUserUser`). Always exported | Underscore-separated (`GetUser_User`). Always exported |
| getter | Plain (`return v.X`). Always generated | nil-safe (`if t == nil { … }`). Generated only with `generate.query.getters: true` (by default not generated; access fields directly) |
| Decoding | `encoding/json` (v1) + reflection | json/v2. Generated `UnmarshalJSONFrom` for fragment types, default decoding otherwise |
| Client | `graphql.Client` interface (`MakeRequest`). Easy to mock | Pass the concrete `*client.Client` to the generic methods (test by swapping the Transport) |
| Operation kind | Expressed by function name and return value (no type constraint) | Constrained at compile time by the `Kind` type parameter of `Operation` |

With genqlient, the "functions you just call" are lined up, which makes them easy to discover, and the `graphql.Client` interface makes mocking straightforward. gqlgenc's design leans, through `Operation` values and generic methods, toward type safety of operation kinds, middleware across all operations, and fast decoding with json/v2. By default it does not generate getters; only when needed, `generate.query.getters: true` generates nil-safe getters (gqlgenc does not use getters to satisfy interfaces, so direct field access is enough by default).
