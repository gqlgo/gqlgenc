# gqlgenc

## What is gqlgenc ?

This is Go library for building GraphQL client with [gqlgen](https://github.com/99designs/gqlgen)

## Motivation

Now, if you build GraphQL api client for Go, have choice:

 - [github.com/shurcooL/graphql](https://github.com/shurcooL/graphql)
 - [github.com/machinebox/graphql](https://github.com/machinebox/graphql)

These libraries are very simple and easy to handle.
However, as I work with [gqlgen](https://github.com/99designs/gqlgen) and [graphql-code-generator](https://graphql-code-generator.com/) every day, I find out the beauty of automatic generation.
So I want to automatically generate types.

## Installation

```shell script
go get -u github.com/gqlgo/gqlgenc
```

## How to use

### Client Codes Only

gqlgenc base is gqlgen with [plugins](https://gqlgen.com/reference/plugins/). So the setting is yaml in each format.
gqlgenc can be configured using a `.gqlgenc.yml` file

Load a schema from a remote server:

```yaml
model:
  package: generated
  filename: ./models_gen.go # https://github.com/99designs/gqlgen/tree/master/plugin/modelgen
client:
  package: generated
  filename: ./client.go # Where should any generated client go?
models:
  Int:
    model: github.com/99designs/gqlgen/graphql.Int64
  Date:
    model: github.com/99designs/gqlgen/graphql.Time
federation: # Add this if your schema includes Apollo Federation related directives
  version: 2
endpoint:
  url: https://api.annict.com/graphql # Where do you want to send your request?
  headers: # If you need header for getting introspection query, set it
    Authorization: "Bearer ${ANNICT_KEY}" # support environment variables
query:
  - "./query/*.graphql" # Where are all the query files located?
generate:
  clientInterfaceName: "GithubGraphQLClient" # Determine the name of the generated client interface
  structFieldsAlwaysPointers: true # Always use pointers for struct fields (default: true)  [same as gqlgen](https://github.com/99designs/gqlgen/blob/e1ef86e795e738654c98553b325a248c02c8c2f8/docs/content/config.md?plain=1#L73)
```

Load a schema from a local file:

```yaml
model:
  package: generated
  filename: ./models_gen.go # https://github.com/99designs/gqlgen/tree/master/plugin/modelgen
client:
  package: generated
  filename: ./client.go # Where should any generated client go?
models:
  Int:
    model: github.com/99designs/gqlgen/graphql.Int64
  Date:
    model: github.com/99designs/gqlgen/graphql.Time
federation: # Add this if your schema includes Apollo Federation related directives
  version: 2
schema:
  - "schema/**/*.graphql" # Where are all the schema files located?
query:
  - "./query/*.graphql" # Where are all the query files located?
generate:
  clientInterfaceName: "GithubGraphQLClient" # Determine the name of the generated client interface
  structFieldsAlwaysPointers: true # Optional: Always use pointers for struct fields (default: true). [same as gqlgen](https://github.com/99designs/gqlgen/blob/e1ef86e795e738654c98553b325a248c02c8c2f8/docs/content/config.md?plain=1#L73)
  onlyUsedModels: true # Optional: Only generate used models
  includeDescriptionsInQuery: false # Optional: Keep the descriptions written in query files in the query sent to the server (default: false)
  enableGetters: true # Optional: Generate a nil-safe getter for every field of the fragment and response types (default: true)
  getterPointerReturn: named # Optional: Which getters return a pointer to the field: "named" (default) or "generated"
  enableClientJsonOmitemptyTag: true # Optional: Controls whether the "omitempty" option is added to JSON tags (default: true)
  enableModelJsonOmitemptyTag: true # Optional: Overrides enableClientJsonOmitemptyTag for generated models; needs model:
  enableModelJsonOmitzeroTag: false # Optional: Overrides enableClientJsonOmitzeroTag for generated models; needs model:
```

`enableModelJsonOmitemptyTag` and `enableModelJsonOmitzeroTag` apply only when
`model:` is set, because models are generated only then. When a model key is
omitted, it falls back to the matching client key (`omitempty` defaults to true
and `omitzero` to false). Client struct tags always follow the client keys.

Execute the following command on same directory for .gqlgenc.yml

```shell script
gqlgenc
```

or if you want to specify a different directory where .gqlgenc.yml file resides
(e.g. in this example the directory is *schemas*):

```shell script
gqlgenc -c schemas
```

`-c` is the shorthand of `--configdir`. The config file is searched in the
directory and then in its parents, and gqlgenc changes into its directory
before reading it, so every relative path in a config (`schema`, `query`,
`model.filename`, `client.filename`, relative import paths in `autobind` and
`models`) is relative to the config file. Up to v0.40.x they were relative to
the directory gqlgenc was started in.

#### Several configs in one process

`-c` can be repeated. The configs are generated in the given order in one
process, and the packages named in `autobind` and `models` are loaded and
type checked once for the whole run instead of once per config:

```shell script
gqlgenc -c clients/orders -c clients/products -c clients/customers
```

- The configs are processed one after another. To use more cores, run one
  process per group of configs, for example with `xargs -P`.
- The configs must belong to the same Go module, because the cache is keyed
  by import path.
- A package named in `autobind` or `models` must not import the output of
  another config of the same run; only the output packages themselves are
  dropped from the cache when they are rewritten.
- Errors are reported as `<configdir>: <error>`.
- Put configs of one schema in one process. gqlgen keeps the Go names it has
  chosen for GraphQL names for the whole process, so with different schemas a
  GraphQL name whose Go name is already taken (`Foo_Bar` after `FooBar`) gets
  a suffix (`FooBar0`) that a separate run would not add.
- A config may bind the output of an earlier config in the same run.

### Client-only configuration (all types autobound)

`model:` is optional when every variable type, enum, and custom scalar used by
the queries is bound with `autobind` or `models`. Input types nested inside a
bound input type do not need a binding of their own. gqlgenc then writes only the
client.

```yaml
client:
  package: generated
  filename: ./client_gen.go
autobind:
  - github.com/example/project/domain
schema:
  - "schema/**/*.graphql"
query:
  - "./query/*.graphql"
```

### Response types in another file or package

`response:` writes the fragments, the operation responses and the types nested
in them to a file of their own. `client.filename` then holds the client, its
methods and the query documents only.

```yaml
client:
  package: client
  filename: ./client/client_gen.go
response: # optional
  package: domain
  filename: ./domain/response_gen.go
autobind:
  - github.com/example/project/domain
schema:
  - "schema/**/*.graphql"
query:
  - "./query/*.graphql"
```

Use it when code in another package has to take a generated type and cannot
import the client package, for example a `domain` package that the client
already imports through `autobind`. With the response types written into
`domain`, a constructor there takes `*OrderFragment` directly, and the client
returns `*domain.GetOrder`.

- Without `response:` everything is written to `client.filename`, as before.
- The package may be the client package; the types are then only moved to
  another file.
- The package must not import the client package, because the client imports
  it for the response types. gqlgenc reports the chain of imports.
- The package must not already declare a type with the name of a response
  type. gqlgenc reports the names instead of renaming them: rename the
  fragment or the operation, or the declaration.

### With gqlgen

Do this when creating a server and client for Go.
You create your own entrypoint for gqlgen.
This use case is very useful for testing your server.


```go
package main

import (
	"fmt"
	"os"

	"github.com/gqlgo/gqlgenc/clientgenv2"

	"github.com/99designs/gqlgen/api"
	"github.com/99designs/gqlgen/codegen/config"
)

func main() {
	cfg, err := config.LoadConfigFromDefaultLocations()
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed to load config", err.Error())
		os.Exit(2)
	}
	queries := []string{"client.query", "fragemt.query"}
	clientPackage := config.PackageConfig{
		Filename: "./client.go",
		Package:  "gen",
	}

	clientPlugin := clientgenv2.New(queries, clientPackage, nil)
	err = api.Generate(cfg,
		api.AddPlugin(clientPlugin),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(3)
	}
}
```

## Development

Tool versions are managed with [mise](https://mise.jdx.dev/) and pinned in `.mise.toml` / `mise.lock`.
Activate mise in your shell (`mise activate`, see the [getting started guide](https://mise.jdx.dev/getting-started.html)) or prefix commands with `mise exec --` so the pinned binaries are on `PATH`.

```shell script
mise install
make fmt
make lint
make test
```

## Documents

- [How to configure gqlgen using gqlgen.yml](https://gqlgen.com/config/)
- [How to write plugins for gqlgen](https://gqlgen.com/reference/plugins/)


## Comments

### Japanese Comments
These codes have Japanese comments. Replace with English.

### Descriptions in query files

A description on an operation becomes the doc comment of its generated client method, and a description on a fragment becomes the doc comment of its generated type. Descriptions on variables are accepted and ignored.

```graphql
"""
GetItem fetches one item.
"""
query GetItem($id: ID!) {
  item(id: $id) { id }
}
```

By default, descriptions are not part of the query sent to the server, so they are safe to use with servers that do not accept descriptions on executable definitions. Set `generate.includeDescriptionsInQuery: true` to send them, for a server that accepts them and uses them, for example in its logs or traces.

### Encoding of request variables

`clientv2` encodes request bodies with `encoding/json/v2` configured with `encoding/json` v1 semantics, plus the gqlgen conventions: values implementing `graphql.ContextMarshaler` or `graphql.Marshaler` are encoded with `MarshalGQLContext` / `MarshalGQL`, which take precedence over `json.Marshaler` and `encoding.TextMarshaler`. A nil value of such a type (a nil pointer, or a nil named slice, map or interface such as `type IDs []string`) is encoded as `null` without calling the method, so an optional list variable left nil reaches the server as `null` rather than `[]`; `Options.EncodeNilSliceAsEmptyArray` calls the method on nil slices instead. This also applies to a non-nil pointer to a nil slice or map (`&IDs(nil)`), which before v0.41.0 called the method and produced `[]`. Everything else is encoded exactly as `encoding/json` would encode it.

Before v0.40.0, `clientv2` used its own reflect-based encoder. Its output differs from the current one in the following ways, so upgrading is a breaking change if you relied on them:

- `[]byte` and other byte slices are encoded as base64 strings, not as arrays of numbers. Use `[]int` or a type implementing `MarshalGQL` if the server expects an array.
- Fields of embedded structs are flattened into the parent object instead of being nested under the type name.
- Struct fields are emitted in declaration order instead of alphabetical order. The JSON is equivalent, but byte-for-byte comparisons of the encoded output need updating.

### Variables with a default value

A variable with a default value is optional in the generated method, also when its type is non-null.
When the argument is nil, the variable is left out of the request and the server applies the default value.
A nil argument for a variable without a default value is sent as `null`.

```graphql
query Items($first: Int! = 10, $status: Status) { ... }
```

```go
client.Items(ctx, nil, nil) // variables: {"status": null}; the server uses first = 10
```
### Fields with `@skip` or `@include`

A server leaves a field with `@skip` or `@include` out of the response when the condition says so, also when the field is non-null.
The generated field therefore has the Go type of a nullable field: a non-null `name: String!` selected as `name @include(if: $withName)` becomes `*string`, and is nil when the server left it out.

A field selected more than once keeps its non-null type when one of the selections has neither directive.
The fields inside a fragment spread or an inline fragment that carries the directive keep their own types and have the zero value when left out.

### Getters

Every field of the generated fragment and response types has a getter that is safe to call on a nil receiver, so calls can be chained without nil checks:

```go
name := res.GetUser().GetProfile().GetName()
```

These getters are a large part of the generated code. Set `generate.enableGetters: false` to leave them out.
The getters that convert a type to the type of a fragment it spreads (`GetUserFragment()`) are generated either way.

By default, the getter of a field whose Go type is a named type returns a pointer to the field, also for an enum, an ID or a bound scalar, so the caller has to dereference it.
Set `generate.getterPointerReturn: generated` to return a pointer only for a generated struct, the only types with getters to chain, and the value for every other type:

```go
// getterPointerReturn: named (default)
func (t *User) GetStatus() *Status
func (t *User) GetCreatedAt() *time.Time
func (t *User) GetProfile() *User_Profile

// getterPointerReturn: generated
func (t *User) GetStatus() Status
func (t *User) GetCreatedAt() time.Time
func (t *User) GetProfile() *User_Profile
```

A nullable field is a pointer in both cases, and so is a non-null object field unless `structFieldsAlwaysPointers` is false.

### Subscription

This client does not support subscription. If you need a subscription, please create an issue or pull request.

A `subscription` operation in a query file is an error at generation time, because a generated method sends one HTTP POST and cannot receive a stream of events.
With `generate.client: false`, no method is generated and the response types of a subscription are generated like those of a query.

### Pre-conditions

[clientgenv2](https://github.com/gqlgo/gqlgenc/tree/master/clientgenv2) is created based on [modelgen](https://github.com/99designs/gqlgen/tree/master/plugin/modelgen). So if you don't have a modelgen, it may be a mysterious move.
