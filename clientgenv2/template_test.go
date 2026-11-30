package clientgenv2

import (
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestReturnTypeName tests the returnTypeName function with various types.
func TestReturnTypeName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    types.Type
		nested   bool
		expected string
		wantErr  string
	}{
		{
			name:     "Basic",
			input:    types.Typ[types.String],
			nested:   false,
			expected: "string",
		},
		{
			name:     "Pointer",
			input:    types.NewPointer(types.Typ[types.Int]),
			nested:   false,
			expected: "*int",
		},
		{
			name:     "Slice",
			input:    types.NewSlice(types.Typ[types.Float64]),
			nested:   false,
			expected: "[]float64",
		},
		{
			name:     "Named",
			input:    types.NewNamed(types.NewTypeName(0, nil, "MyType", nil), nil, nil),
			nested:   false,
			expected: "*MyType",
		},
		{
			name:     "Named from the universe scope",
			input:    types.Universe.Lookup("error").Type(),
			nested:   true,
			expected: "error",
		},
		{
			name:     "Interface",
			input:    types.NewInterfaceType(nil, nil).Complete(),
			nested:   false,
			expected: "any",
		},
		{
			name:     "Map",
			input:    types.NewMap(types.Typ[types.Int], types.Typ[types.Bool]),
			nested:   false,
			expected: "map[int]bool",
		},
		{
			name:    "Unsupported",
			input:   types.NewChan(types.SendRecv, types.Typ[types.Int]),
			nested:  false,
			wantErr: "unsupported type",
		},
	}

	g := &GenGettersGenerator{
		ClientPackageName: "hoge",
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			output, err := g.returnTypeName(test.input, test.nested)
			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)

				return
			}

			require.NoError(t, err)
			require.Equal(t, test.expected, output)
		})
	}
}

// TestReturnTypeName_pointerOnlyForGeneratedStructs verifies which named types a
// getter returns as a pointer under each setting of getterPointerReturn.
func TestReturnTypeName_pointerOnlyForGeneratedStructs(t *testing.T) {
	t.Parallel()

	responsePackage := types.NewPackage("example.com/app/generated", "generated")
	otherPackage := types.NewPackage("example.com/app/domain", "domain")
	emptyStruct := types.NewStruct(nil, nil)

	generatedStruct := types.NewNamed(types.NewTypeName(0, responsePackage, "User", nil), emptyStruct, nil)
	generatedEnum := types.NewNamed(types.NewTypeName(0, responsePackage, "Status", nil), types.Typ[types.String], nil)
	boundStruct := types.NewNamed(types.NewTypeName(0, otherPackage, "Money", nil), emptyStruct, nil)
	boundString := types.NewNamed(types.NewTypeName(0, otherPackage, "ID", nil), types.Typ[types.String], nil)

	tests := []struct {
		name          string
		input         types.Type
		wantNamed     string
		wantGenerated string
	}{
		{name: "a generated struct", input: generatedStruct, wantNamed: "*User", wantGenerated: "*User"},
		{name: "an enum of the response package", input: generatedEnum, wantNamed: "*Status", wantGenerated: "Status"},
		{name: "a struct of another package", input: boundStruct, wantNamed: "*domain.Money", wantGenerated: "domain.Money"},
		{name: "a string type of another package", input: boundString, wantNamed: "*domain.ID", wantGenerated: "domain.ID"},
		{name: "a pointer to a generated struct", input: types.NewPointer(generatedStruct), wantNamed: "*User", wantGenerated: "*User"},
		{name: "a pointer to an enum", input: types.NewPointer(generatedEnum), wantNamed: "*Status", wantGenerated: "*Status"},
		{name: "a slice of generated structs", input: types.NewSlice(generatedStruct), wantNamed: "[]User", wantGenerated: "[]User"},
		{name: "a basic type", input: types.Typ[types.String], wantNamed: "string", wantGenerated: "string"},
	}

	namedGenerator := &GenGettersGenerator{
		ClientPackageName:   responsePackage.Name(),
		ResponsePackagePath: responsePackage.Path(),
	}
	generatedGenerator := &GenGettersGenerator{
		ClientPackageName:              responsePackage.Name(),
		ResponsePackagePath:            responsePackage.Path(),
		PointerOnlyForGeneratedStructs: true,
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			gotNamed, err := namedGenerator.returnTypeName(test.input, false)
			require.NoError(t, err)
			require.Equal(t, test.wantNamed, gotNamed)

			gotGenerated, err := generatedGenerator.returnTypeName(test.input, false)
			require.NoError(t, err)
			require.Equal(t, test.wantGenerated, gotGenerated)
		})
	}
}

// TestStructDef tests that struct tags are rendered as raw string literals.
func TestStructDef(t *testing.T) {
	t.Parallel()

	newField := func(name string, typ types.Type, embedded bool) *types.Var {
		return types.NewField(0, nil, name, typ, embedded)
	}
	named := types.NewNamed(types.NewTypeName(0, nil, "Fragment", nil), types.NewStruct(nil, nil), nil)
	lookupType := func(t types.Type) string { return types.TypeString(t, nil) }

	tests := []struct {
		name     string
		input    types.Type
		expected string
	}{
		{
			name: "Tags as raw string literals",
			input: types.NewStruct(
				[]*types.Var{
					newField("ID", types.Typ[types.String], false),
					newField("Items", types.NewSlice(types.NewPointer(named)), false),
				},
				[]string{`json:"id" graphql:"id"`, `json:"items" graphql:"items"`},
			),
			expected: "struct {\nID string `json:\"id\" graphql:\"id\"`\nItems []*Fragment `json:\"items\" graphql:\"items\"`\n}",
		},
		{
			name: "Tag containing a backtick keeps the quoted form",
			input: types.NewStruct(
				[]*types.Var{newField("Name", types.Typ[types.String], false)},
				[]string{"json:\"name\" doc:\"`name`\""},
			),
			expected: "struct {\nName string \"json:\\\"name\\\" doc:\\\"`name`\\\"\"\n}",
		},
		{
			name: "Embedded field and field without tag",
			input: types.NewStruct(
				[]*types.Var{
					newField("Fragment", named, true),
					newField("Count", types.Typ[types.Int], false),
				},
				nil,
			),
			expected: "struct {\nFragment\nCount int\n}",
		},
		{
			name:     "Non-struct types fall back to lookupType",
			input:    named,
			expected: "Fragment",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, test.expected, structDef(test.input, lookupType))
		})
	}
}
