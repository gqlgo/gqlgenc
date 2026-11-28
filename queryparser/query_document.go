package queryparser

import (
	"fmt"

	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
)

// Load reads the query files queryFiles (globs) and validates them against the schema schema.
//
// The first return value is the document holding every operation and fragment. The second is, for each
// operation, a document holding only that operation and the fragments it references (which becomes the query
// sent to the server).
func Load(schema *ast.Schema, queryFiles []string) (*ast.QueryDocument, []*ast.QueryDocument, error) {
	querySources, err := LoadQuerySources(queryFiles)
	if err != nil {
		return nil, nil, fmt.Errorf("load query sources failed: %w", err)
	}

	queryDocument, err := QueryDocument(schema, querySources)
	if err != nil {
		return nil, nil, fmt.Errorf("build query document failed: %w", err)
	}

	operationQueryDocuments, err := OperationQueryDocuments(schema, queryDocument.Operations)
	if err != nil {
		return nil, nil, fmt.Errorf("build operation documents failed: %w", err)
	}

	return queryDocument, operationQueryDocuments, nil
}

// QueryDocument parses and validate query sources.
func QueryDocument(schema *ast.Schema, querySources []*ast.Source) (*ast.QueryDocument, error) {
	var queryDocument ast.QueryDocument

	for _, querySource := range querySources {
		query, gqlerr := parser.ParseQuery(querySource)
		if gqlerr != nil {
			return nil, fmt.Errorf("parse query: %w", gqlerr)
		}

		queryDocument.Operations = append(queryDocument.Operations, query.Operations...)
		queryDocument.Fragments = append(queryDocument.Fragments, query.Fragments...)
	}

	injectTypenames(&queryDocument)
	injectGoFragmentDirective(schema)

	if errs := validator.ValidateWithRules(schema, &queryDocument, nil); errs != nil {
		return nil, fmt.Errorf("validate query: %w", errs)
	}

	if err := isUniqueOperationName(queryDocument.Operations); err != nil {
		return nil, fmt.Errorf("is not unique operation name: %w", err)
	}

	return &queryDocument, nil
}

// typenameFieldName is the GraphQL meta-field used to discriminate interface and union types.
const typenameFieldName = "__typename"

// injectTypenames automatically adds a __typename field to selection sets that contain inline fragments
// (`... on Type`). __typename is required to discriminate and decode interface / union responses, but queries
// may not request it explicitly, so it is filled in after parsing and before validation. gqlparser binds the
// Definition of __typename during validation, so the result is identical to a user writing it by hand.
func injectTypenames(queryDocument *ast.QueryDocument) {
	for _, operation := range queryDocument.Operations {
		operation.SelectionSet = injectTypenamesInSelectionSet(operation.SelectionSet)
	}
	for _, fragment := range queryDocument.Fragments {
		fragment.SelectionSet = injectTypenamesInSelectionSet(fragment.SelectionSet)
	}
}

// injectTypenamesInSelectionSet walks the selection set recursively and adds __typename to the beginning of each
// selection set containing inline fragments (unless it already exists).
func injectTypenamesInSelectionSet(selectionSet ast.SelectionSet) ast.SelectionSet {
	hasInlineFragment := false
	for _, selection := range selectionSet {
		switch selection := selection.(type) {
		case *ast.Field:
			selection.SelectionSet = injectTypenamesInSelectionSet(selection.SelectionSet)
		case *ast.InlineFragment:
			hasInlineFragment = true
			selection.SelectionSet = injectTypenamesInSelectionSet(selection.SelectionSet)
		}
	}

	if !hasInlineFragment || hasTypenameField(selectionSet) {
		return selectionSet
	}

	typenameField := &ast.Field{
		Alias: typenameFieldName,
		Name:  typenameFieldName,
	}
	injected := make(ast.SelectionSet, 0, len(selectionSet)+1)
	injected = append(injected, typenameField)
	injected = append(injected, selectionSet...)

	return injected
}

// hasTypenameField reports whether the selection set already has an unaliased __typename field directly under it.
// An aliased __typename (e.g. kind: __typename) does not produce a Typename field in the generated type, so it is
// treated as absent and __typename is injected.
func hasTypenameField(selectionSet ast.SelectionSet) bool {
	for _, selection := range selectionSet {
		if field, ok := selection.(*ast.Field); ok && field.Name == typenameFieldName && field.Alias == typenameFieldName {
			return true
		}
	}
	return false
}

// goFragmentDirectiveName is the client-only directive used to bind a query
// fragment or field selection to an existing Go type.
const goFragmentDirectiveName = "goFragment"

// injectGoFragmentDirective declares the client-only @goFragment directive so a
// query can bind a fragment definition or field selection to an existing Go
// type. It is stripped before the document is sent to the server.
func injectGoFragmentDirective(schema *ast.Schema) {
	if schema.Directives[goFragmentDirectiveName] != nil {
		return
	}
	schema.Directives[goFragmentDirectiveName] = &ast.DirectiveDefinition{
		Name: goFragmentDirectiveName,
		Arguments: ast.ArgumentDefinitionList{
			{Name: "type", Type: ast.NamedType("String", nil)},
		},
		Locations: []ast.DirectiveLocation{
			ast.LocationFragmentDefinition,
			ast.LocationField,
		},
	}
}

func isUniqueOperationName(operations ast.OperationList) error {
	operationNames := make(map[string]struct{}, len(operations))
	for _, operation := range operations {
		goName := gosrc.ToGo(operation.Name)
		if _, ok := operationNames[goName]; ok {
			return fmt.Errorf("duplicate operation: %s", operation.Name)
		}
		operationNames[goName] = struct{}{}
	}

	return nil
}

func OperationQueryDocuments(schema *ast.Schema, operations ast.OperationList) ([]*ast.QueryDocument, error) {
	queryDocuments := make([]*ast.QueryDocument, 0, len(operations))

	for _, operation := range operations {
		fragments := fragmentsInOperationDefinition(operation)

		queryDocument := &ast.QueryDocument{
			Operations: ast.OperationList{operation},
			Fragments:  fragments,
			Position:   nil,
		}

		if errs := validator.ValidateWithRules(schema, queryDocument, nil); errs != nil {
			return nil, fmt.Errorf("validate operation %q: %w", operation.Name, errs)
		}

		queryDocuments = append(queryDocuments, queryDocument)
	}

	return queryDocuments, nil
}

func fragmentsInOperationDefinition(operation *ast.OperationDefinition) ast.FragmentDefinitionList {
	fragments := fragmentsInOperationWalker(operation.SelectionSet)
	uniqueFragments := fragmentsUnique(fragments)

	return uniqueFragments
}

func fragmentsUnique(fragments ast.FragmentDefinitionList) ast.FragmentDefinitionList {
	seenFragments := make(map[string]struct{}, len(fragments))
	uniqueFragments := make(ast.FragmentDefinitionList, 0, len(fragments))

	for _, fragment := range fragments {
		if _, ok := seenFragments[fragment.Name]; ok {
			continue
		}

		uniqueFragments = append(uniqueFragments, fragment)
		seenFragments[fragment.Name] = struct{}{}
	}

	return uniqueFragments
}

func fragmentsInOperationWalker(selectionSet ast.SelectionSet) ast.FragmentDefinitionList {
	var fragments ast.FragmentDefinitionList

	for _, selection := range selectionSet {
		var selectionSet ast.SelectionSet
		switch selection := selection.(type) {
		case *ast.Field:
			selectionSet = selection.SelectionSet
		case *ast.InlineFragment:
			selectionSet = selection.SelectionSet
		case *ast.FragmentSpread:
			fragments = append(fragments, selection.Definition)
			selectionSet = selection.Definition.SelectionSet
		}

		fragments = append(fragments, fragmentsInOperationWalker(selectionSet)...)
	}

	return fragments
}

// TypesFromQueryDocuments returns the set of GraphQL type names a query depends
// on that the model generator must emit: input objects reached through variable
// definitions (recursively) and enums reached through variable definitions or
// selection-set return types. Scalars and objects are excluded because the model
// generator only looks this set up for input objects and enums.
func TypesFromQueryDocuments(schema *ast.Schema, queryDocuments []*ast.QueryDocument) map[string]bool {
	usedTypes := make(map[string]bool)
	processedTypes := make(map[string]bool)

	for _, doc := range queryDocuments {
		for _, op := range doc.Operations {
			for _, v := range op.VariableDefinitions {
				def, ok := schema.Types[v.Type.Name()]
				if !ok {
					continue
				}
				collectInputOrEnum(def, schema, usedTypes, processedTypes)
			}
			enumsFromSelectionSet(op.SelectionSet, schema, usedTypes)
		}
	}

	return usedTypes
}

func enumsFromSelectionSet(selectionSet ast.SelectionSet, schema *ast.Schema, usedTypes map[string]bool) {
	for _, selection := range selectionSet {
		switch selection := selection.(type) {
		case *ast.Field:
			if selection.Definition != nil {
				typeName := selection.Definition.Type.Name()
				if def, ok := schema.Types[typeName]; ok && def.Kind == ast.Enum {
					usedTypes[typeName] = true
				}
			}
			enumsFromSelectionSet(selection.SelectionSet, schema, usedTypes)
		case *ast.InlineFragment:
			enumsFromSelectionSet(selection.SelectionSet, schema, usedTypes)
		case *ast.FragmentSpread:
			if selection.Definition != nil {
				enumsFromSelectionSet(selection.Definition.SelectionSet, schema, usedTypes)
			}
		}
	}
}

// inputObjectFieldsWithCycle records def (an input object) and, recursively, the
// input object and enum types reachable through its fields. Scalar field types
// are skipped because the model generator never looks them up. processedTypes
// guards against input object cycles.
func inputObjectFieldsWithCycle(def *ast.Definition, schema *ast.Schema, usedTypes, processedTypes map[string]bool) {
	if processedTypes[def.Name] {
		return
	}

	processedTypes[def.Name] = true
	usedTypes[def.Name] = true

	for _, field := range def.Fields {
		if field.Type == nil {
			continue
		}

		// Type.Name() follows nested lists ([[T!]!], etc.) and returns the innermost named type.
		fieldDef, ok := schema.Types[field.Type.Name()]
		if !ok {
			continue
		}

		collectInputOrEnum(fieldDef, schema, usedTypes, processedTypes)
	}
}

// collectInputOrEnum classifies def: for an InputObject it collects the fields recursively, and for an Enum it
// records the name. Scalars, objects, and the like are ignored because the model generator does not look them up.
// It is called from both variable definitions and Input fields.
func collectInputOrEnum(def *ast.Definition, schema *ast.Schema, usedTypes, processedTypes map[string]bool) {
	switch def.Kind {
	case ast.InputObject:
		inputObjectFieldsWithCycle(def, schema, usedTypes, processedTypes)
	case ast.Enum:
		usedTypes[def.Name] = true
	default:
	}
}
