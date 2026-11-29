package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	gqlgenconfig "github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/plugin/federation"

	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/perf"
	"github.com/Yamashou/gqlgenc/v3/internal/typebind"
	"github.com/Yamashou/gqlgenc/v3/introspection"
	"github.com/Yamashou/gqlgenc/v3/queryparser"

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
	if c.gqlgen != nil && c.gqlgen.Packages != nil {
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
		sortSchemaImplements(schema)
		queryparser.PrepareSchema(schema)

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
	schema, err := gqlparser.LoadSchema(sources...)
	if err != nil {
		return nil, fmt.Errorf("load local schema failed: %w", err)
	}
	if schema.Query == nil {
		schema.Query = &ast.Definition{Kind: ast.Object, Name: "Query"}
		schema.Types["Query"] = schema.Query
	}
	sortSchemaImplements(schema)
	queryparser.PrepareSchema(schema)

	return schema, nil
}

func sortSchemaImplements(schema *ast.Schema) {
	for _, implements := range schema.Implements {
		if !slices.IsSortedFunc(implements, compareDefinitionsByName) {
			slices.SortFunc(implements, compareDefinitionsByName)
		}
	}
}

func compareDefinitionsByName(a, b *ast.Definition) int {
	return strings.Compare(a.Name, b.Name)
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

// newGQLGenConfig constructs the internal gqlgen configuration for cfg and schema.
func newGQLGenConfig(cfg *config.Config, schema *ast.Schema, models gqlgenconfig.TypeMap) *gqlgenconfig.Config {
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

	return &gqlgenconfig.Config{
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
		// Skip golang.org/x/tools/imports.Process (which spawns go env and reparses the entire file);
		// plugins/modelgen groups standard vs external imports on the import block directly.
		SkipImportGrouping: new(true),
		UseBufferPooling:   new(true),
		Directives:         make(map[string]gqlgenconfig.DirectiveConfig),
		Exec:               gqlgenconfig.ExecConfig{Filename: unusedGen.Filename, Package: unusedGen.Package},
		Resolver:           gqlgenconfig.ResolverConfig{Filename: unusedGen.Filename, Package: unusedGen.Package},
		Federation:         unusedGen,
	}
}

// bindTypes binds the schema types to Go types. It builds a gqlgen configuration, runs Init() when model generation
// is enabled (otherwise populating schema bindings directly in memory), and binds types with the same names from the
// packages in bind.type.packages. The returned gqlgen configuration holds the binding results (Models), the schema
// (Schema), and the package cache (Packages), and is used by code generation.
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

	gqlgenCfg := newGQLGenConfig(cfg, schema, models)
	if cache.gqlgen != nil && cache.gqlgen.Packages != nil {
		gqlgenCfg.Packages = cache.gqlgen.Packages
	}

	if cfg.ModelGen.IsDefined() {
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

		// Reuse the packages gqlgen loaded in Init (graphql / introspection / the bound types of bind.type.named) as
		// the fallback, except for the model output package itself (whose generated types are registered in memory).
		modelImportPath := cfg.ModelGen.ImportPath
		cache.binder.SetFallback(func(importPath string) *packages.Package {
			if importPath == modelImportPath {
				return nil
			}
			return gqlgenCfg.Packages.LoadWithTypes(importPath)
		})
	} else {
		endBinderLoad := perf.Region(ctx, "bindTypes/binder.Load")
		loadErr := cache.binder.Load(slices.Concat(cfg.TypeAutobind, cfg.FragmentAutobind)...)
		endBinderLoad()

		initErr := initSchemaModelsWithoutModelGen(schema, gqlgenCfg)
		cache.gqlgen = gqlgenCfg

		if loadErr != nil {
			return nil, fmt.Errorf("load bound packages failed: %w", loadErr)
		}
		if initErr != nil {
			return nil, fmt.Errorf("generating core failed: %w", initErr)
		}
	}

	// A nonexistent package is loaded as an empty package, and looking up bindings in it silently finds nothing.
	// bind.fragment.packages is consulted only when binding fragments, so check them all here.
	if err := cache.binder.RequireModules(slices.Concat(cfg.TypeAutobind, cfg.FragmentAutobind)); err != nil {
		return nil, fmt.Errorf("bound packages: %w", err)
	}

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

	sortSchemaImplements(schema)

	return gqlgenCfg, nil
}

// initSchemaModelsWithoutModelGen performs the schema-directive (@goModel, @goEnum) and built-in scalar registration
// of gqlgen's Config.Init() in memory when modelgen is disabled, avoiding gqlgen's two go list subprocesses.
func initSchemaModelsWithoutModelGen(schema *ast.Schema, gqlgenCfg *gqlgenconfig.Config) error {
	for _, d := range []string{
		gqlgenconfig.DirGoModel,
		gqlgenconfig.DirGoExtraField,
		gqlgenconfig.DirGoField,
		gqlgenconfig.DirGoTag,
		gqlgenconfig.DirGoEnum,
		gqlgenconfig.DirInlineArguments,
	} {
		gqlgenCfg.Directives[d] = gqlgenconfig.DirectiveConfig{SkipRuntime: true}
	}

	for _, schemaType := range schema.Types {
		if gqlgenCfg.IsRoot(schemaType) {
			continue
		}
		injectGoModelDirective(schemaType, gqlgenCfg.Models)
		injectGoEnumDirectives(schemaType, gqlgenCfg.Models)
	}

	injectBuiltinModels(schema, gqlgenCfg.Models)

	if err := gqlgenCfg.Models.Check(); err != nil {
		return fmt.Errorf("config.models: %w", err)
	}

	return nil
}

func injectGoModelDirective(schemaType *ast.Definition, models gqlgenconfig.TypeMap) {
	bd := schemaType.Directives.ForName(gqlgenconfig.DirGoModel)
	if bd == nil {
		return
	}

	if ma := bd.Arguments.ForName(gqlgenconfig.DirArgModel); ma != nil {
		if mv, err := ma.Value.Value(nil); err == nil {
			if s, ok := mv.(string); ok {
				models.Add(schemaType.Name, s)
			}
		}
	}

	if ma := bd.Arguments.ForName(gqlgenconfig.DirArgModels); ma != nil {
		if mvs, err := ma.Value.Value(nil); err == nil {
			if list, ok := mvs.([]any); ok {
				for _, mv := range list {
					if s, ok := mv.(string); ok {
						models.Add(schemaType.Name, s)
					}
				}
			}
		}
	}

	if fg := bd.Arguments.ForName(gqlgenconfig.DirArgForceGenerate); fg != nil {
		if mv, err := fg.Value.Value(nil); err == nil {
			if b, ok := mv.(bool); ok {
				models.ForceGenerate(schemaType.Name, b)
			}
		}
	}
}

func injectGoEnumDirectives(schemaType *ast.Definition, models gqlgenconfig.TypeMap) {
	if schemaType.Kind != ast.Enum || strings.HasPrefix(schemaType.Name, "__") {
		return
	}

	var values map[string]gqlgenconfig.EnumValue
	for _, value := range schemaType.EnumValues {
		directive := value.Directives.ForName(gqlgenconfig.DirGoEnum)
		if directive == nil {
			continue
		}
		arg := directive.Arguments.ForName(gqlgenconfig.DirArgValue)
		if arg == nil {
			continue
		}
		v, err := arg.Value.Value(nil)
		if err != nil {
			continue
		}
		s, ok := v.(string)
		if !ok {
			continue
		}
		if values == nil {
			values = make(map[string]gqlgenconfig.EnumValue)
		}
		values[value.Name] = gqlgenconfig.EnumValue{Value: s}
	}

	if len(values) > 0 {
		entry := models[schemaType.Name]
		entry.EnumValues = values
		models[schemaType.Name] = entry
	}
}

const graphqlStringModel = "github.com/99designs/gqlgen/graphql.String"

func injectBuiltinModels(schema *ast.Schema, models gqlgenconfig.TypeMap) {
	builtins := gqlgenconfig.TypeMap{
		"__Directive":         {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql/introspection.Directive"}},
		"__DirectiveLocation": {Model: gqlgenconfig.StringList{graphqlStringModel}},
		"__Type":              {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql/introspection.Type"}},
		"__TypeKind":          {Model: gqlgenconfig.StringList{graphqlStringModel}},
		"__Field":             {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql/introspection.Field"}},
		"__EnumValue":         {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql/introspection.EnumValue"}},
		"__InputValue":        {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql/introspection.InputValue"}},
		"__Schema":            {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql/introspection.Schema"}},
		"Float":               {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql.FloatContext"}},
		"String":              {Model: gqlgenconfig.StringList{graphqlStringModel}},
		"Boolean":             {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql.Boolean"}},
		"Int": {
			Model: gqlgenconfig.StringList{
				"github.com/99designs/gqlgen/graphql.Int",
				"github.com/99designs/gqlgen/graphql.Int32",
				"github.com/99designs/gqlgen/graphql.Int64",
			},
		},
		"ID": {
			Model: gqlgenconfig.StringList{
				"github.com/99designs/gqlgen/graphql.ID",
				"github.com/99designs/gqlgen/graphql.IntID",
			},
		},
	}
	for typeName, entry := range builtins {
		if !models.Exists(typeName) {
			models[typeName] = entry
		}
	}

	extraBuiltins := gqlgenconfig.TypeMap{
		"Int64": {
			Model: gqlgenconfig.StringList{
				"github.com/99designs/gqlgen/graphql.Int",
				"github.com/99designs/gqlgen/graphql.Int64",
			},
		},
		"Time":   {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql.Time"}},
		"Map":    {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql.Map"}},
		"Upload": {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql.Upload"}},
		"Any":    {Model: gqlgenconfig.StringList{"github.com/99designs/gqlgen/graphql.Any"}},
	}
	for typeName, entry := range extraBuiltins {
		if t, ok := schema.Types[typeName]; !models.Exists(typeName) && ok && t.Kind == ast.Scalar {
			models[typeName] = entry
		}
	}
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
			models.Add(t.Name, graphqlStringModel)
		}
	}
}
