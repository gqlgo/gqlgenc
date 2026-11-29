package queryparser

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

const testSchema = `
type Query {
	todos: [Todo!]!
	todosBySortOrder(order: SortOrder!): [Todo!]!
}

type Mutation {
	createTodos(input: NewTodos!): TodoPage
	setMatrix(matrix: MatrixInput!): Boolean
}

type Todo {
	id: ID!
	text: String!
	status: TodoStatus!
	unusedField: UnusedEnum
}

type TodoPage {
	todos: [Todo!]!
}

input NewTodo {
	text: String!
	userId: String!
}

input NewTodos {
	todos: [NewTodo!]!
}

enum TodoStatus {
	OPEN
	DONE
}

enum SortOrder {
	ASC
	DESC
}

enum UnusedEnum {
	FOO
	BAR
}

input MatrixInput {
	rows: [[CellInput!]!]
}

input CellInput {
	color: CellColor
}

enum CellColor {
	RED
	GREEN
}
`

func TestLoad(t *testing.T) {
	t.Parallel()

	// The schema referred to by the queries in testdata/query
	schema := gqlparser.MustLoadSchema(&ast.Source{Input: `
type Query {
	todos: [Todo!]!
}

type Mutation {
	createTodo(input: NewTodo!): Todo!
}

type Todo {
	id: ID!
	text: String!
	done: Boolean!
	user: User!
}

type User {
	id: ID!
	name: String!
}

input NewTodo {
	text: String!
	userId: String!
}
`})

	type args struct {
		queryFiles []string
	}

	type want struct {
		// operationNames are the operation names in the document that has all operations
		operationNames []string
		// documentOperationNames are the operation names in each per-operation document
		documentOperationNames [][]string
		err                    error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			name: "reads the query files and splits them into a document per operation",
			args: args{
				queryFiles: []string{"testdata/query/todos.graphql"},
			},
			want: want{
				operationNames:         []string{"GetTodos"},
				documentOperationNames: [][]string{{"GetTodos"}},
			},
		},
		{
			name: "combines the operations of several files into one document",
			args: args{
				queryFiles: []string{"testdata/query/todos.graphql", "testdata/query/create_todo.graphql"},
			},
			want: want{
				operationNames:         []string{"GetTodos", "CreateTodo"},
				documentOperationNames: [][]string{{"GetTodos"}, {"CreateTodo"}},
			},
		},
		{
			// Boundary: no file matches the glob
			name: "returns a document without operations when there are no query files",
			args: args{
				queryFiles: []string{},
			},
			want: want{
				operationNames:         nil,
				documentOperationNames: nil,
			},
		},
		{
			name: "a query with a syntax error is an error",
			args: args{
				queryFiles: []string{"testdata/query/syntax_error.graphql"},
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
		{
			name: "a query selecting a field not in the schema is an error",
			args: args{
				queryFiles: []string{"testdata/query/invalid_query.graphql"},
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotQueryDocument, gotOperationQueryDocuments, err := Load(schema, tt.args.queryFiles)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			var gotOperationNames []string
			if gotQueryDocument != nil {
				for _, operation := range gotQueryDocument.Operations {
					gotOperationNames = append(gotOperationNames, operation.Name)
				}
			}
			if diff := cmp.Diff(tt.want.operationNames, gotOperationNames); diff != "" {
				t.Errorf("operationNames diff(-want +got): %s", diff)
			}

			var gotDocumentOperationNames [][]string
			for _, document := range gotOperationQueryDocuments {
				var names []string
				for _, operation := range document.Operations {
					names = append(names, operation.Name)
				}
				gotDocumentOperationNames = append(gotDocumentOperationNames, names)
			}
			if diff := cmp.Diff(tt.want.documentOperationNames, gotDocumentOperationNames); diff != "" {
				t.Errorf("documentOperationNames diff(-want +got): %s", diff)
			}
		})
	}
}

func TestTypesFromQueryDocuments(t *testing.T) {
	t.Parallel()

	type args struct {
		query string
	}

	type want struct {
		usedTypes map[string]bool
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Collects enums referred to in the response selection set
			name: "collects enums used in response fields",
			args: args{
				query: `
					mutation CreateMany($todos: NewTodos!) {
						createTodos(input: $todos) {
							todos { id status }
						}
					}
				`,
			},
			want: want{
				usedTypes: map[string]bool{
					"NewTodos":   true,
					"NewTodo":    true,
					"TodoStatus": true,
				},
			},
		},
		{
			// Collects enums from the variable definitions of operation arguments
			name: "collects enums used only as operation arguments",
			args: args{
				query: `
					query GetBySortOrder($order: SortOrder!) {
						todosBySortOrder(order: $order) { id }
					}
				`,
			},
			want: want{
				usedTypes: map[string]bool{
					"SortOrder": true,
				},
			},
		},
		{
			// For Input types in variable definitions, nested Input types are collected recursively too
			name: "collects Input types in variable definitions recursively",
			args: args{
				query: `
					mutation CreateMany($todos: NewTodos!) {
						createTodos(input: $todos) {
							todos { id }
						}
					}
				`,
			},
			want: want{
				usedTypes: map[string]bool{
					"NewTodos": true,
					"NewTodo":  true,
				},
			},
		},
		{
			// Also follows selection sets inside fragments to collect enums
			name: "collects enums used inside fragment spreads",
			args: args{
				query: `
					fragment TodoFields on Todo {
						id
						status
					}

					query GetTodos {
						todos {
							...TodoFields
						}
					}
				`,
			},
			want: want{
				usedTypes: map[string]bool{
					"TodoStatus": true,
				},
			},
		},
		{
			// The element types of the nested list [[CellInput!]!] (CellInput and its enum CellColor) are also
			// collected recursively. An implementation that unwraps only one level misses the element types.
			name: "collects the element types of Input types in nested lists recursively",
			args: args{
				query: `
					mutation SetMatrix($matrix: MatrixInput!) {
						setMatrix(matrix: $matrix)
					}
				`,
			},
			want: want{
				usedTypes: map[string]bool{
					"MatrixInput": true,
					"CellInput":   true,
					"CellColor":   true,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			schema := gqlparser.MustLoadSchema(&ast.Source{Input: testSchema})
			queryDocument, err := QueryDocument(schema, []*ast.Source{{Input: tt.args.query}})
			if err != nil {
				t.Fatalf("QueryDocument() error = %v", err)
			}
			queryDocuments, err := OperationQueryDocuments(schema, queryDocument.Operations)
			if err != nil {
				t.Fatalf("OperationQueryDocuments() error = %v", err)
			}

			got := TypesFromQueryDocuments(schema, queryDocuments)

			if diff := cmp.Diff(tt.want.usedTypes, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}

const interfaceSchema = `
type Query {
	node: Node
	todos: [Todo!]!
}

interface Node {
	id: ID!
}

type User implements Node {
	id: ID!
	name: String!
}

type Post implements Node {
	id: ID!
	title: String!
}

type Todo {
	id: ID!
	text: String!
}
`

// collectFieldNames returns the names of the Fields directly under the selection set, in order.
func collectFieldNames(selectionSet ast.SelectionSet) []string {
	var names []string
	for _, selection := range selectionSet {
		if field, ok := selection.(*ast.Field); ok {
			names = append(names, field.Name)
		}
	}
	return names
}

func TestInjectTypenames(t *testing.T) {
	t.Parallel()

	type args struct {
		query string
	}

	type want struct {
		nodeFieldNames []string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// There are inline fragments and no __typename → __typename is injected at the beginning
			name: "injects __typename for inline fragments",
			args: args{
				query: `
					query GetNode {
						node {
							id
							... on User { name }
							... on Post { title }
						}
					}
				`,
			},
			want: want{
				nodeFieldNames: []string{"__typename", "id"},
			},
		},
		{
			// __typename is already there → it is not duplicated
			name: "does not duplicate __typename when it is already there",
			args: args{
				query: `
					query GetNode {
						node {
							__typename
							id
							... on User { name }
						}
					}
				`,
			},
			want: want{
				nodeFieldNames: []string{"__typename", "id"},
			},
		},
		{
			// No inline fragments → __typename is not injected
			name: "does not inject when there are no inline fragments",
			args: args{
				query: `
					query GetNode {
						node {
							id
						}
					}
				`,
			},
			want: want{
				nodeFieldNames: []string{"id"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			schema := gqlparser.MustLoadSchema(&ast.Source{Input: interfaceSchema})
			queryDocument, err := QueryDocument(schema, []*ast.Source{{Input: tt.args.query}})
			if err != nil {
				t.Fatalf("QueryDocument() error = %v", err)
			}

			// Take the selection set of the node field
			var nodeSelectionSet ast.SelectionSet
			for _, selection := range queryDocument.Operations[0].SelectionSet {
				if field, ok := selection.(*ast.Field); ok && field.Name == "node" {
					nodeSelectionSet = field.SelectionSet
				}
			}

			got := collectFieldNames(nodeSelectionSet)
			if diff := cmp.Diff(tt.want.nodeFieldNames, got); diff != "" {
				t.Errorf("node field names diff(-want +got): %s", diff)
			}
		})
	}
}

func TestInjectGoFragmentDirective(t *testing.T) {
	t.Parallel()

	type want struct {
		hasFragmentDefinition bool
		hasField              bool
	}

	tests := []struct {
		name   string
		schema string
		want   want
	}{
		{
			// Even if the schema has gqlgen's @goModel, @goFragment is injected separately
			name: "injects @goFragment even when @goModel is already defined",
			schema: `
				directive @goModel(model: String) on OBJECT | INPUT_OBJECT
				type Query { node: Node }
				interface Node { id: ID! }
				type User implements Node { id: ID! name: String! }
			`,
			want: want{
				hasFragmentDefinition: true,
				hasField:              true,
			},
		},
		{
			// @goFragment is not declared → the definition is injected
			name: "injects the definition when @goFragment is not declared",
			schema: `
				type Query { node: Node }
				interface Node { id: ID! }
				type User implements Node { id: ID! name: String! }
			`,
			want: want{
				hasFragmentDefinition: true,
				hasField:              true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			schema := gqlparser.MustLoadSchema(&ast.Source{Input: tt.schema})
			injectGoFragmentDirective(schema)

			directive := schema.Directives[goFragmentDirectiveName]
			if directive == nil {
				t.Fatal("goFragment directive is nil")
			}

			gotFragmentDefinition := slices.Contains(directive.Locations, ast.LocationFragmentDefinition)
			if gotFragmentDefinition != tt.want.hasFragmentDefinition {
				t.Errorf("FRAGMENT_DEFINITION location = %v, want %v", gotFragmentDefinition, tt.want.hasFragmentDefinition)
			}

			gotField := slices.Contains(directive.Locations, ast.LocationField)
			if gotField != tt.want.hasField {
				t.Errorf("FIELD location = %v, want %v", gotField, tt.want.hasField)
			}
		})
	}
}

func TestQueryDocument_DuplicateGoOperationName(t *testing.T) {
	t.Parallel()

	type args struct {
		query string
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
			// getTodos and GetTodos both get the Go name GetTodos and collide → an error
			name: "operations whose Go names collide are an error",
			args: args{
				query: `
					query getTodos { todos { id } }
					query GetTodos { todos { id } }
				`,
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
		{
			// No error when the Go names do not collide
			name: "no error when the Go names do not collide",
			args: args{
				query: `
					query GetTodos { todos { id } }
					query GetTodosBySortOrder { todosBySortOrder(order: ASC) { id } }
				`,
			},
			want: want{
				err: nil,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			schema := gqlparser.MustLoadSchema(&ast.Source{Input: testSchema})
			_, err := QueryDocument(schema, []*ast.Source{{Input: tt.args.query}})

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}
		})
	}
}
