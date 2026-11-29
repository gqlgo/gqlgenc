package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	gqlgenconfig "github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/plugin/federation"

	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/perf"
	"github.com/Yamashou/gqlgenc/v3/internal/typebind"
	"github.com/Yamashou/gqlgenc/v3/introspection"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// packageCache holds the results of loading Go packages. It is reused when one process handles multiple
// configurations, to avoid redoing go list and type checking. It is not thread-safe, so configurations are
// processed serially.
type packageCache struct {
	// gqlgen is the gqlgen configuration most recently built by bindTypes. It is held to carry its Packages
	// (the package cache with source type checking) over to the next configuration. The type of Packages lives
	// in a gqlgen internal package and cannot be named, so the whole configuration is held. It is nil until the
	// first bindTypes.
	gqlgen *gqlgenconfig.Config
	// binder is a lightweight loader that reads only export data. It is used to resolve types for autobind and codegen.
	binder *typebind.Binder
}

// newPackageCache returns a packageCache that has loaded nothing.
func newPackageCache() *packageCache {
	return &packageCache{gqlgen: nil, binder: typebind.New()}
}

// evict removes the package of the output location output from both caches so that the next load rereads it
// from the current files.
func (c *packageCache) evict(output *config.PackageConfig) {
	if c.gqlgen != nil {
		c.gqlgen.Packages.Evict(output.ImportPath)
	}

	if dir, err := filepath.Abs(output.Dir()); err == nil {
		c.binder.EvictDir(dir)
	}
}

// loadSchema loads the schema of the configuration. If schema.endpoint is set, it fetches the schema from the
// server via introspection; otherwise it reads the files in schema.files.
//
// Precondition: cfg was returned by config.LoadConfig and has either Endpoint or SchemaFiles.
func loadSchema(ctx context.Context, cfg *config.Config) (*ast.Schema, error) {
	if cfg.Endpoint != nil {
		schema, err := introspection.LoadRemoteSchema(ctx, cfg.Endpoint.URL, http.Header(cfg.Endpoint.Headers))
		if err != nil {
			return nil, fmt.Errorf("introspect schema failed: %w", err)
		}

		return schema, nil
	}

	sources, err := schemaFileSources(cfg.SchemaFiles)
	if err != nil {
		return nil, err
	}

	// When schema.federation.version is set, add the definitions of federation directives such as @key to the
	// schema sources.
	if cfg.FederationVersion != 0 {
		fedPlugin, err := federation.New(cfg.FederationVersion, &gqlgenconfig.Config{})
		if err != nil {
			return nil, fmt.Errorf("failed to create federation plugin: %w", err)
		}

		federationSources, err := fedPlugin.InjectSourcesEarly()
		if err != nil {
			return nil, fmt.Errorf("failed to inject federation directives: %w", err)
		}

		sources = append(sources, federationSources...)
	}

	// Do not use gqlgen's LoadSchema. It unconditionally rebuilds the Packages cache and immediately runs go list
	// for preloading, so the cache reused across configurations would be thrown away for each configuration.
	// The essential work is only gqlparser.LoadSchema and filling in the Query type, so do it directly here.
	// Validation is done by Init() in bindTypes.
	schema, err := gqlparser.LoadSchema(sources...)
	if err != nil {
		return nil, fmt.Errorf("load local schema failed: %w", err)
	}
	if schema.Query == nil {
		schema.Query = &ast.Definition{Kind: ast.Object, Name: "Query"}
		schema.Types["Query"] = schema.Query
	}

	return schema, nil
}

// schemaFileSources reads the schema files and turns them into gqlparser sources.
func schemaFileSources(schemaFilenames []string) ([]*ast.Source, error) {
	sources := make([]*ast.Source, 0, len(schemaFilenames))

	for _, schemaFilename := range schemaFilenames {
		schemaFilename = filepath.ToSlash(schemaFilename)

		schemaRaw, err := os.ReadFile(schemaFilename)
		if err != nil {
			return nil, fmt.Errorf("unable to open schema: %w", err)
		}

		sources = append(sources, &ast.Source{Name: schemaFilename, Input: string(schemaRaw)})
	}

	return sources, nil
}

// bindTypes binds the schema types to Go types. It builds a gqlgen configuration, runs Init(), and binds types
// with the same names from the packages in bind.type.packages. The returned gqlgen configuration holds the binding
// results (Models), the schema (Schema), and the package cache (Packages), and is used by code generation.
//
// The gqlgen configuration is not exposed to users; the values v3 always uses are fixed here.
//
// Precondition: the caller has moved the previous generated code (the model / query / client output files) out of
// the output locations. If it remains, Init() and autobind pick up the previous generated types as bound types.
// Postcondition: even on error, cache.gqlgen becomes this run's gqlgen configuration.
func bindTypes(ctx context.Context, cfg *config.Config, schema *ast.Schema, cache *packageCache) (*gqlgenconfig.Config, error) {
	// Turn the configured bindings (bind.type.named) into gqlgen's binding table. Init() and autobind add bindings to this table.
	models := make(gqlgenconfig.TypeMap, len(cfg.Models))
	for typeName, goType := range cfg.Models {
		models.Add(typeName, goType)
	}

	// Output location for exec / resolver / federation, which gqlgen requires but client generation does not use.
	// gqlgen's Init() requires outputs in the same directory as the model to have the same package name. When
	// Package is empty, gqlgen derives it from the directory at Init() time, while cfg.ModelGen.Package was decided
	// at configuration load time (from the package clause of a Go file that was there, such as the previous
	// output). Once the previous output is moved out, a directory without other Go files yields the directory name
	// instead (directive_test_x vs directivetestx), and Init() fails. So put them next to the model with the
	// model's package name. Without a model, nothing is compared, and gqlgen derives the name from the current
	// directory.
	unusedGen := gqlgenconfig.PackageConfig{Filename: "generated.go"}
	if cfg.ModelGen.IsDefined() {
		unusedGen = gqlgenconfig.PackageConfig{
			Filename: filepath.Join(cfg.ModelGen.Dir(), "generated.go"),
			Package:  cfg.ModelGen.Package,
		}
	}

	gqlgenCfg := &gqlgenconfig.Config{
		Schema: schema,
		Model:  gqlgenconfig.PackageConfig{Filename: cfg.ModelGen.Filename, Package: cfg.ModelGen.Package},
		Models: models,
		// With json/v2, omitzero handles omitting undefined, so omitempty is unnecessary. Disable it explicitly so
		// the tags of nullable model fields are only omitzero, the same as OperationVars.
		StructTag:                   "json",
		StructFieldsAlwaysPointers:  false,
		NullableInputOmittable:      true,
		EnableModelJsonOmitzeroTag:  new(true),
		EnableModelJsonOmitemptyTag: new(false),
		Directives:                  make(map[string]gqlgenconfig.DirectiveConfig),
		Exec:                        gqlgenconfig.ExecConfig{Filename: unusedGen.Filename, Package: unusedGen.Package},
		Resolver:                    gqlgenconfig.ResolverConfig{Filename: unusedGen.Filename, Package: unusedGen.Package},
		Federation:                  unusedGen,
	}
	// Init() creates Packages only when it is nil, so passing the previous configuration's cache needs only one
	// go list and type check. templates.Render evicts packages rewritten by generation, so reusing it is safe.
	if cache.gqlgen != nil {
		gqlgenCfg.Packages = cache.gqlgen.Packages
	}

	// autobind is done not with gqlgen (a heavy load with source type checking) but with the binder, which reads
	// only export data. Type resolution in codegen also uses this binder.
	//
	// Loading the bound packages and gqlgen's Init() are both dominated by waiting on go list subprocesses and are
	// independent of each other (the binder touches only its own maps, Init only gqlgen's Packages), so they run
	// concurrently. Setting the fallback and Autobind happen after both finish.
	loadErrCh := make(chan error, 1)
	go func() {
		defer perf.Region(ctx, "bindTypes/binder.Load")()
		loadErrCh <- cache.binder.Load(slices.Concat(cfg.TypeAutobind, cfg.FragmentAutobind)...)
	}()

	endInit := perf.Region(ctx, "bindTypes/gqlgen.Init")
	initErr := gqlgenCfg.Init()
	endInit()
	cache.gqlgen = gqlgenCfg

	if err := <-loadErrCh; err != nil {
		return nil, fmt.Errorf("load bound packages failed: %w", err)
	}
	if initErr != nil {
		return nil, fmt.Errorf("generating core failed: %w", initErr)
	}
	// A nonexistent package is loaded as an empty package, and looking up bindings in it silently finds nothing.
	// bind.fragment.packages is consulted only when binding fragments, so check them all here.
	if err := cache.binder.RequireModules(slices.Concat(cfg.TypeAutobind, cfg.FragmentAutobind)); err != nil {
		return nil, fmt.Errorf("bound packages: %w", err)
	}

	// Reuse the packages gqlgen loaded in Init (graphql / introspection / the bound types of bind.type.named) as the
	// fallback, so they are not loaded twice.
	cache.binder.SetFallback(gqlgenCfg.Packages.LoadWithTypes)

	endAutobind := perf.Region(ctx, "bindTypes/autobind")
	err := autobind(cache.binder, schema, gqlgenCfg.Models, cfg.Models, cfg.TypeAutobind)
	endAutobind()
	if err != nil {
		return nil, fmt.Errorf("autobind failed: %w", err)
	}

	// When no model is generated, modelgen does not run, so fill in the defaults for custom scalars.
	if !cfg.ModelGen.IsDefined() {
		bindDefaultScalars(schema, gqlgenCfg.Models)
	}

	// sort Implements to ensure a deterministic output
	for _, implements := range schema.Implements {
		slices.SortFunc(implements, func(a, b *ast.Definition) int {
			return strings.Compare(a.Name, b.Name)
		})
	}

	return gqlgenCfg, nil
}

// autobind does what gqlgen's Config.autobind does, using the binder that reads only export data.
// It binds schema types that have no explicit binding to Go types with the same names in the autobind packages.
// It also rewrites short-form bindings of the form "packagename.TypeName" into the form that includes the import
// path.
//
// An explicit binding is one in bind.type.named (named) or a @goModel directive in the schema. gqlgen runs autobind
// before injecting the built-in bindings (ID, String, Int, ...), but here autobind runs after Init(), which has
// already injected them. So a built-in binding is not treated as explicit: a same-named type in the autobind
// packages (e.g. domain.ID) replaces it, giving the same result as gqlgen.
func autobind(binder *typebind.Binder, schema *ast.Schema, models gqlgenconfig.TypeMap, named map[string]string, autobindPkgs []string) error {
	if len(autobindPkgs) == 0 {
		return nil
	}

	for _, t := range schema.Types {
		if _, ok := named[t.Name]; ok {
			continue
		}
		if t.Directives.ForName(gqlgenconfig.DirGoModel) != nil || models[t.Name].ForceGenerate {
			continue
		}

		goType, err := binder.AutobindType(t.Name, autobindPkgs)
		if err != nil {
			return err //nolint:wrapcheck // the error names the package that cannot be loaded, and the caller bindTypes adds context
		}
		if goType != "" {
			// Replace instead of models.Add, which would append to the built-in binding and keep it first.
			entry := models[t.Name]
			entry.Model = gqlgenconfig.StringList{goType}
			models[t.Name] = entry
		}
	}

	for _, entry := range models {
		if entry.ForceGenerate {
			continue
		}
		// entry is a copy, but its Model slice points to the same array as the table, so assigning to elements reaches the table.
		for i, binding := range entry.Model {
			if qualified, ok := binder.QualifyShortBinding(binding, autobindPkgs); ok {
				entry.Model[i] = qualified
			}
		}
	}

	return nil
}

// bindDefaultScalars binds the custom scalars in schema that have no model bound yet to graphql.String.
// This matches the default gqlgen modelgen gives to non-user-defined scalars (the b.Scalars binding in
// plugin/modelgen), and is used to apply the same default in configurations where modelgen does not run
// (no model is generated).
//
// Scalars already bound by autobind / models: / built-ins are UserDefined and are skipped; when a corresponding
// type exists, binding to that type takes precedence.
func bindDefaultScalars(schema *ast.Schema, models gqlgenconfig.TypeMap) {
	for _, t := range schema.Types {
		if t.Kind == ast.Scalar && !models.UserDefined(t.Name) {
			models.Add(t.Name, "github.com/99designs/gqlgen/graphql.String")
		}
	}
}
