package introspection

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// introspectionQueryErrors validates document against the introspection schema and returns the text of the
// validation errors. It returns "" for a valid query.
func introspectionQueryErrors(t *testing.T, document string) string {
	t.Helper()

	// gqlparser adds the introspection types (__Schema, __Type, and so on) as a built-in schema
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: "type Query { test: Boolean }"})

	_, errs := gqlparser.LoadQueryWithRules(schema, document, nil)

	return errs.Error()
}

func TestNewQuery(t *testing.T) {
	t.Parallel()

	// part is the part of Introspection that one capability changes
	type part struct {
		from string
		to   string
	}

	fieldArguments := part{
		from: "\n        args {",
		to:   "\n        args(includeDeprecated: true) {",
	}
	inputFields := part{
		from: "\n      inputFields {",
		to:   "\n      inputFields(includeDeprecated: true) {",
	}
	directiveArguments := part{
		from: "\n          args {",
		to:   "\n          args(includeDeprecated: true) {",
	}
	inputValueDeprecation := part{
		from: "      defaultValue\n    }",
		to:   "      defaultValue\n      isDeprecated\n      deprecationReason\n    }",
	}
	repeatableDirective := part{
		from: "          description\n          locations",
		to:   "          description\n          isRepeatable\n          locations",
	}

	// queryWith returns the query with from replaced by to for each part, each appearing exactly once in Introspection
	queryWith := func(parts ...part) string {
		query := Introspection
		for _, p := range parts {
			if count := strings.Count(query, p.from); count != 1 {
				t.Fatalf("%q appears %d times in the query, want 1", p.from, count)
			}
			query = strings.Replace(query, p.from, p.to, 1)
		}

		return query
	}

	type args struct {
		capabilities Capabilities
	}

	type want struct {
		// query is the built query. Only the parts for the capabilities differ from Introspection
		query string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			name: "without capabilities the query is the same as Introspection",
			args: args{capabilities: Capabilities{}},
			want: want{query: queryWith()},
		},
		{
			name: "FieldArgumentDeprecation adds includeDeprecated to field arguments",
			args: args{capabilities: Capabilities{FieldArgumentDeprecation: true}},
			want: want{query: queryWith(fieldArguments)},
		},
		{
			name: "InputFieldDeprecation adds includeDeprecated to input fields",
			args: args{capabilities: Capabilities{InputFieldDeprecation: true}},
			want: want{query: queryWith(inputFields)},
		},
		{
			name: "DirectiveArgumentDeprecation adds includeDeprecated to directive arguments",
			args: args{capabilities: Capabilities{DirectiveArgumentDeprecation: true}},
			want: want{query: queryWith(directiveArguments)},
		},
		{
			name: "InputValueDeprecation adds isDeprecated and deprecationReason to arguments and input fields",
			args: args{capabilities: Capabilities{InputValueDeprecation: true}},
			want: want{query: queryWith(inputValueDeprecation)},
		},
		{
			name: "RepeatableDirective adds isRepeatable to directives",
			args: args{capabilities: Capabilities{RepeatableDirective: true}},
			want: want{query: queryWith(repeatableDirective)},
		},
		{
			name: "with all capabilities, all parts are added",
			args: args{capabilities: Capabilities{
				FieldArgumentDeprecation:     true,
				InputFieldDeprecation:        true,
				DirectiveArgumentDeprecation: true,
				InputValueDeprecation:        true,
				RepeatableDirective:          true,
			}},
			want: want{query: queryWith(fieldArguments, inputFields, directiveArguments, inputValueDeprecation, repeatableDirective)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := NewQuery(tt.args.capabilities)

			if diff := cmp.Diff(tt.want.query, got); diff != "" {
				t.Errorf("query diff(-want +got): %s", diff)
			}

			// Every combination of capabilities gives a valid query against the introspection schema
			if diff := cmp.Diff("", introspectionQueryErrors(t, got)); diff != "" {
				t.Errorf("query validation errors diff(-want +got): %s", diff)
			}
		})
	}
}
