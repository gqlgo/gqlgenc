package querygen

import (
	"go/types"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Yamashou/gqlgenc/v3/codegen"
	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
)

func TestGenCode(t *testing.T) {
	t.Parallel()

	// namedType builds a named type that belongs to no package (a type in the same package as the generated file)
	namedType := func(name string) *types.Named {
		return types.NewNamed(types.NewTypeName(0, nil, name, nil), types.NewStruct(nil, nil), nil)
	}

	type args struct {
		responseType    *codegen.ResponseType
		generateGetters bool
	}

	type want struct {
		code string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Letting go/types write the struct gives "json:\"id\"", which is hard to read and search (gqlgo/gqlgenc#326)
			name: "for a type without fragments, writes only the type declaration with tags as raw strings",
			args: args{
				responseType: &codegen.ResponseType{
					Name: "GetUser_User",
					Fields: codegen.Fields{
						{Name: "id", Type: types.Typ[types.String], TypeKind: codegen.Scalar},
						{Name: "name", Type: types.NewPointer(types.Typ[types.String]), TypeKind: codegen.Scalar},
						{Name: "profile", Type: types.NewPointer(namedType("GetUser_User_Profile")), TypeKind: codegen.Object},
					},
				},
				generateGetters: false,
			},
			want: want{
				code: "type GetUser_User struct {\n" +
					"\tID      string                `json:\"id\"`\n" +
					"\tName    *string               `json:\"name\"`\n" +
					"\tProfile *GetUser_User_Profile `json:\"profile\"`\n" +
					"}\n",
			},
		},
		{
			// go/types writes an empty interface as interface{}. It is written as any instead
			name: "writes an empty interface as any",
			args: args{
				responseType: &codegen.ResponseType{
					Name: "GetItem_Item",
					Fields: codegen.Fields{
						{Name: "values", Type: types.NewPointer(types.NewSlice(types.NewPointer(types.NewInterfaceType(nil, nil)))), TypeKind: codegen.Scalar},
					},
				},
				generateGetters: false,
			},
			want: want{
				code: "type GetItem_Item struct {\n" +
					"\tValues *[]*any `json:\"values\"`\n" +
					"}\n",
			},
		},
		{
			// Fragment spreads become json:"-" fields, decoded from the same JSON object
			name: "a type with fragment spreads decodes into plain and the fragment types",
			args: args{
				responseType: &codegen.ResponseType{
					Name: "GetUser_User",
					Fields: codegen.Fields{
						{Name: "UserFragment", Type: namedType("UserFragment"), TypeKind: codegen.FragmentSpread},
						{Name: "id", Type: types.Typ[types.String], TypeKind: codegen.Scalar},
					},
				},
				generateGetters: false,
			},
			want: want{
				code: "type GetUser_User struct {\n" +
					"\tUserFragment UserFragment `json:\"-\"`\n" +
					"\tID           string       `json:\"id\"`\n" +
					"}\n\n" +
					"func (t *GetUser_User) UnmarshalJSONFrom(dec *jsontext.Decoder) error {\n" +
					"\tdata, err := dec.ReadValue()\n" +
					"\tif err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\ttype plain GetUser_User\n" +
					"\tif err := json.Unmarshal(data, (*plain)(t)); err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\tif err := json.Unmarshal(data, &t.UserFragment); err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\treturn nil\n" +
					"}\n" +
					"func (t *GetUser_User) MarshalJSONTo(enc *jsontext.Encoder) error {\n" +
					"\tmerged := map[string]jsontext.Value{}\n" +
					"\ttype plain GetUser_User\n" +
					"\tif err := client.MergeJSONObject(merged, (*plain)(t)); err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\tif err := client.MergeJSONObject(merged, &t.UserFragment); err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\treturn json.MarshalEncode(enc, merged, json.Deterministic(true))\n" +
					"}\n",
			},
		},
		{
			// __typename is returned as the name of the concrete type, so the interface Node is decoded in the cases
			// of the concrete types implementing it. The Go field name is HTTPError, but the case uses the GraphQL type name HttpError
			name: "a type with inline fragments decodes the branches in the cases of the concrete types __typename satisfies",
			args: args{
				responseType: &codegen.ResponseType{
					Name: "Files_Files",
					Fields: codegen.Fields{
						{Name: "HttpError", Type: types.NewPointer(namedType("Files_Files_HTTPError")), TypeKind: codegen.InlineFragment, PossibleTypes: []string{"HttpError"}},
						{Name: "Node", Type: types.NewPointer(namedType("Files_Files_Node")), TypeKind: codegen.InlineFragment, PossibleTypes: []string{"Document", "Image"}},
						{Name: "__typename", Type: types.Typ[types.String], TypeKind: codegen.Scalar},
					},
				},
				generateGetters: false,
			},
			want: want{
				code: "type Files_Files struct {\n" +
					"\tHTTPError *Files_Files_HTTPError `json:\"-\"`\n" +
					"\tNode      *Files_Files_Node      `json:\"-\"`\n" +
					"\tTypename  string                 `json:\"__typename\"`\n" +
					"}\n\n" +
					"func (t *Files_Files) UnmarshalJSONFrom(dec *jsontext.Decoder) error {\n" +
					"\tdata, err := dec.ReadValue()\n" +
					"\tif err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\ttype plain Files_Files\n" +
					"\tif err := json.Unmarshal(data, (*plain)(t)); err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\tswitch t.Typename {\n" +
					"\tcase \"HttpError\":\n" +
					"\t\tt.HTTPError = &Files_Files_HTTPError{}\n" +
					"\t\tif err := json.Unmarshal(data, t.HTTPError); err != nil {\n" +
					"\t\t\treturn err\n" +
					"\t\t}\n" +
					"\tcase \"Document\", \"Image\":\n" +
					"\t\tt.Node = &Files_Files_Node{}\n" +
					"\t\tif err := json.Unmarshal(data, t.Node); err != nil {\n" +
					"\t\t\treturn err\n" +
					"\t\t}\n" +
					"\t}\n" +
					"\treturn nil\n" +
					"}\n" +
					"func (t *Files_Files) MarshalJSONTo(enc *jsontext.Encoder) error {\n" +
					"\tmerged := map[string]jsontext.Value{}\n" +
					"\ttype plain Files_Files\n" +
					"\tif err := client.MergeJSONObject(merged, (*plain)(t)); err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\tif t.HTTPError != nil {\n" +
					"\t\tif err := client.MergeJSONObject(merged, t.HTTPError); err != nil {\n" +
					"\t\t\treturn err\n" +
					"\t\t}\n" +
					"\t}\n" +
					"\tif t.Node != nil {\n" +
					"\t\tif err := client.MergeJSONObject(merged, t.Node); err != nil {\n" +
					"\t\t\treturn err\n" +
					"\t\t}\n" +
					"\t}\n" +
					"\treturn json.MarshalEncode(enc, merged, json.Deterministic(true))\n" +
					"}\n",
			},
		},
		{
			// json/v2 rejects structs with no fields that can be JSON, so plain is not used
			name: "a type with only fragments does not go through plain",
			args: args{
				responseType: &codegen.ResponseType{
					Name: "UserFragment",
					Fields: codegen.Fields{
						{Name: "ProfileFragment", Type: namedType("ProfileFragment"), TypeKind: codegen.FragmentSpread},
					},
				},
				generateGetters: false,
			},
			want: want{
				code: "type UserFragment struct {\n" +
					"\tProfileFragment ProfileFragment `json:\"-\"`\n" +
					"}\n\n" +
					"func (t *UserFragment) UnmarshalJSONFrom(dec *jsontext.Decoder) error {\n" +
					"\tdata, err := dec.ReadValue()\n" +
					"\tif err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\tif err := json.Unmarshal(data, &t.ProfileFragment); err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\treturn nil\n" +
					"}\n" +
					"func (t *UserFragment) MarshalJSONTo(enc *jsontext.Encoder) error {\n" +
					"\tmerged := map[string]jsontext.Value{}\n" +
					"\tif err := client.MergeJSONObject(merged, &t.ProfileFragment); err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\treturn json.MarshalEncode(enc, merged, json.Deterministic(true))\n" +
					"}\n",
			},
		},
		{
			// A type condition on an interface with no implementing types is filled for no __typename
			name: "writes no switch when there are only inline fragments satisfied by no concrete type",
			args: args{
				responseType: &codegen.ResponseType{
					Name: "GetNode_Node",
					Fields: codegen.Fields{
						{Name: "Draft", Type: types.NewPointer(namedType("GetNode_Node_Draft")), TypeKind: codegen.InlineFragment, PossibleTypes: nil},
					},
				},
				generateGetters: false,
			},
			want: want{
				code: "type GetNode_Node struct {\n" +
					"\tDraft *GetNode_Node_Draft `json:\"-\"`\n" +
					"}\n\n" +
					"func (t *GetNode_Node) UnmarshalJSONFrom(dec *jsontext.Decoder) error {\n" +
					"\tdata, err := dec.ReadValue()\n" +
					"\tif err != nil {\n" +
					"\t\treturn err\n" +
					"\t}\n" +
					"\treturn nil\n" +
					"}\n" +
					"func (t *GetNode_Node) MarshalJSONTo(enc *jsontext.Encoder) error {\n" +
					"\tmerged := map[string]jsontext.Value{}\n" +
					"\tif t.Draft != nil {\n" +
					"\t\tif err := client.MergeJSONObject(merged, t.Draft); err != nil {\n" +
					"\t\t\treturn err\n" +
					"\t\t}\n" +
					"\t}\n" +
					"\treturn json.MarshalEncode(enc, merged, json.Deterministic(true))\n" +
					"}\n",
			},
		},
		{
			// Scalars, named scalars and pointers are returned as values
			name: "writes a getter returning the field value for each non-struct field when generateGetters is true",
			args: args{
				responseType: &codegen.ResponseType{
					Name: "GetUser_User",
					Fields: codegen.Fields{
						{Name: "id", Type: types.NewNamed(types.NewTypeName(0, nil, "UserID", nil), types.Typ[types.String], nil), TypeKind: codegen.Scalar},
						{Name: "name", Type: types.NewPointer(types.Typ[types.String]), TypeKind: codegen.Scalar},
					},
				},
				generateGetters: true,
			},
			want: want{
				code: "type GetUser_User struct {\n" +
					"\tID   UserID  `json:\"id\"`\n" +
					"\tName *string `json:\"name\"`\n" +
					"}\n\n" +
					"func (t *GetUser_User) GetID() UserID {\n" +
					"\tif t == nil {\n" +
					"\t\tt = &GetUser_User{}\n" +
					"\t}\n" +
					"\treturn t.ID\n" +
					"}\n" +
					"func (t *GetUser_User) GetName() *string {\n" +
					"\tif t == nil {\n" +
					"\t\tt = &GetUser_User{}\n" +
					"\t}\n" +
					"\treturn t.Name\n" +
					"}\n",
			},
		},
		{
			// A struct value returned from a getter is not addressable, so its pointer-receiver getters could not be
			// chained. Struct fields are returned as pointers to the field
			name: "writes a getter returning a pointer to the field for each struct field when generateGetters is true",
			args: args{
				responseType: &codegen.ResponseType{
					Name: "GetUser_User",
					Fields: codegen.Fields{
						{Name: "address", Type: namedType("GetUser_User_Address"), TypeKind: codegen.Object},
					},
				},
				generateGetters: true,
			},
			want: want{
				code: "type GetUser_User struct {\n" +
					"\tAddress GetUser_User_Address `json:\"address\"`\n" +
					"}\n\n" +
					"func (t *GetUser_User) GetAddress() *GetUser_User_Address {\n" +
					"\tif t == nil {\n" +
					"\t\tt = &GetUser_User{}\n" +
					"\t}\n" +
					"\treturn &t.Address\n" +
					"}\n",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := genCode(tt.args.responseType, tt.args.generateGetters, gosrc.NewImports("example.com/shop/gen"))

			if diff := cmp.Diff(tt.want.code, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}

func TestTypenameCases(t *testing.T) {
	t.Parallel()

	// inlineFragment builds an inline fragment whose type condition typeCondition is satisfied by the concrete types possibleTypes
	inlineFragment := func(typeCondition string, possibleTypes ...string) *codegen.Field {
		return &codegen.Field{Name: typeCondition, Type: nil, TypeKind: codegen.InlineFragment, PossibleTypes: possibleTypes}
	}

	type args struct {
		inlineFragments []*codegen.Field
	}

	type want struct {
		cases []typenameCase
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// For a type condition on an Object type, the name of the type condition is the __typename as is
			name: "type conditions on Object types give one case per type",
			args: args{
				inlineFragments: []*codegen.Field{
					inlineFragment("Document", "Document"),
					inlineFragment("Image", "Image"),
				},
			},
			want: want{
				cases: []typenameCase{
					{Typenames: []string{"Document"}, Fragments: []*codegen.Field{inlineFragment("Document", "Document")}},
					{Typenames: []string{"Image"}, Fragments: []*codegen.Field{inlineFragment("Image", "Image")}},
				},
			},
		},
		{
			// __typename is the name of a concrete type, so it never matches a case with the interface name (gqlgo/gqlgenc#325).
			// Concrete types that decode the same combination of branches are merged into one case
			name: "a type condition on an interface merges the implementing concrete types into one case",
			args: args{
				inlineFragments: []*codegen.Field{
					inlineFragment("Node", "Document", "Image"),
				},
			},
			want: want{
				cases: []typenameCase{
					{Typenames: []string{"Document", "Image"}, Fragments: []*codegen.Field{inlineFragment("Node", "Document", "Image")}},
				},
			},
		},
		{
			// The "joins an existing case that is not the first" case of Lean's case_fragments_eq. Item skips the
			// Document case and joins the Image case, which decodes the same combination (only Node)
			name: "concrete types with the same combination are merged into a case that is not the first",
			args: args{
				inlineFragments: []*codegen.Field{
					inlineFragment("Document", "Document"),
					inlineFragment("Node", "Image", "Item"),
				},
			},
			want: want{
				cases: []typenameCase{
					{Typenames: []string{"Document"}, Fragments: []*codegen.Field{inlineFragment("Document", "Document")}},
					{Typenames: []string{"Image", "Item"}, Fragments: []*codegen.Field{inlineFragment("Node", "Image", "Item")}},
				},
			},
		},
		{
			// Document satisfies the three type conditions Document, File and Node, Image only File and Node,
			// and Item only Node
			name: "when one concrete type satisfies several type conditions, its case gets all matching branches",
			args: args{
				inlineFragments: []*codegen.Field{
					inlineFragment("Document", "Document"),
					inlineFragment("File", "Document", "Image"),
					inlineFragment("Node", "Document", "Image", "Item"),
				},
			},
			want: want{
				cases: []typenameCase{
					{
						Typenames: []string{"Document"},
						Fragments: []*codegen.Field{
							inlineFragment("Document", "Document"),
							inlineFragment("File", "Document", "Image"),
							inlineFragment("Node", "Document", "Image", "Item"),
						},
					},
					{
						Typenames: []string{"Image"},
						Fragments: []*codegen.Field{
							inlineFragment("File", "Document", "Image"),
							inlineFragment("Node", "Document", "Image", "Item"),
						},
					},
					{
						Typenames: []string{"Item"},
						Fragments: []*codegen.Field{
							inlineFragment("Node", "Document", "Image", "Item"),
						},
					},
				},
			},
		},
		{
			// A type condition on an interface with no implementing types is filled for no __typename
			name: "a type condition satisfied by no concrete type goes into no case",
			args: args{
				inlineFragments: []*codegen.Field{
					inlineFragment("Draft"),
					inlineFragment("Image", "Image"),
				},
			},
			want: want{
				cases: []typenameCase{
					{Typenames: []string{"Image"}, Fragments: []*codegen.Field{inlineFragment("Image", "Image")}},
				},
			},
		},
		{
			name: "makes no cases when there are no inline fragments",
			args: args{
				inlineFragments: nil,
			},
			want: want{
				cases: []typenameCase{},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := typenameCases(tt.args.inlineFragments)

			if diff := cmp.Diff(tt.want.cases, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}
