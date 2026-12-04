package codegen

import (
	"errors"
	gotypes "go/types"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/cmputil"
	"github.com/Yamashou/gqlgenc/v3/internal/typebind"

	"github.com/vektah/gqlparser/v2"
	graphql "github.com/vektah/gqlparser/v2/ast"
)

func TestFieldTypeName(t *testing.T) {
	t.Parallel()

	type args struct {
		parentTypeName string
		fieldName      string
	}

	type want struct {
		typeName string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Capitalizes the parent type name, converts the field name to an exported Go name and joins them
			name: "builds an exported type name from the parent type name and the field name",
			args: args{
				parentTypeName: "userOperation",
				fieldName:      "article",
			},
			want: want{
				typeName: "UserOperation_Article",
			},
		},
		{
			// Even with an empty parent type name (inline fragment), firstUpper does not panic and gives "_<Field>"
			name: "firstUpper works safely even with an empty parent type name",
			args: args{
				parentTypeName: "",
				fieldName:      "article",
			},
			want: want{
				typeName: "_Article",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := fieldTypeName(tt.args.parentTypeName, tt.args.fieldName)

			if diff := cmp.Diff(tt.want.typeName, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}

func TestGoTypeName(t *testing.T) {
	t.Parallel()

	named := gotypes.NewNamed(gotypes.NewTypeName(0, nil, "Foo", nil), gotypes.NewStruct(nil, nil), nil)

	type args struct {
		typ gotypes.Type
	}

	type want struct {
		name string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// A named type returns its type name
			name: "returns the type name for a named type",
			args: args{
				typ: named,
			},
			want: want{
				name: "Foo",
			},
		},
		{
			// A pointer type follows its element and returns the type name
			name: "returns the element's type name for a pointer type",
			args: args{
				typ: gotypes.NewPointer(named),
			},
			want: want{
				name: "Foo",
			},
		},
		{
			// A type that is neither named nor a pointer returns an empty string
			name: "returns an empty string for a type that is neither named nor a pointer",
			args: args{
				typ: gotypes.Typ[gotypes.String],
			},
			want: want{
				name: "",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := goTypeName(tt.args.typ)

			if diff := cmp.Diff(tt.want.name, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}

func TestResolveModelType(t *testing.T) {
	t.Parallel()

	type args struct {
		binder   *typebind.Binder
		models   map[string]string
		typeName string
		nonNull  bool
	}

	type want struct {
		goType string
		err    error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// In UC1 (generate.model.file not set), an unbound enum/input returns an error instead of panicking
			name: "returns an error instead of panicking for a GraphQL type without a binding",
			args: args{
				models:   map[string]string{},
				typeName: "Status",
				nonNull:  true,
			},
			want: want{
				goType: "invalid type",
				err:    cmpopts.AnyError,
			},
		},
		{
			// When the key exists but the binding is empty, it is also treated as unbound and returns an error
			name: "returns an error for a GraphQL type with an empty binding",
			args: args{
				models:   map[string]string{"Status": ""},
				typeName: "Status",
				nonNull:  false,
			},
			want: want{
				goType: "invalid type",
				err:    cmpopts.AnyError,
			},
		},
		{
			// It also returns an error when a binding exists but the binder cannot resolve the Go type it names
			// (like @goModel(model: "wrong")). With a binding name without a package separator, FindObject fails
			// without looking at pkgs, so a minimal binder (nil pkgs) reaches this safely.
			name: "returns an error when the bound Go type cannot be resolved",
			args: args{
				binder:   typebind.New(),
				models:   map[string]string{"Status": "NoPackageSeparator"},
				typeName: "Status",
				nonNull:  true,
			},
			want: want{
				goType: "invalid type",
				err:    cmpopts.AnyError,
			},
		},
		{
			// When the binding can be resolved, it returns that Go type. It is nonNull, so it is not wrapped in a pointer.
			// map[string]any is special-cased by FindType and resolves without looking at pkgs.
			name: "returns the bound type when the binding can be resolved",
			args: args{
				binder:   typebind.New(),
				models:   map[string]string{"Meta": "map[string]any"},
				typeName: "Meta",
				nonNull:  true,
			},
			want: want{
				goType: "map[string]any",
			},
		},
		{
			// When nullable, the resolved type is wrapped in a pointer.
			name: "wraps the resolved type in a pointer when nullable",
			args: args{
				binder:   typebind.New(),
				models:   map[string]string{"Meta": "map[string]any"},
				typeName: "Meta",
				nonNull:  false,
			},
			want: want{
				goType: "*map[string]any",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := resolveModelType(tt.args.binder, tt.args.models, tt.args.typeName, tt.args.nonNull)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.goType, got.String()); diff != "" {
				t.Errorf("goType diff(-want +got): %s", diff)
			}
		})
	}
}

// formatSelections renders a selection set as a one-line string. Fields are written as "alias:name" (just the
// name if the alias equals the name), @skip / @include after the name, and subselections inside braces.
func formatSelections(selectionSet graphql.SelectionSet) string {
	formatted := make([]string, 0, len(selectionSet))
	for _, selection := range selectionSet {
		var (
			text       strings.Builder
			directives graphql.DirectiveList
			children   graphql.SelectionSet
		)
		switch sel := selection.(type) {
		case *graphql.Field:
			if sel.Alias != sel.Name {
				text.WriteString(sel.Alias + ":")
			}
			text.WriteString(sel.Name)
			directives, children = sel.Directives, sel.SelectionSet
		case *graphql.InlineFragment:
			text.WriteString("...on " + sel.TypeCondition)
			directives, children = sel.Directives, sel.SelectionSet
		case *graphql.FragmentSpread:
			text.WriteString("..." + sel.Name)
			directives = sel.Directives
		}
		for _, directive := range directives {
			text.WriteString("@" + directive.Name)
		}
		if len(children) > 0 {
			text.WriteString("{" + formatSelections(children) + "}")
		}
		formatted = append(formatted, text.String())
	}

	return strings.Join(formatted, " ")
}

func TestMergeSelections(t *testing.T) {
	t.Parallel()

	schema := gqlparser.MustLoadSchema(&graphql.Source{Input: `
		type Query {
			node: Node
		}
		interface Node {
			id: ID!
			name: String!
			payload: Payload
		}
		type Item implements Node {
			id: ID!
			name: String!
			payload: Payload
			title: String!
		}
		type Comment implements Node {
			id: ID!
			name: String!
			payload: Payload
			body: String!
		}
		type Payload {
			success: Boolean!
			message: String
		}
	`})

	type args struct {
		// The selection set of the node field selected by the first operation of query is the one to merge.
		// If empty, an empty selection set is used
		query string
	}

	type want struct {
		selections string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Keeping only the later selection would drop the earlier selection's subfield (success) from the generated type (gqlgo/gqlgenc#282)
			name: "selecting the same field twice gives one selection with the subselections combined",
			args: args{
				query: `query Q { node { payload { success } payload { message } } }`,
			},
			want: want{
				selections: "payload{success message}",
			},
		},
		{
			// Response keys are aliases, so different aliases are kept as separate fields
			name: "does not merge the same field with different aliases",
			args: args{
				query: `query Q { node { first: payload { success } second: payload { message } } }`,
			},
			want: want{
				selections: "first:payload{success} second:payload{message}",
			},
		},
		{
			// A merged selection is placed where it first appeared, without changing the order of other selections
			name: "places a merged selection where it first appeared",
			args: args{
				query: `query Q { node { payload { success } name payload { message } } }`,
			},
			want: want{
				selections: "payload{success message} name",
			},
		},
		{
			// If both selections are conditional, the field is not returned when both conditions are false
			name: "stays conditional when every selection has @skip or @include",
			args: args{
				query: `query Q($x: Boolean!) { node { name @include(if: $x) name @skip(if: $x) } }`,
			},
			want: want{
				selections: "name@include",
			},
		},
		{
			// If even one selection is unconditional, the server always returns the field
			name: "is not conditional when the later selection has no condition",
			args: args{
				query: `query Q($x: Boolean!) { node { name @include(if: $x) name } }`,
			},
			want: want{
				selections: "name",
			},
		},
		{
			// Even with a later conditional selection, the earlier unconditional selection wins
			name: "is not conditional when the earlier selection has no condition",
			args: args{
				query: `query Q($x: Boolean!) { node { name name @skip(if: $x) } }`,
			},
			want: want{
				selections: "name",
			},
		},
		{
			// When $x is false, payload is returned but success is not. Unless success is made conditional,
			// it is generated as a non-null bool and a missing success is misread as false
			name: "merging conditional and unconditional selections makes the conditional selection's subfields conditional",
			args: args{
				query: `query Q($x: Boolean!) { node { payload @include(if: $x) { success } payload { message } } }`,
			},
			want: want{
				selections: "payload{success@include message}",
			},
		},
		{
			// payload is returned if either condition is true, but then the subfields of the selection with the other condition are not
			name: "merging selections with different conditions gives each subfield its selection's condition",
			args: args{
				query: `query Q($x: Boolean!) { node { payload @include(if: $x) { success } payload @skip(if: $x) { message } } }`,
			},
			want: want{
				selections: "payload@include{success@include message@skip}",
			},
		},
		{
			// With the same condition, whenever payload is returned the subfields of both selections are returned
			name: "merging selections with the same condition adds no condition to the subfields",
			args: args{
				query: `query Q($x: Boolean!) { node { payload @include(if: $x) { success } payload @include(if: $x) { message } } }`,
			},
			want: want{
				selections: "payload@include{success message}",
			},
		},
		{
			// Fields inside an inline fragment are not returned either when the selection's condition is false
			name: "an inline fragment in a conditional selection adds the condition to the fields inside it",
			args: args{
				query: `query Q($x: Boolean!) { node { payload @include(if: $x) { ... on Payload { success } } payload { message } } }`,
			},
			want: want{
				selections: "payload{...on Payload{success@include} message}",
			},
		},
		{
			// Making separate types for conditions on the same type would create the same Go type twice and lose the earlier selection
			name: "merges inline fragments on the same type into one",
			args: args{
				query: `query Q { node { ... on Item { title } ... on Comment { body } ... on Item { name } } }`,
			},
			want: want{
				selections: "...on Item{title name} ...on Comment{body}",
			},
		},
		{
			// Leaving the type condition empty would create a field and type with an empty name, giving code that does not compile
			name: "merges an inline fragment without a type condition as a condition on the outer type",
			args: args{
				query: `query Q($x: Boolean!) { node { ... { name } ... @include(if: $x) { payload { success } } ... on Node { id } } }`,
			},
			want: want{
				selections: "...on Node{name payload{success} id}",
			},
		},
		{
			// Embedding the same fragment twice would create two Go fields with the same name
			name: "keeps one spread of the same fragment",
			args: args{
				query: `query Q { node { ...NodeName name ...NodeName } } fragment NodeName on Node { name }`,
			},
			want: want{
				selections: "...NodeName name",
			},
		},
		{
			// Does not panic even on a selection set with no selections (empty)
			name: "returns an empty selection set as empty",
			args: args{
				query: ``,
			},
			want: want{
				selections: "",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var selectionSet graphql.SelectionSet
			if tt.args.query != "" {
				// Passing nil as the validation rules validates with the default rules (the same call as queryparser)
				document, errs := gqlparser.LoadQueryWithRules(schema, tt.args.query, nil)
				if errs != nil {
					t.Fatalf("failed to load query: %v", errs)
				}
				node, ok := document.Operations[0].SelectionSet[0].(*graphql.Field)
				if !ok {
					t.Fatalf("first selection of the operation is not a field: %T", document.Operations[0].SelectionSet[0])
				}
				selectionSet = node.SelectionSet
			}
			source := formatSelections(selectionSet)

			got := mergeSelections(selectionSet)

			if diff := cmp.Diff(tt.want.selections, formatSelections(got)); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}

			// The AST is also used to build the Document sent to the server, so the selection set before merging must not be modified
			if diff := cmp.Diff(source, formatSelections(selectionSet)); diff != "" {
				t.Errorf("source selection set was modified, diff(-want +got): %s", diff)
			}
		})
	}
}

func TestGoTypeGenerator_possibleTypeNames(t *testing.T) {
	t.Parallel()

	schema := gqlparser.MustLoadSchema(&graphql.Source{Input: `
		type Query {
			node: Node
		}
		interface Node {
			id: ID!
		}
		interface File implements Node {
			id: ID!
			filename: String!
		}
		type Image implements Node & File {
			id: ID!
			filename: String!
		}
		type Document implements Node & File {
			id: ID!
			filename: String!
		}
		type Item implements Node {
			id: ID!
		}
		type HttpError {
			message: String!
		}
		union SearchResult = Item | Image | HttpError
	`})

	type args struct {
		typeCondition string
		enclosing     *graphql.Definition
	}

	type want struct {
		typeNames []string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// For a type condition on an Object type, the type's name is the __typename as is
			name: "returns an Object type itself",
			args: args{
				typeCondition: "Image",
				enclosing:     schema.Types["Node"],
			},
			want: want{
				typeNames: []string{"Image"},
			},
		},
		{
			// File is an interface implementing Node, but it is never a __typename, so it is not included
			name: "returns the implementing Object types of an interface in name order",
			args: args{
				typeCondition: "Node",
				enclosing:     schema.Types["Node"],
			},
			want: want{
				typeNames: []string{"Document", "Image", "Item"},
			},
		},
		{
			// Union members are returned in name order, not in the order written in the schema
			name: "returns the members of a union in name order",
			args: args{
				typeCondition: "SearchResult",
				enclosing:     schema.Types["SearchResult"],
			},
			want: want{
				typeNames: []string{"HttpError", "Image", "Item"},
			},
		},
		{
			// ... on Node inside a field returning File can never be Item, which does not implement File
			name: "excludes types that do not implement the outer interface",
			args: args{
				typeCondition: "Node",
				enclosing:     schema.Types["File"],
			},
			want: want{
				typeNames: []string{"Document", "Image"},
			},
		},
		{
			// ... on Node inside a field returning SearchResult can never be Document, which is not a union member
			name: "excludes types that are not members of the outer union",
			args: args{
				typeCondition: "Node",
				enclosing:     schema.Types["SearchResult"],
			},
			want: want{
				typeNames: []string{"Image", "Item"},
			},
		},
		{
			// This does not happen in validated queries, but a type condition that does not overlap the outer type has no concrete types
			name: "returns empty for a type condition the outer type can never be",
			args: args{
				typeCondition: "Item",
				enclosing:     schema.Types["File"],
			},
			want: want{
				typeNames: []string{},
			},
		},
		{
			// When the outer type is unknown, the type condition alone decides
			name: "does not narrow when the outer type is nil",
			args: args{
				typeCondition: "Node",
				enclosing:     nil,
			},
			want: want{
				typeNames: []string{"Document", "Image", "Item"},
			},
		},
		{
			name: "returns nil for a type not in the schema",
			args: args{
				typeCondition: "Unknown",
				enclosing:     nil,
			},
			want: want{
				typeNames: nil,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			g := NewGoTypeGenerator(&config.Config{}, schema, nil, nil)
			got := g.possibleTypeNames(tt.args.typeCondition, tt.args.enclosing)

			if diff := cmp.Diff(tt.want.typeNames, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}

func TestGoTypeGenerator_goFieldType(t *testing.T) {
	t.Parallel()

	schema := gqlparser.MustLoadSchema(&graphql.Source{Input: `
		directive @goField(type: String) on FIELD_DEFINITION
		type Query {
			user: User
		}
		type User {
			id: ID! @goField(type: "time.Duration")
			name: String! @goField(type: "string")
			tags: [String!] @goField(type: "*[]string")
			meta: String @goField(type: "map[string]any")
			unknownPredeclared: String @goField(type: "nosuch")
			notAType: String @goField(type: "true")
			plain: String
			friend: User @goField(type: "string")
		}
	`})

	type args struct {
		fieldName    string
		selectionSet graphql.SelectionSet
	}

	type want struct {
		goType string
		ok     bool
		err    error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// A type in another package is resolved through the binder, as is, without the pointer for nullability
			name: "returns the Go type of import/path.TypeName for a leaf field",
			args: args{fieldName: "id"},
			want: want{goType: "time.Duration", ok: true},
		},
		{
			// A name without "." is a predeclared Go type
			name: "returns a predeclared Go type for a name without a package",
			args: args{fieldName: "name"},
			want: want{goType: "string", ok: true},
		},
		{
			// As in gqlgen, "*" and "[]" in the type string make a pointer and a slice, and the GraphQL list and
			// nullability are not added on top
			name: "builds pointers and slices from the type string",
			args: args{fieldName: "tags"},
			want: want{goType: "*[]string", ok: true},
		},
		{
			name: "returns map[string]any as is",
			args: args{fieldName: "meta"},
			want: want{goType: "map[string]any", ok: true},
		},
		{
			name: "records an error for a name without a package that is not a predeclared type",
			args: args{fieldName: "unknownPredeclared"},
			want: want{ok: false, err: cmpopts.AnyError},
		},
		{
			// true is a predeclared constant, not a type
			name: "records an error for a predeclared name that is not a type",
			args: args{fieldName: "notAType"},
			want: want{ok: false, err: cmpopts.AnyError},
		},
		{
			name: "does not apply to a field without @goField",
			args: args{fieldName: "plain"},
			want: want{ok: false},
		},
		{
			// A field with a selection set keeps the generated response type, because the selected fields decide its shape
			name: "does not apply to a field with a selection set",
			args: args{
				fieldName:    "friend",
				selectionSet: graphql.SelectionSet{&graphql.Field{Name: "name", Alias: "name"}},
			},
			want: want{ok: false},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			g := NewGoTypeGenerator(&config.Config{}, schema, nil, typebind.New())
			sel := &graphql.Field{
				Name:         tt.args.fieldName,
				Alias:        tt.args.fieldName,
				Definition:   schema.Types["User"].Fields.ForName(tt.args.fieldName),
				SelectionSet: tt.args.selectionSet,
			}
			got, ok := g.goFieldType(sel)

			if diff := cmp.Diff(tt.want.err, g.err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.ok, ok); diff != "" {
				t.Errorf("ok diff(-want +got): %s", diff)
			}
			gotType := ""
			if got != nil {
				gotType = got.String()
			}
			if diff := cmp.Diff(tt.want.goType, gotType); diff != "" {
				t.Errorf("goType diff(-want +got): %s", diff)
			}
		})
	}
}

func TestFields_checkGoNameCollision(t *testing.T) {
	t.Parallel()

	type fields struct {
		fields Fields
	}

	type args struct {
		parentTypeName string
	}

	type want struct {
		err error
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name: "returns nil when Go names do not overlap",
			fields: fields{
				fields: Fields{
					{Name: "id", TypeKind: Scalar},
					{Name: "Item", TypeKind: InlineFragment},
					{Name: "ItemFields", TypeKind: FragmentSpread},
				},
			},
			args: args{
				parentTypeName: "Q_Node",
			},
			want: want{
				err: nil,
			},
		},
		{
			// Selected without aliases, both become the Go field FooBar (gqlgo/gqlgenc#108)
			name: "returns an error when fields with different names get the same Go name",
			fields: fields{
				fields: Fields{
					{Name: "foo_bar", TypeKind: Scalar},
					{Name: "fooBar", TypeKind: Object},
				},
			},
			args: args{
				parentTypeName: "Q_Object",
			},
			want: want{
				err: errors.New(`field fooBar and field foo_bar in Q_Object map to the same Go field name "FooBar": add an alias to a field or rename a fragment in the query`),
			},
		},
		{
			// Item: id and ... on Item both become the Go field Item, and one is dropped from the generated type
			name: "returns an error when a field alias equals an inline fragment's type condition",
			fields: fields{
				fields: Fields{
					{Name: "Item", TypeKind: Scalar},
					{Name: "Item", TypeKind: InlineFragment},
				},
			},
			args: args{
				parentTypeName: "Q_Node",
			},
			want: want{
				err: errors.New(`field Item and inline fragment on Item in Q_Node map to the same Go field name "Item": add an alias to a field or rename a fragment in the query`),
			},
		},
		{
			// ...Item and ... on Item both become the Go field Item, and one is dropped from the generated type
			name: "returns an error when a fragment name equals an inline fragment's type condition",
			fields: fields{
				fields: Fields{
					{Name: "Item", TypeKind: InlineFragment},
					{Name: "Item", TypeKind: FragmentSpread},
				},
			},
			args: args{
				parentTypeName: "Q_Node",
			},
			want: want{
				err: errors.New(`fragment spread Item and inline fragment on Item in Q_Node map to the same Go field name "Item": add an alias to a field or rename a fragment in the query`),
			},
		},
		{
			// Two fragments bound to the same Go type decode the same type from the same data, so they may be merged into one
			name: "selections of the same kind with the same name do not collide",
			fields: fields{
				fields: Fields{
					{Name: "User", TypeKind: FragmentSpread},
					{Name: "User", TypeKind: FragmentSpread},
				},
			},
			args: args{
				parentTypeName: "Q_Node",
			},
			want: want{
				err: nil,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.fields.fields.checkGoNameCollision(tt.args.parentTypeName)

			// cmp.Comparer does not apply at the top level to a bare error, so the cmputil helper is used as a boolean
			if !cmputil.EqualErrorMessage(tt.want.err, err) {
				t.Errorf("error = %v, want %v", err, tt.want.err)
			}
		})
	}
}
