// Package plugins generates code from the loaded schema and queries.
package plugins

import (
	"context"
	"fmt"
	"slices"

	gqlgenconfig "github.com/99designs/gqlgen/codegen/config"

	"github.com/Yamashou/gqlgenc/v3/codegen"
	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/perf"
	"github.com/Yamashou/gqlgenc/v3/internal/typebind"
	"github.com/Yamashou/gqlgenc/v3/plugins/clientgen"
	"github.com/Yamashou/gqlgenc/v3/plugins/modelgen"
	"github.com/Yamashou/gqlgenc/v3/plugins/querygen"

	"github.com/vektah/gqlparser/v2/ast"
)

// GenerateCode generates the configured outputs (model, query, client).
//
// gqlgenCfg is the gqlgen configuration after type binding (holding the schema, the bindings, and the package
// cache), binder is the binder that resolves bound Go types, queryDocument is the document holding every operation
// and fragment, and operationQueryDocuments are the per-operation documents.
//
// @goFragment is removed from queryDocument (so it does not remain in the Document sent to the server).
func GenerateCode(
	ctx context.Context,
	cfg *config.Config,
	gqlgenCfg *gqlgenconfig.Config,
	binder *typebind.Binder,
	queryDocument *ast.QueryDocument,
	operationQueryDocuments []*ast.QueryDocument,
) error {
	// modelgen (a gqlgen plugin)
	if cfg.ModelGen.IsDefined() {
		endWarm := perf.Region(ctx, "GenerateCode/warmPackageNames")
		warmPackageNames(cfg, gqlgenCfg)
		endWarm()

		endModelgen := perf.Region(ctx, "GenerateCode/modelgen")
		err := modelgen.Generate(gqlgenCfg, cfg.ModelOnlyUsed, operationQueryDocuments)
		endModelgen()
		if err != nil {
			return err //nolint:wrapcheck // modelgen.Generate returns the error prefixed with the plugin name
		}
		// Writing model_gen.go changes the contents of the model package, so evict it from the binder's cache.
		// In configurations that also list the model output location in bind.type.packages (e.g. hand-written code
		// in the same package refers to generated types), codegen's type resolution would otherwise see the cache
		// loaded during autobind, in its broken state before the models were generated.
		// gqlgen's Packages cache has already been reloaded by ReloadAllPackages() inside modelgen, so the next
		// load gets the post-generation state through the fallback.
		binder.Evict(cfg.ModelGen.ImportPath)
	}

	// Take the binding table after modelgen so it includes the bindings of the models modelgen generated.
	models := boundGoTypes(gqlgenCfg.Models)

	// After type generation reads @goFragment(type:), remove @goFragment from the AST before generating the
	// Document, so it does not remain in the Document sent to the server.
	endResponseTypes := perf.Region(ctx, "GenerateCode/responseTypes")
	responseTypes, err := codegen.NewGoTypeGenerator(cfg, gqlgenCfg.Schema, models, binder).CreateResponseTypes(queryDocument.Operations)
	endResponseTypes()
	if err != nil {
		return fmt.Errorf("failed to create go types: %w", err)
	}

	codegen.StripGoFragmentDirectives(queryDocument)

	endOperations := perf.Region(ctx, "GenerateCode/operations")
	operations, err := codegen.NewOperationGenerator(models, binder).CreateOperations(queryDocument, operationQueryDocuments)
	endOperations()
	if err != nil {
		return fmt.Errorf("failed to create operations: %w", err)
	}

	// querygen
	if cfg.QueryGen.IsDefined() {
		endQuerygen := perf.Region(ctx, "GenerateCode/querygen")
		err := querygen.Generate(cfg, operations, responseTypes)
		endQuerygen()
		if err != nil {
			return fmt.Errorf("querygen failed: %w", err)
		}
	}

	// clientgen
	if cfg.ClientGen.IsDefined() {
		endClientgen := perf.Region(ctx, "GenerateCode/clientgen")
		err := clientgen.Generate(cfg, operations)
		endClientgen()
		if err != nil {
			return fmt.Errorf("clientgen failed: %w", err)
		}
	}

	return nil
}

// boundGoTypes extracts from gqlgen's binding table the bound Go type ("import/path.TypeName") for each schema type
// name. For types with multiple bound types (the built-in Int binds to int, int64, and int32), the first one is
// used. Types without a bound type are excluded.
func boundGoTypes(models gqlgenconfig.TypeMap) map[string]string {
	goTypes := make(map[string]string, len(models))
	for typeName, entry := range models {
		if len(entry.Model) > 0 {
			goTypes[typeName] = entry.Model[0]
		}
	}

	return goTypes
}

// warmPackageNames prefetches, in a single go list, the name resolution of the packages the model file imports
// (the packages of bound types). If gqlgen's modelgen resolved them one by one while rendering the template, it
// would start a go list subprocess for each referenced package. Packages already loaded by autobind and others only
// have their names copied from the cache without starting a subprocess, so this runs at this point, before
// generation's writes evict them.
//
// querygen and clientgen take package names from type information, so they need no prefetching.
func warmPackageNames(cfg *config.Config, gqlgenCfg *gqlgenconfig.Config) {
	gqlgenCfg.Packages.LoadAllNames(slices.Concat(cfg.TypeAutobind, gqlgenCfg.Models.ReferencedPackages())...)
}
