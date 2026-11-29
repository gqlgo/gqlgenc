package modelgen

import (
	"maps"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/99designs/gqlgen/plugin/modelgen"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

func TestMutateHook(t *testing.T) {
	t.Parallel()

	schema := gqlparser.MustLoadSchema(&ast.Source{Input: `
type Query {
	used: UsedObject
}

input UsedInput {
	a: String
}

input UnusedInput {
	b: String
}

enum UsedEnum {
	A
}

enum UnusedEnum {
	B
}

type UsedObject {
	c: String
}
`})

	type args struct {
		usedTypes map[string]bool
		build     *modelgen.ModelBuild
	}

	type want struct {
		models     []string
		enums      []string
		interfaces []*modelgen.Interface
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// The client refers only to Input and Enum, so only the used Input and Enum types
			// are generated, and Object and Interface are not
			name: "generates only the used Input and Enum types, not Object or Interface",
			args: args{
				usedTypes: map[string]bool{"UsedInput": true, "UsedEnum": true},
				build: &modelgen.ModelBuild{
					Models: []*modelgen.Object{
						{Name: "UsedInput"},
						{Name: "UnusedInput"},
						{Name: "UsedObject"},
					},
					Enums: []*modelgen.Enum{
						{Name: "UsedEnum"},
						{Name: "UnusedEnum"},
					},
					Interfaces: []*modelgen.Interface{
						{Name: "SomeInterface"},
					},
				},
			},
			want: want{
				models:     []string{"UsedInput"},
				enums:      []string{"UsedEnum"},
				interfaces: nil,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := mutateHook(schema, tt.args.usedTypes)(tt.args.build)

			var models []string
			for _, model := range got.Models {
				models = append(models, model.Name)
			}

			var enums []string
			for _, enum := range got.Enums {
				enums = append(enums, enum.Name)
			}

			if diff := cmp.Diff(tt.want.models, models); diff != "" {
				t.Errorf("models diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.enums, enums); diff != "" {
				t.Errorf("enums diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.interfaces, got.Interfaces); diff != "" {
				t.Errorf("interfaces diff(-want +got): %s", diff)
			}
		})
	}
}

func TestSchemaForModels(t *testing.T) {
	t.Parallel()

	type args struct {
		schema    string
		usedTypes map[string]bool
	}

	type want struct {
		// types are the names of the types in the copy that are written in the schema (not built-in)
		types []string
		// originalTypes are the names of the types written in the schema that the original schema has after copying
		originalTypes []string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Keeps only the types an Input field can refer to (Input, Enum, scalar)
			name: "keeps only Input, Enum and scalar types and removes Object, Interface and Union",
			args: args{
				schema: `
scalar Time

enum Status {
	ACTIVE
}

input UserFilter {
	status: Status
	since: Time
}

interface Node {
	id: ID!
}

type User implements Node {
	id: ID!
}

union SearchResult = User

type Query {
	users(filter: UserFilter): [User!]!
	search: [SearchResult!]!
}
`,
			},
			want: want{
				types:         []string{"Status", "Time", "UserFilter"},
				originalTypes: []string{"Node", "Query", "SearchResult", "Status", "Time", "User", "UserFilter"},
			},
		},
		{
			// When usedTypes is provided, unused Input and Enum types are excluded while scalars remain available
			name: "narrows Input and Enum types to usedTypes when usedTypes is given",
			args: args{
				schema: `
scalar Time

enum UsedStatus {
	ACTIVE
}

enum UnusedStatus {
	ARCHIVED
}

input UsedFilter {
	status: UsedStatus
}

input UnusedFilter {
	status: UnusedStatus
}

type Query {
	ping: String!
}
`,
				usedTypes: map[string]bool{"UsedFilter": true, "UsedStatus": true},
			},
			want: want{
				types:         []string{"Time", "UsedFilter", "UsedStatus"},
				originalTypes: []string{"Query", "Time", "UnusedFilter", "UnusedStatus", "UsedFilter", "UsedStatus"},
			},
		},
		{
			// Boundary: no types to keep
			name: "keeps none of the types written in the schema when there are no Input, Enum or scalar types",
			args: args{
				schema: `
type Query {
	ping: String!
}
`,
			},
			want: want{
				types:         nil,
				originalTypes: []string{"Query"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			schema := gqlparser.MustLoadSchema(&ast.Source{Input: tt.args.schema})

			var got *ast.Schema
			if tt.args.usedTypes == nil {
				got = schemaForModels(schema)
			} else {
				got = schemaForUsedModels(schema, tt.args.usedTypes)
			}

			if diff := cmp.Diff(tt.want.types, userDefinedTypeNames(got)); diff != "" {
				t.Errorf("types diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.originalTypes, userDefinedTypeNames(schema)); diff != "" {
				t.Errorf("original types diff(-want +got): %s", diff)
			}
		})
	}
}

// userDefinedTypeNames returns the names of the non-built-in types in schema, sorted by name.
func userDefinedTypeNames(schema *ast.Schema) []string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(schema.Types)) {
		if !schema.Types[name].BuiltIn {
			names = append(names, name)
		}
	}

	return names
}
