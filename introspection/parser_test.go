package introspection

import (
	json "encoding/json/v2"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/vektah/gqlparser/v2/ast"
)

func TestSchemaFromIntrospection_Parse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		filename string
	}{
		{
			name:     "no mutation in schema",
			filename: "testdata/introspection_result_no_mutation.json",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			defer func() {
				if r := recover(); r != nil {
					t.Errorf("parseIntrospectionQuery() panicked: %v", r)
				}
			}()

			query := readQueryResult(t, tt.filename)

			ast, err := SchemaFromIntrospection("test", query)
			if err != nil {
				t.Fatalf("SchemaFromIntrospection() error = %v", err)
			}
			if ast == nil {
				t.Error("SchemaFromIntrospection() returned nil")
			}
		})
	}
}

func readQueryResult(t *testing.T, filename string) Query {
	t.Helper()

	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("Error reading file %s: %v", filename, err)
	}

	query := Query{}

	err = json.Unmarshal(data, &query)
	if err != nil {
		t.Fatalf("Error unmarshaling JSON: %v", err)
	}

	return query
}

// deprecation is the content of @deprecated on a schema element.
type deprecation struct {
	// Reason is the value of the reason argument. nil if the argument is absent
	Reason *string
	// Location is the kind of element the directive is on
	Location ast.DirectiveLocation
}

// findDeprecation returns the content of @deprecated in directives. It returns nil if there is no @deprecated.
func findDeprecation(directives ast.DirectiveList) *deprecation {
	deprecated := directives.ForName("deprecated")
	if deprecated == nil {
		return nil
	}

	found := &deprecation{Location: deprecated.Location}
	if reason := deprecated.Arguments.ForName("reason"); reason != nil {
		found.Reason = &reason.Value.Raw
	}

	return found
}

func TestSchemaFromIntrospection_AllTypeKinds(t *testing.T) {
	t.Parallel()

	defer func() {
		if r := recover(); r != nil {
			t.Errorf("SchemaFromIntrospection() panicked: %v", r)
		}
	}()

	query := readQueryResult(t, "testdata/introspection_result_all_kinds.json")

	doc, err := SchemaFromIntrospection("test", query)
	if err != nil {
		t.Fatalf("SchemaFromIntrospection() error = %v", err)
	}
	if doc == nil {
		t.Fatal("SchemaFromIntrospection() returned nil")
	}

	// Check that each introspection type kind is converted to the corresponding ast.Definition Kind
	kindByName := make(map[string]ast.DefinitionKind, len(doc.Definitions))
	for _, def := range doc.Definitions {
		kindByName[def.Name] = def.Kind
	}

	wantKinds := map[string]ast.DefinitionKind{
		"Query":        ast.Object,
		"SearchResult": ast.Union,
		"Status":       ast.Enum,
		"CreateInput":  ast.InputObject,
		"DateTime":     ast.Scalar,
	}
	for name, want := range wantKinds {
		if got := kindByName[name]; got != want {
			t.Errorf("%s: kind = %q, want %q", name, got, want)
		}
	}

	// Federation and custom directive definitions are imported
	if doc.Directives.ForName("myDirective") == nil {
		t.Error("myDirective directive definition was not parsed")
	}

	// Check that the default value of each argument is converted to the ast.ValueKind for its type
	queryDef := doc.Definitions.ForName("Query")
	if queryDef == nil {
		t.Fatal("Query definition was not parsed")
	}
	variants := queryDef.Fields.ForName("variants")
	if variants == nil {
		t.Fatal("Query.variants field was not parsed")
	}
	wantArgKinds := map[string]ast.ValueKind{
		"s":   ast.StringValue,
		"b":   ast.BooleanValue,
		"fl":  ast.FloatValue,
		"st":  ast.EnumValue,
		"dt":  ast.StringValue,
		"inp": ast.ObjectValue,
	}
	for argName, want := range wantArgKinds {
		arg := variants.Arguments.ForName(argName)
		if arg == nil || arg.DefaultValue == nil {
			t.Errorf("%s: default value was not parsed", argName)
			continue
		}
		if got := arg.DefaultValue.Kind; got != want {
			t.Errorf("%s: default value kind = %v, want %v", argName, got, want)
		}
	}

	// A string default value is the literal returned by the server ("hello") without the quotes
	if s := variants.Arguments.ForName("s"); s != nil && s.DefaultValue != nil {
		if diff := cmp.Diff("hello", s.DefaultValue.Raw); diff != "" {
			t.Errorf("s: default value raw diff(-want +got): %s", diff)
		}
	}

	// Default values of input fields are imported (if dropped, queries omitting required fields with defaults fail validation)
	createInput := doc.Definitions.ForName("CreateInput")
	if createInput == nil {
		t.Fatal("CreateInput definition was not parsed")
	}
	wantInputDefaults := map[string]*ast.Value{
		"name":  nil,
		"count": {Raw: "3", Kind: ast.IntValue},
	}
	for fieldName, want := range wantInputDefaults {
		field := createInput.Fields.ForName(fieldName)
		if field == nil {
			t.Errorf("CreateInput.%s field was not parsed", fieldName)
			continue
		}
		if diff := cmp.Diff(want, field.DefaultValue, cmpopts.IgnoreFields(ast.Value{}, "Position", "Comment")); diff != "" {
			t.Errorf("CreateInput.%s: default value diff(-want +got): %s", fieldName, diff)
		}
	}

	// Only deprecated elements (enum values, arguments, input fields) get @deprecated, with the reason in the reason
	// argument and the kind of element in Location. If @deprecated on arguments and input fields were dropped,
	// queries using them would fail validation
	status := doc.Definitions.ForName("Status")
	if status == nil {
		t.Fatal("Status definition was not parsed")
	}
	gotDeprecations := make(map[string]*deprecation)
	for _, enumValue := range status.EnumValues {
		gotDeprecations["Status."+enumValue.Name] = findDeprecation(enumValue.Directives)
	}
	for _, argument := range variants.Arguments {
		gotDeprecations["Query.variants("+argument.Name+":)"] = findDeprecation(argument.Directives)
	}
	for _, inputField := range createInput.Fields {
		gotDeprecations["CreateInput."+inputField.Name] = findDeprecation(inputField.Directives)
	}
	reason := func(text string) *string { return &text }
	wantDeprecations := map[string]*deprecation{
		"Status.ACTIVE":        nil,
		"Status.INACTIVE":      {Reason: reason("gone"), Location: ast.LocationEnumValue},
		"Query.variants(s:)":   nil,
		"Query.variants(b:)":   nil,
		"Query.variants(fl:)":  nil,
		"Query.variants(st:)":  nil,
		"Query.variants(dt:)":  nil,
		"Query.variants(inp:)": nil,
		"Query.variants(old:)": {Reason: reason("use s"), Location: ast.LocationArgumentDefinition},
		"CreateInput.name":     nil,
		"CreateInput.count":    nil,
		"CreateInput.legacy":   {Reason: reason("use count"), Location: ast.LocationInputFieldDefinition},
	}
	if diff := cmp.Diff(wantDeprecations, gotDeprecations); diff != "" {
		t.Errorf("deprecations diff(-want +got): %s", diff)
	}

	// Only repeatable directives become repeatable (if dropped, queries writing one twice at the same location fail validation)
	gotRepeatable := make(map[string]bool, len(doc.Directives))
	for _, directive := range doc.Directives {
		gotRepeatable[directive.Name] = directive.IsRepeatable
	}
	wantRepeatable := map[string]bool{
		"myDirective": true,
		"once":        false,
	}
	if diff := cmp.Diff(wantRepeatable, gotRepeatable); diff != "" {
		t.Errorf("repeatable directives diff(-want +got): %s", diff)
	}

	// queryType / mutationType / subscriptionType are imported as the operation types of the schema definition
	gotOps := make(map[ast.Operation]string)
	for _, ot := range doc.Schema[0].OperationTypes {
		gotOps[ot.Operation] = ot.Type
	}
	wantOps := map[ast.Operation]string{
		ast.Query:        "Query",
		ast.Mutation:     "Mutation",
		ast.Subscription: "Subscription",
	}
	for op, want := range wantOps {
		if got := gotOps[op]; got != want {
			t.Errorf("operation %q type = %q, want %q", op, got, want)
		}
	}
}

func TestParser_buildDefaultValue(t *testing.T) {
	t.Parallel()

	position := &ast.Position{Src: &ast.Source{Name: "remote"}}

	typeName := func(name string) *string { return &name }
	p := parser{
		sharedPosition: position,
		typeMap: map[string]*FullType{
			"Int":        {Kind: TypeKindScalar, Name: typeName("Int")},
			"String":     {Kind: TypeKindScalar, Name: typeName("String")},
			"ID":         {Kind: TypeKindScalar, Name: typeName("ID")},
			"Status":     {Kind: TypeKindEnum, Name: typeName("Status")},
			"RangeInput": {Kind: TypeKindInputObject, Name: typeName("RangeInput")},
		},
	}

	literal := func(s string) *string { return &s }

	type args struct {
		defaultValue *string
		typ          *ast.Type
	}

	type want struct {
		value *ast.Value
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Arguments and input fields without a default value stay nil
			name: "returns nil when there is no default value",
			args: args{
				defaultValue: nil,
				typ:          ast.NamedType("String", nil),
			},
			want: want{
				value: nil,
			},
		},
		{
			// Keeping the quotes would quote the value twice, as "\"default \\\"name\\\"\"", when writing out the schema
			name: "a string literal becomes the value without quotes and escapes",
			args: args{
				defaultValue: literal(`"default \"name\""`),
				typ:          ast.NamedType("String", nil),
			},
			want: want{
				value: &ast.Value{Raw: `default "name"`, Kind: ast.StringValue, Position: position},
			},
		},
		{
			// Holding a list as a single enum value would lose its elements
			name: "a list literal keeps its elements",
			args: args{
				defaultValue: literal(`[ACTIVE, ARCHIVED]`),
				typ:          ast.ListType(ast.NonNullNamedType("Status", nil), nil),
			},
			want: want{
				value: &ast.Value{
					Kind:     ast.ListValue,
					Position: position,
					Children: ast.ChildValueList{
						{Value: &ast.Value{Raw: "ACTIVE", Kind: ast.EnumValue, Position: position}, Position: position},
						{Value: &ast.Value{Raw: "ARCHIVED", Kind: ast.EnumValue, Position: position}, Position: position},
					},
				},
			},
		},
		{
			// Holding an object as a value without fields would write it out as {}
			name: "an object literal keeps its fields",
			args: args{
				defaultValue: literal(`{min: 1, max: 10}`),
				typ:          ast.NamedType("RangeInput", nil),
			},
			want: want{
				value: &ast.Value{
					Kind:     ast.ObjectValue,
					Position: position,
					Children: ast.ChildValueList{
						{Name: "min", Value: &ast.Value{Raw: "1", Kind: ast.IntValue, Position: position}, Position: position},
						{Name: "max", Value: &ast.Value{Raw: "10", Kind: ast.IntValue, Position: position}, Position: position},
					},
				},
			},
		},
		{
			// gqlgen servers return control characters with Go escapes (\x00, \a) that GraphQL does not have.
			// Instead of keeping the string with its quotes, the value is read as a Go string literal
			name: "a string with Go escapes becomes the value read as a Go string literal",
			args: args{
				defaultValue: literal(`"tab\tnul\x00bell\a"`),
				typ:          ast.NamedType("String", nil),
			},
			want: want{
				value: &ast.Value{Raw: "tab\tnul\x00bell\a", Kind: ast.StringValue, Position: position},
			},
		},
		{
			// When the default value is null, it does not become the value "null" of the type's kind (string)
			name: "a null literal becomes a null value",
			args: args{
				defaultValue: literal(`null`),
				typ:          ast.NamedType("ID", nil),
			},
			want: want{
				value: &ast.Value{Raw: "null", Kind: ast.NullValue, Position: position},
			},
		},
		{
			// Even if the server returns a string that is not a GraphQL literal, it is kept as written instead of being an error
			name: "a value that cannot be parsed as a literal is kept as written, as a value of the type's kind",
			args: args{
				defaultValue: literal(`{min: `),
				typ:          ast.NamedType("RangeInput", nil),
			},
			want: want{
				value: &ast.Value{Raw: `{min: `, Kind: ast.ObjectValue, Position: position},
			},
		},
		{
			// A string that closes the argument parentheses and continues with another field is not let through by taking only the first value
			name: "a string that is not a single value is kept as written",
			args: args{
				defaultValue: literal(`1) other(argument: 2`),
				typ:          ast.NamedType("Int", nil),
			},
			want: want{
				value: &ast.Value{Raw: `1) other(argument: 2`, Kind: ast.IntValue, Position: position},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := p.buildDefaultValue(tt.args.defaultValue, tt.args.typ)

			// Comment is where gqlparser puts comments before a literal; it is not part of the default value, so it is excluded from the comparison
			opts := []cmp.Option{
				cmpopts.IgnoreFields(ast.Value{}, "Comment"),
				cmpopts.IgnoreFields(ast.ChildValue{}, "Comment"),
			}
			if diff := cmp.Diff(tt.want.value, got, opts...); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}

// TestSchemaFromIntrospection_TypeTooDeep checks that a response whose type nesting exceeds the ofType depth of
// the introspection query and was truncated (OfType=nil) returns an error instead of panicking.
// This is not an out-of-spec response but the only case that can happen with a valid schema, and recover handles it.
func TestSchemaFromIntrospection_TypeTooDeep(t *testing.T) {
	t.Parallel()

	queryName := "Query"
	var query Query
	query.Schema.QueryType.Name = &queryName
	query.Schema.Types = FullTypes{
		{
			Kind: TypeKindObject,
			Name: &queryName,
			Fields: []*FieldValue{
				{
					Name: "deep",
					// Imitate a type truncated for exceeding the ofType depth (a LIST without OfType).
					Type: TypeRef{Kind: TypeKindList, OfType: nil},
				},
			},
		},
	}

	_, err := SchemaFromIntrospection("test", query)
	if err == nil {
		t.Fatal("SchemaFromIntrospection() should return an error for a type deeper than the introspection query, got nil")
	}
}

// TestSchemaFromIntrospection_InvalidResponse checks that an introspection response outside the GraphQL spec
// returns errInvalidIntrospection instead of panicking. Server responses cannot be trusted, and continuing to
// build would panic on a nil pointer dereference or an unknown type kind.
func TestSchemaFromIntrospection_InvalidResponse(t *testing.T) {
	t.Parallel()

	// Parts of a valid response, used with everything except queryType and the type list replaced
	const (
		queryType  = `{"kind":"OBJECT","name":"Query","fields":[{"name":"id","args":[],"type":{"kind":"SCALAR","name":"String"}}]}`
		stringType = `{"kind":"SCALAR","name":"String"}`
	)

	type args struct {
		response string
	}

	type want struct {
		err error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// A null element in the type list dereferences a nil pointer when building the lookup table by name
			name: "the type list has a null element",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[` + queryType + `,` + stringType + `,null]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			name: "a type name is null",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[` + queryType + `,` + stringType + `,{"kind":"SCALAR","name":null}]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			// LIST and NON_NULL appear only in type references, never in the type list
			name: "the type list has a LIST type",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[` + queryType + `,` + stringType + `,{"kind":"LIST","name":"Strings"}]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			name: "a type kind is unknown",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[` + queryType + `,` + stringType + `,{"kind":"TABLE","name":"Row"}]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			name: "queryType is not in the type list",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Root"},"types":[` + queryType + `,` + stringType + `]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			name: "the name of mutationType is null",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"mutationType":{"name":null},"types":[` + queryType + `,` + stringType + `]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			name: "subscriptionType is not in the type list",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"subscriptionType":{"name":"Subscription"},"types":[` + queryType + `,` + stringType + `]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			name: "the field list has a null element",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[{"kind":"OBJECT","name":"Query","fields":[null]},` + stringType + `]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			// When a default value cannot be parsed as a literal, the value kind is decided from the type kind, so a type not in the type list used to panic
			name: "an argument type is not in the type list",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[{"kind":"OBJECT","name":"Query","fields":[{"name":"id","args":[{"name":"filter","type":{"kind":"INPUT_OBJECT","name":"Filter"},"defaultValue":"@"}],"type":{"kind":"SCALAR","name":"String"}}]},` + stringType + `]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			name: "the name of a union member type is null",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[` + queryType + `,` + stringType + `,{"kind":"UNION","name":"Result","possibleTypes":[{"kind":"OBJECT","name":null}]}]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			name: "the enum value list has a null element",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[` + queryType + `,` + stringType + `,{"kind":"ENUM","name":"Color","enumValues":[null]}]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			name: "the directive list has a null element",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[` + queryType + `,` + stringType + `],"directives":[null]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			name: "a directive's argument list has a null element",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[` + queryType + `,` + stringType + `],"directives":[{"name":"auth","locations":["FIELD"],"args":[null]}]}}`,
			},
			want: want{err: errInvalidIntrospection},
		},
		{
			// A response made only of the parts is valid and not an error
			name: "a valid response is not an error",
			args: args{
				response: `{"__schema":{"queryType":{"name":"Query"},"types":[` + queryType + `,` + stringType + `]}}`,
			},
			want: want{err: nil},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			defer func() {
				if r := recover(); r != nil {
					t.Errorf("SchemaFromIntrospection() panicked: %v", r)
				}
			}()

			var query Query
			if err := json.Unmarshal([]byte(tt.args.response), &query); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}

			_, err := SchemaFromIntrospection("test", query)
			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}
		})
	}
}
