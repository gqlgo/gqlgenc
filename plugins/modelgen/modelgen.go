package modelgen

import (
	"fmt"
	"maps"

	gqlgenconfig "github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/plugin/modelgen"

	"github.com/Yamashou/gqlgenc/v3/queryparser"

	"github.com/vektah/gqlparser/v2/ast"
)

// Generate generates the model file of Input and Enum types and binds the generated types into gqlgenCfg.Models.
// onlyUsed and operationQueryDocuments mean the same as in New.
//
// gqlgen's modelgen also builds models for every object type, interface, and union in the schema, and adds them to
// the binding table before MutateHook discards them. Building rebuilds the definition index of the bound packages
// for each object type, which takes most of modelgen's time on large schemas. gqlgenc generates only Input and Enum
// types, so modelgen is given a schema with only Input types, Enum types, and scalars (the only kinds an Input
// type's fields can refer to).
func Generate(gqlgenCfg *gqlgenconfig.Config, onlyUsed bool, operationQueryDocuments []*ast.QueryDocument) error {
	schema := gqlgenCfg.Schema
	plugin := New(schema, onlyUsed, operationQueryDocuments)

	gqlgenCfg.Schema = schemaForModels(schema)
	defer func() {
		gqlgenCfg.Schema = schema
	}()

	if err := plugin.MutateConfig(gqlgenCfg); err != nil {
		return fmt.Errorf("%s failed: %w", plugin.Name(), err)
	}

	return nil
}

// schemaForModels returns a copy of schema with its types narrowed to Input types, Enum types, and scalars. It does not modify schema.
func schemaForModels(schema *ast.Schema) *ast.Schema {
	filtered := *schema
	filtered.Types = maps.Collect(func(yield func(string, *ast.Definition) bool) {
		for name, def := range schema.Types {
			switch def.Kind {
			case ast.InputObject, ast.Enum, ast.Scalar:
				if !yield(name, def) {
					return
				}
			case ast.Object, ast.Interface, ast.Union:
			}
		}
	})

	return &filtered
}

// New returns a gqlgen modelgen that generates only Input and Enum types. If onlyUsed is true, it narrows them to
// the types used by the queries in operationQueryDocuments.
func New(schema *ast.Schema, onlyUsed bool, operationQueryDocuments []*ast.QueryDocument) *modelgen.Plugin {
	// With generate.model.onlyUsed: false, disable the usage filter and generate every Input / Enum type in the
	// schema (usedTypes is nil = no filter).
	var usedTypes map[string]bool
	if onlyUsed {
		usedTypes = queryparser.TypesFromQueryDocuments(schema, operationQueryDocuments)
	}

	return &modelgen.Plugin{
		MutateHook: mutateHook(schema, usedTypes),
		FieldHook:  modelgen.DefaultFieldMutateHook,
	}
}

// mutateHook filters ModelBuild so that only Input and Enum types are generated.
// If usedTypes is non-nil, it further narrows them to the types used by the queries.
// The shape of responses is expressed by querygen's dedicated types, so the client never refers to models of the
// schema's Object / Interface / Union types. The only schema-derived types the client refers to are Input and Enum.
func mutateHook(schema *ast.Schema, usedTypes map[string]bool) func(b *modelgen.ModelBuild) *modelgen.ModelBuild {
	used := func(name string) bool {
		return usedTypes == nil || usedTypes[name]
	}

	return func(build *modelgen.ModelBuild) *modelgen.ModelBuild {
		// Input
		inputObjects := make([]*modelgen.Object, 0, len(build.Models))
		for _, model := range build.Models {
			typeDef := schema.Types[model.Name]
			if typeDef != nil && typeDef.Kind == ast.InputObject && used(model.Name) {
				inputObjects = append(inputObjects, model)
			}
		}
		build.Models = inputObjects

		// enum
		enums := make([]*modelgen.Enum, 0, len(build.Enums))
		for _, enum := range build.Enums {
			if used(enum.Name) {
				enums = append(enums, enum)
			}
		}
		build.Enums = enums

		// Interface / Union
		// Interface and Union models go into build.Interfaces rather than build.Models, so set it to nil here
		// to exclude them from generation.
		build.Interfaces = nil

		return build
	}
}
