package codegen

import (
	"bytes"
	gotypes "go/types"
	"slices"
	"strings"

	"github.com/Yamashou/gqlgenc/v3/internal/typebind"

	graphql "github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/formatter"
)

type OperationGenerator struct {
	// models is the bound Go type ("import/path.TypeName") for each schema type name.
	models     map[string]string
	binder     *typebind.Binder
	modelTypes *modelTypeCache
	err        error
}

// NewOperationGenerator creates an OperationGenerator. models are the bindings of schema types, and binder is the
// binder that resolves bound Go types.
func NewOperationGenerator(models map[string]string, binder *typebind.Binder) *OperationGenerator {
	return &OperationGenerator{
		models:     models,
		binder:     binder,
		modelTypes: newModelTypeCache(),
		err:        nil,
	}
}

func (g *OperationGenerator) CreateOperations(queryDocument *graphql.QueryDocument, operationQueryDocuments []*graphql.QueryDocument) ([]*Operation, error) {
	queryDocumentsMap := queryDocumentMapByOperationName(operationQueryDocuments)
	fragmentDocs := make(map[*graphql.FragmentDefinition]string, len(queryDocument.Fragments))
	var fmtBuf bytes.Buffer

	operations := make([]*Operation, 0, len(queryDocument.Operations))
	for _, operation := range queryDocument.Operations {
		args := g.operationArguments(operation.VariableDefinitions)
		doc := formatOperationDocument(&fmtBuf, queryDocumentsMap[operation.Name], fragmentDocs)
		operations = append(operations, &Operation{
			Name:                operation.Name,
			Document:            doc,
			Kind:                operationKind(operation.Operation),
			Args:                args,
			VariableDefinitions: operation.VariableDefinitions,
		})
	}

	if g.err != nil {
		return nil, g.err
	}

	return operations, nil
}

func (g *OperationGenerator) operationArguments(variableDefinitions graphql.VariableDefinitionList) []*OperationArgument {
	argumentTypes := make([]*OperationArgument, 0, len(variableDefinitions))
	for _, v := range variableDefinitions {
		argumentTypes = append(argumentTypes, &OperationArgument{
			Variable: v.Variable,
			Type:     scalarGoTypeCached(g.binder, g.models, g.modelTypes, v.Type, g.setErr),
			// A variable with a default value can be omitted even if its type is non-null (the server then uses the
			// default). Generating it as the plain type would always send a value, so the default could not be used.
			Omittable: !v.Type.NonNull || v.DefaultValue != nil,
		})
	}

	return argumentTypes
}

// setErr keeps only the first error that occurred (first-error-wins). It mirrors GoTypeGenerator.setErr.
func (g *OperationGenerator) setErr(err error) {
	if err != nil && g.err == nil {
		g.err = err
	}
}

func queryDocumentMapByOperationName(queryDocuments []*graphql.QueryDocument) map[string]*graphql.QueryDocument {
	queryDocumentMap := make(map[string]*graphql.QueryDocument)
	for _, queryDocument := range queryDocuments {
		operation := queryDocument.Operations[0]
		queryDocumentMap[operation.Name] = queryDocument
	}

	return queryDocumentMap
}

type Operation struct {
	Name                string
	Document            string
	Kind                string
	Args                []*OperationArgument
	VariableDefinitions graphql.VariableDefinitionList
}

type OperationArgument struct {
	Type     gotypes.Type
	Variable string
	// Omittable is true when the variable can be left out of the request: it is
	// nullable, or it has a default value (also when its type is non-null). Such
	// variables are generated as graphql.Omittable[T] so they can be omitted
	// (undefined), matching input fields and letting schema defaults apply.
	Omittable bool
}

// operationKind maps a GraphQL operation type to the client marker type name.
func operationKind(op graphql.Operation) string {
	switch op {
	case graphql.Mutation:
		return "Mutation"
	case graphql.Subscription:
		return "Subscription"
	default:
		return "Query"
	}
}

// formatOperationDocument turns the per-operation query document into a minified single-line string, caching each
// formatted fragment definition so fragments shared across operations are formatted only once.
// WithCompacted + WithIndent("") removes indentation and redundant whitespace, and the remaining newlines appear
// only between tokens (newlines inside string literals are escaped), so replacing them with spaces minifies safely.
func formatOperationDocument(buf *bytes.Buffer, queryDocument *graphql.QueryDocument, fragmentDocs map[*graphql.FragmentDefinition]string) string {
	if queryDocument == nil {
		return ""
	}
	if queryDocument.Comment != nil || len(queryDocument.Fragments) == 0 {
		return formatMinified(buf, queryDocument)
	}

	opDoc := formatMinified(buf, &graphql.QueryDocument{Operations: queryDocument.Operations})
	totalLen := len(opDoc)
	parts := make([]string, 0, len(queryDocument.Fragments))
	for _, frag := range queryDocument.Fragments {
		fragDoc, ok := fragmentDocs[frag]
		if !ok {
			fragDoc = formatMinified(buf, &graphql.QueryDocument{Fragments: graphql.FragmentDefinitionList{frag}})
			fragmentDocs[frag] = fragDoc
		}
		if fragDoc != "" {
			parts = append(parts, fragDoc)
			totalLen += 1 + len(fragDoc)
		}
	}
	if len(parts) == 0 {
		return opDoc
	}

	var out strings.Builder
	out.Grow(totalLen)
	out.WriteString(opDoc)
	for _, part := range parts {
		if out.Len() > 0 {
			out.WriteByte(' ')
		}
		out.WriteString(part)
	}

	return out.String()
}

func formatMinified(buf *bytes.Buffer, queryDocument *graphql.QueryDocument) string {
	buf.Reset()
	astFormatter := formatter.NewFormatter(buf, formatter.WithCompacted(), formatter.WithIndent(""))
	astFormatter.FormatQueryDocument(queryDocument)

	raw := bytes.TrimSpace(buf.Bytes())
	for i, b := range raw {
		if b == '\n' {
			raw[i] = ' '
		}
	}

	return string(raw)
}

// StripGoFragmentDirectives removes @goFragment directives from the AST.
// @goFragment is a directive only for client-side code generation and must not remain in the query document sent
// to the server, so call this after type generation and before Document generation.
func StripGoFragmentDirectives(queryDocument *graphql.QueryDocument) {
	for _, operation := range queryDocument.Operations {
		stripGoFragmentInSelectionSet(operation.SelectionSet)
	}
	for _, fragment := range queryDocument.Fragments {
		fragment.Directives = removeGoFragmentDirective(fragment.Directives)
		stripGoFragmentInSelectionSet(fragment.SelectionSet)
	}
}

func stripGoFragmentInSelectionSet(selectionSet graphql.SelectionSet) {
	for _, selection := range selectionSet {
		switch selection := selection.(type) {
		case *graphql.Field:
			selection.Directives = removeGoFragmentDirective(selection.Directives)
			stripGoFragmentInSelectionSet(selection.SelectionSet)
		case *graphql.InlineFragment:
			selection.Directives = removeGoFragmentDirective(selection.Directives)
			stripGoFragmentInSelectionSet(selection.SelectionSet)
		}
	}
}

func removeGoFragmentDirective(directives graphql.DirectiveList) graphql.DirectiveList {
	return slices.DeleteFunc(directives, func(d *graphql.Directive) bool {
		return d.Name == goFragmentDirectiveName
	})
}
