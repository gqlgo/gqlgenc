// Package plugins generates code from the loaded schema and queries.
package plugins

import (
	"context"
	"fmt"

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

// GenerateCode generates the configured outputs (model, query, client) and returns the filenames whose generated
// Go syntax has already been verified during emission.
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
) (map[string]bool, error) {
	prevalidated := make(map[string]bool, 3)

	// modelgen (a gqlgen plugin)
	if cfg.ModelGen.IsDefined() {
		endModelgen := perf.Region(ctx, "GenerateCode/modelgen")
		generatedModels, modelValid, err := modelgen.Generate(gqlgenCfg, cfg.ModelOnlyUsed, operationQueryDocuments)
		endModelgen()
		if err != nil {
			return nil, err //nolint:wrapcheck // modelgen.Generate returns the error prefixed with the plugin name
		}
		if modelValid {
			prevalidated[cfg.ModelGen.Filename] = true
		}
		// Writing model_gen.go changes the contents of the model package, so evict any stale pre-generation package
		// from the binder's cache (e.g. in self-referencing layouts where bind.type.packages includes the model
		// package) and register the generated Input / Enum types directly in memory.
		binder.Evict(cfg.ModelGen.ImportPath)
		binder.RegisterGeneratedTypes(cfg.ModelGen.Pkg(), generatedModels.Enums, generatedModels.Structs)
	}

	// Take the binding table after modelgen so it includes the bindings of the models modelgen generated.
	models := boundGoTypes(gqlgenCfg.Models)

	// After type generation reads @goFragment(type:), remove @goFragment from the AST before generating the
	// Document, so it does not remain in the Document sent to the server.
	endResponseTypes := perf.Region(ctx, "GenerateCode/responseTypes")
	responseTypes, err := codegen.NewGoTypeGenerator(cfg, gqlgenCfg.Schema, models, binder).CreateResponseTypes(queryDocument.Operations)
	endResponseTypes()
	if err != nil {
		return nil, fmt.Errorf("failed to create go types: %w", err)
	}

	codegen.StripGoFragmentDirectives(queryDocument)

	endOperations := perf.Region(ctx, "GenerateCode/operations")
	operations, err := codegen.NewOperationGenerator(models, binder).CreateOperations(queryDocument, operationQueryDocuments)
	endOperations()
	if err != nil {
		return nil, fmt.Errorf("failed to create operations: %w", err)
	}

	// querygen and clientgen write independent files and read-only inputs, so run them concurrently when both are set.
	if cfg.QueryGen.IsDefined() && cfg.ClientGen.IsDefined() {
		type genResult struct {
			valid bool
			err   error
		}
		clientCh := make(chan genResult, 1)
		go func() {
			defer perf.Region(ctx, "GenerateCode/clientgen")()
			valid, clientErr := clientgen.Generate(cfg, operations)
			clientCh <- genResult{valid: valid, err: clientErr}
		}()

		endQuerygen := perf.Region(ctx, "GenerateCode/querygen")
		queryValid, queryErr := querygen.Generate(cfg, operations, responseTypes)
		endQuerygen()

		clientRes := <-clientCh
		if queryErr != nil {
			return nil, fmt.Errorf("querygen failed: %w", queryErr)
		}
		if clientRes.err != nil {
			return nil, fmt.Errorf("clientgen failed: %w", clientRes.err)
		}
		if queryValid {
			prevalidated[cfg.QueryGen.Filename] = true
		}
		if clientRes.valid {
			prevalidated[cfg.ClientGen.Filename] = true
		}

		return prevalidated, nil
	}

	// querygen
	if cfg.QueryGen.IsDefined() {
		endQuerygen := perf.Region(ctx, "GenerateCode/querygen")
		valid, err := querygen.Generate(cfg, operations, responseTypes)
		endQuerygen()
		if err != nil {
			return nil, fmt.Errorf("querygen failed: %w", err)
		}
		if valid {
			prevalidated[cfg.QueryGen.Filename] = true
		}
	}

	// clientgen
	if cfg.ClientGen.IsDefined() {
		endClientgen := perf.Region(ctx, "GenerateCode/clientgen")
		valid, err := clientgen.Generate(cfg, operations)
		endClientgen()
		if err != nil {
			return nil, fmt.Errorf("clientgen failed: %w", err)
		}
		if valid {
			prevalidated[cfg.ClientGen.Filename] = true
		}
	}

	return prevalidated, nil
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
