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
			// クライアントが参照するのは Input と Enum だけなので、使われている Input と Enum
			// のみを生成し、Object と Interface は生成しない
			name: "使われているInputとEnumだけ生成しObject・Interfaceは生成しない",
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
		schema string
	}

	type want struct {
		// types は、写しが持つ型のうち、スキーマに書いた型 (組み込みでない型) の名前
		types []string
		// originalTypes は、写した後の元のスキーマが持つ、スキーマに書いた型の名前
		originalTypes []string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Input 型のフィールドが参照できる型 (Input・Enum・scalar) だけを残す
			name: "Input型・Enum型・scalarだけを残しObject・Interface・Unionを除く",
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
			// 境界値: 残す型が 1 つも無い
			name: "Input型・Enum型・scalarが無ければスキーマに書いた型を1つも残さない",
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

			got := schemaForModels(schema)

			if diff := cmp.Diff(tt.want.types, userDefinedTypeNames(got)); diff != "" {
				t.Errorf("types diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.originalTypes, userDefinedTypeNames(schema)); diff != "" {
				t.Errorf("original types diff(-want +got): %s", diff)
			}
		})
	}
}

// userDefinedTypeNames は、schema の型のうち、組み込みでない型の名前を名前の順に返す。
func userDefinedTypeNames(schema *ast.Schema) []string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(schema.Types)) {
		if !schema.Types[name].BuiltIn {
			names = append(names, name)
		}
	}

	return names
}
