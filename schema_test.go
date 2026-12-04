package main

import (
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	gqlgenconfig "github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/Yamashou/gqlgenc/v3/config"
	basicschema "github.com/Yamashou/gqlgenc/v3/testdata/integration/basic/schema"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

func TestLoadSchema(t *testing.T) {
	t.Parallel()

	// A server answering introspection. The schema is the one in testdata/integration/basic
	srv := handler.New(basicschema.NewExecutableSchema(basicschema.Config{Resolvers: &basicschema.Resolver{}}))
	srv.AddTransport(transport.POST{})
	srv.Use(extension.Introspection{})
	remote := httptest.NewServer(srv)
	t.Cleanup(remote.Close)

	type fields struct {
		// schemaFiles are the names and contents of the schema files, written to each test's temporary directory
		schemaFiles map[string]string
	}

	type args struct {
		// schemaFiles is the configuration's SchemaFiles, written as paths relative to the temporary directory
		schemaFiles       []string
		endpoint          *config.EndPointConfig
		federationVersion int
	}

	type want struct {
		// typeNames are the names of the types in the loaded schema to check
		typeNames []string
		// directiveNames are the names of the directives in the loaded schema to check
		directiveNames []string
		err            error
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name: "loads the schemas of several files as one",
			fields: fields{
				schemaFiles: map[string]string{
					"query.graphql": "type Query { todos: [Todo!]! }",
					"todo.graphql":  "type Todo { id: ID! }",
				},
			},
			args: args{
				schemaFiles: []string{"query.graphql", "todo.graphql"},
			},
			want: want{
				typeNames: []string{"Query", "Todo"},
			},
		},
		{
			// Like gqlgen's LoadSchema, an empty Query type is added to a schema without one
			name: "adds a Query type to a schema without one",
			fields: fields{
				schemaFiles: map[string]string{
					"todo.graphql": "type Todo { id: ID! }",
				},
			},
			args: args{
				schemaFiles: []string{"todo.graphql"},
			},
			want: want{
				typeNames: []string{"Query", "Todo"},
			},
		},
		{
			// With schema.federation.version, schemas that do not define federation directives such as @key
			// can still be loaded
			name: "adds the federation directives when a federation version is given",
			fields: fields{
				schemaFiles: map[string]string{
					"todo.graphql": `type Query { todo: Todo } type Todo @key(fields: "id") { id: ID! }`,
				},
			},
			args: args{
				schemaFiles:       []string{"todo.graphql"},
				federationVersion: 2,
			},
			want: want{
				typeNames:      []string{"Query", "Todo"},
				directiveNames: []string{"key"},
			},
		},
		{
			name: "federation directives are an error without a federation version",
			fields: fields{
				schemaFiles: map[string]string{
					"todo.graphql": `type Query { todo: Todo } type Todo @key(fields: "id") { id: ID! }`,
				},
			},
			args: args{
				schemaFiles: []string{"todo.graphql"},
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
		{
			name: "an error when the schema file does not exist",
			args: args{
				schemaFiles: []string{"missing.graphql"},
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
		{
			// With schema.endpoint, an introspection query is sent to the server to build the schema
			name: "fetches the schema from the server with introspection when endpoint is given",
			args: args{
				endpoint: &config.EndPointConfig{URL: remote.URL},
			},
			want: want{
				typeNames: []string{"Mutation", "Query", "Subscription"},
			},
		},
		{
			name: "an error when the endpoint server cannot be reached",
			args: args{
				endpoint: &config.EndPointConfig{URL: "http://127.0.0.1:0/graphql"},
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			for name, content := range tt.fields.schemaFiles {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatalf("failed to write %s: %v", name, err)
				}
			}
			cfg := &config.Config{Endpoint: tt.args.endpoint, FederationVersion: tt.args.federationVersion}
			for _, name := range tt.args.schemaFiles {
				cfg.SchemaFiles = append(cfg.SchemaFiles, filepath.Join(dir, name))
			}

			got, err := loadSchema(t.Context(), cfg)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			var gotTypeNames, gotDirectiveNames []string
			if got != nil {
				for _, name := range tt.want.typeNames {
					if _, ok := got.Types[name]; ok {
						gotTypeNames = append(gotTypeNames, name)
					}
				}
				for _, name := range tt.want.directiveNames {
					if _, ok := got.Directives[name]; ok {
						gotDirectiveNames = append(gotDirectiveNames, name)
					}
				}
			}
			if diff := cmp.Diff(tt.want.typeNames, gotTypeNames); diff != "" {
				t.Errorf("typeNames diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.directiveNames, gotDirectiveNames); diff != "" {
				t.Errorf("directiveNames diff(-want +got): %s", diff)
			}
		})
	}
}

func TestBindTypes(t *testing.T) {
	t.Parallel()

	const (
		stringModel = "github.com/99designs/gqlgen/graphql.String"
		timeModel   = "github.com/99designs/gqlgen/graphql.Time"
		// autobindBuiltinPkg defines a type named after the built-in scalar ID
		autobindBuiltinPkg = "github.com/Yamashou/gqlgenc/v3/testdata/autobind-builtin/domain"
	)
	// builtinIDModel is the binding gqlgen's Init() injects for ID
	builtinIDModel := []string{"github.com/99designs/gqlgen/graphql.ID", "github.com/99designs/gqlgen/graphql.IntID"}
	// workDir is the current directory, where gqlgen puts outputs given with a relative path. Its Go files declare
	// package main, so gqlgen derives the name main for it
	workDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	// newSchema builds a schema per test. bindTypes sorts Implements, so schemas are not reused
	newSchema := func() *ast.Schema {
		return gqlparser.MustLoadSchema(&ast.Source{
			Name: "schema.graphql",
			Input: `scalar Date
interface Node { id: ID! }
interface Entity { createdAt: Date! }
type User implements Node & Entity { id: ID! createdAt: Date! }
type Query { user: User }`,
		})
	}

	type args struct {
		cfg *config.Config
	}

	type want struct {
		// userImplements are the names of the interfaces User implements
		userImplements []string
		// userModel is the Go type type User is bound to
		userModel []string
		// dateModel is the Go type scalar Date is bound to
		dateModel []string
		// idModel is the Go type the built-in scalar ID is bound to
		idModel []string
		// configModels is the configuration's bind.type.named after bindTypes
		configModels map[string]string
		err          error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// modelgen does not run in a configuration that generates no models, so unbound custom scalars get the default type
			name: "sorts interfaces by name and binds unbound custom scalars to graphql.String",
			args: args{
				cfg: &config.Config{},
			},
			want: want{
				userImplements: []string{"Entity", "Node"},
				dateModel:      []string{stringModel},
				idModel:        builtinIDModel,
				configModels:   nil,
			},
		},
		{
			// gqlgen's Init() adds bindings, but the configuration values are not changed
			name: "uses the bindings of bind.type.named without rewriting the configuration values",
			args: args{
				cfg: &config.Config{
					Models: map[string]string{"Date": timeModel},
				},
			},
			want: want{
				userImplements: []string{"Entity", "Node"},
				dateModel:      []string{timeModel},
				idModel:        builtinIDModel,
				configModels:   map[string]string{"Date": timeModel},
			},
		},
		{
			// Binds to the Go type with the same name as the schema type in the bind.type.packages packages.
			// A binding in the short form "package.Type" is expanded to the form with the import path
			name: "binds to the type with the same name in bind.type.packages and expands short-form bindings",
			args: args{
				cfg: &config.Config{
					TypeAutobind: []string{"github.com/Yamashou/gqlgenc/v3/testdata/integration/basic/domain"},
					Models:       map[string]string{"Date": "domain.Email"},
				},
			},
			want: want{
				userImplements: []string{"Entity", "Node"},
				userModel:      []string{"github.com/Yamashou/gqlgenc/v3/testdata/integration/basic/domain.User"},
				dateModel:      []string{"github.com/Yamashou/gqlgenc/v3/testdata/integration/basic/domain.Email"},
				idModel:        builtinIDModel,
				configModels:   map[string]string{"Date": "domain.Email"},
			},
		},
		{
			// Like gqlgen, which runs autobind before injecting the built-in bindings, a same-named type in
			// bind.type.packages takes precedence over the built-in binding of ID
			name: "binds the built-in scalar ID to the same-named type in bind.type.packages",
			args: args{
				cfg: &config.Config{
					TypeAutobind: []string{autobindBuiltinPkg},
				},
			},
			want: want{
				userImplements: []string{"Entity", "Node"},
				dateModel:      []string{stringModel},
				idModel:        []string{autobindBuiltinPkg + ".ID"},
				configModels:   nil,
			},
		},
		{
			// The model's package name was decided at configuration load time (e.g. from the package clause of the
			// previous output), and can differ from the name gqlgen derives from the directory once the previous
			// output is moved out. The outputs gqlgen requires but gqlgenc does not use get the model's package name,
			// so Init() does not fail with "exec and model define the same import path with different package names".
			// modelgen binds the custom scalars when a model is generated, so Date is not bound here
			name: "binds types when the model package name differs from the name derived from its directory",
			args: args{
				cfg: &config.Config{
					ModelGen: config.PackageConfig{
						Filename:   filepath.ToSlash(filepath.Join(workDir, "model_gen.go")),
						Package:    "previousname",
						ImportPath: "github.com/Yamashou/gqlgenc/v3",
					},
				},
			},
			want: want{
				userImplements: []string{"Entity", "Node"},
				dateModel:      nil,
				idModel:        builtinIDModel,
				configModels:   nil,
			},
		},
		{
			// bind.type.named is an explicit binding, so autobind does not replace it
			name: "bind.type.named of ID takes precedence over the same-named type in bind.type.packages",
			args: args{
				cfg: &config.Config{
					TypeAutobind: []string{autobindBuiltinPkg},
					Models:       map[string]string{"ID": stringModel},
				},
			},
			want: want{
				userImplements: []string{"Entity", "Node"},
				dateModel:      []string{stringModel},
				idModel:        []string{stringModel},
				configModels:   map[string]string{"ID": stringModel},
			},
		},
		{
			// A nonexistent package is loaded as an empty package without types, so, like gqlgen's autobind, it is an
			// error, to avoid silently continuing generation without binding any type
			name: "an error when bind.type.packages has a nonexistent package",
			args: args{
				cfg: &config.Config{
					TypeAutobind: []string{"example.com/does/not/exist"},
				},
			},
			want: want{
				configModels: nil,
				err:          cmpopts.AnyError,
			},
		},
		{
			// bind.fragment.packages is only looked up when binding fragments, so it is checked before looking for
			// bindings, whether or not there are fragments
			name: "an error when bind.fragment.packages has a nonexistent package",
			args: args{
				cfg: &config.Config{
					FragmentAutobind: []string{"example.com/does/not/exist"},
				},
			},
			want: want{
				configModels: nil,
				err:          cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			schema := newSchema()
			cache := newPackageCache()

			got, err := bindTypes(t.Context(), tt.args.cfg, schema, cache)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			var gotUserImplements, gotUserModel, gotDateModel, gotIDModel []string
			if got != nil {
				for _, definition := range got.Schema.Implements["User"] {
					gotUserImplements = append(gotUserImplements, definition.Name)
				}
				gotUserModel = []string(got.Models["User"].Model)
				gotDateModel = []string(got.Models["Date"].Model)
				gotIDModel = []string(got.Models["ID"].Model)

				// Postcondition: the gqlgen configuration carried over to the next configuration is this one
				if cache.gqlgen != got {
					t.Errorf("cache.gqlgen = %p, want %p", cache.gqlgen, got)
				}
			}
			if diff := cmp.Diff(tt.want.userImplements, gotUserImplements); diff != "" {
				t.Errorf("userImplements diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.userModel, gotUserModel); diff != "" {
				t.Errorf("userModel diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.dateModel, gotDateModel); diff != "" {
				t.Errorf("dateModel diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.idModel, gotIDModel); diff != "" {
				t.Errorf("idModel diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.configModels, tt.args.cfg.Models); diff != "" {
				t.Errorf("configModels diff(-want +got): %s", diff)
			}
		})
	}
}

func TestBindDefaultScalars(t *testing.T) {
	t.Parallel()

	const boundModel = "github.com/example/myapp/domain.Bound"

	type fields struct {
		schema string
		models gqlgenconfig.TypeMap
	}

	type want struct {
		// models are the Go types the non-built-in scalars are bound to
		models map[string][]string
	}

	tests := []struct {
		name   string
		fields fields
		want   want
	}{
		{
			// A custom scalar without a corresponding Go type defaults to graphql.String
			name: "a custom scalar without a corresponding type defaults to graphql.String",
			fields: fields{
				schema: "type Query { f: Unbound }\nscalar Unbound",
				models: gqlgenconfig.TypeMap{},
			},
			want: want{
				models: map[string][]string{"Unbound": {"github.com/99designs/gqlgen/graphql.String"}},
			},
		},
		{
			// A scalar already bound by autobind / models: keeps its type and is not overwritten with graphql.String
			name: "an already bound custom scalar keeps its type and is not overwritten",
			fields: fields{
				schema: "type Query { f: Bound }\nscalar Bound",
				models: gqlgenconfig.TypeMap{"Bound": {Model: gqlgenconfig.StringList{boundModel}}},
			},
			want: want{
				models: map[string][]string{"Bound": {boundModel}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			schema := gqlparser.MustLoadSchema(&ast.Source{Input: tt.fields.schema})
			bindDefaultScalars(schema, tt.fields.models)

			// In production, built-in scalars (such as String) are bound first by injectBuiltins, but
			// this test calls bindDefaultScalars alone, so built-ins also become graphql.String.
			// Therefore only custom scalars are checked.
			got := make(map[string][]string)
			for _, name := range slices.Sorted(maps.Keys(tt.fields.models)) {
				if definition := schema.Types[name]; definition != nil && !definition.BuiltIn {
					got[name] = []string(tt.fields.models[name].Model)
				}
			}

			if diff := cmp.Diff(tt.want.models, got); diff != "" {
				t.Errorf("models diff(-want +got): %s", diff)
			}
		})
	}
}
