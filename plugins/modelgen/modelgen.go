package modelgen

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	goast "go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	gqlgenconfig "github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/plugin/modelgen"

	"github.com/Yamashou/gqlgenc/v3/queryparser"

	"github.com/vektah/gqlparser/v2/ast"
)

// GeneratedModels holds the Go type names generated into the model package.
type GeneratedModels struct {
	Enums   []string
	Structs []string
}

// Generate generates the model file of Input and Enum types and binds the generated types into gqlgenCfg.Models.
// onlyUsed and operationQueryDocuments mean the same as in New. prevalidated reports whether the written model file
// was formatted without syntax errors and needs no redundant AST validation pass.
//
// gqlgen's modelgen also builds models for every object type, interface, and union in the schema, and adds them to
// the binding table before MutateHook discards them. Building rebuilds the definition index of the bound packages
// for each object type, which takes most of modelgen's time on large schemas. gqlgenc generates only Input and Enum
// types, so modelgen is given a schema narrowed to the Input types, Enum types, and scalars to generate.
func Generate(gqlgenCfg *gqlgenconfig.Config, onlyUsed bool, operationQueryDocuments []*ast.QueryDocument) (GeneratedModels, bool, error) {
	schema := gqlgenCfg.Schema

	var usedTypes map[string]bool
	if onlyUsed {
		usedTypes = queryparser.TypesFromQueryDocuments(schema, operationQueryDocuments)
	}

	modelSchema := schemaForUsedModels(schema, usedTypes)
	if !hasModelsToGenerate(modelSchema, gqlgenCfg.Models) {
		bindUnboundScalars(modelSchema, gqlgenCfg.Models)

		return GeneratedModels{}, true, nil
	}

	restoreDefs := compactReferencedDefs(gqlgenCfg, modelSchema)
	defer restoreDefs()

	var (
		generated   GeneratedModels
		savedModels gqlgenconfig.TypeMap
	)
	baseHook := mutateHook(schema, usedTypes)
	plugin := &modelgen.Plugin{
		MutateHook: func(build *modelgen.ModelBuild) *modelgen.ModelBuild {
			build = baseHook(build)

			generated.Enums = make([]string, 0, len(build.Enums))
			for _, enum := range build.Enums {
				if name := boundTypeName(gqlgenCfg.Models, enum.Name); name != "" {
					generated.Enums = append(generated.Enums, name)
				}
			}
			generated.Structs = make([]string, 0, len(build.Models))
			for _, model := range build.Models {
				if name := boundTypeName(gqlgenCfg.Models, model.Name); name != "" {
					generated.Structs = append(generated.Structs, name)
				}
			}

			// MutateConfig calls ReloadAllPackages() after templates.Render, which spawns go list + full AST
			// type-checking on every package in gqlgenCfg.Models (including the newly written model_gen.go).
			// Temporarily clearing Models after all bindings have been recorded makes ReloadAllPackages() a no-op.
			savedModels = gqlgenCfg.Models
			gqlgenCfg.Models = nil

			return build
		},
		FieldHook: modelgen.DefaultFieldMutateHook,
	}

	gqlgenCfg.Schema = modelSchema
	defer func() {
		gqlgenCfg.Schema = schema
		if savedModels != nil {
			gqlgenCfg.Models = savedModels
		}
	}()

	if err := plugin.MutateConfig(gqlgenCfg); err != nil {
		return GeneratedModels{}, false, fmt.Errorf("%s failed: %w", plugin.Name(), err)
	}

	prevalidated, err := groupModelFileImports(gqlgenCfg.Model.Filename)
	if err != nil {
		return GeneratedModels{}, false, fmt.Errorf("%s failed: %w", plugin.Name(), err)
	}

	return generated, prevalidated, nil
}

func hasModelsToGenerate(modelSchema *ast.Schema, models gqlgenconfig.TypeMap) bool {
	for _, def := range modelSchema.Types {
		if def.BuiltIn {
			continue
		}
		if (def.Kind == ast.InputObject || def.Kind == ast.Enum) && !models.UserDefined(def.Name) {
			return true
		}
	}

	return false
}

func bindUnboundScalars(modelSchema *ast.Schema, models gqlgenconfig.TypeMap) {
	for _, def := range modelSchema.Types {
		if def.Kind == ast.Scalar && !models.UserDefined(def.Name) {
			models.Add(def.Name, "github.com/99designs/gqlgen/graphql.String")
		}
	}
}

func boundTypeName(models gqlgenconfig.TypeMap, schemaTypeName string) string {
	entry := models[schemaTypeName]
	if len(entry.Model) == 0 {
		return ""
	}
	_, typeName, found := strings.CutLast(entry.Model[0], ".")
	if !found {
		return ""
	}

	return typeName
}

// ReferencedInputPackages returns the external Go package import paths referenced by fields (including @goField and
// @goExtraField overrides) of InputObject types in schema that are not already user-defined.
func ReferencedInputPackages(schema *ast.Schema, models gqlgenconfig.TypeMap) []string {
	seen := map[string]bool{}
	var paths []string
	addPkg := func(spec string) {
		spec = strings.TrimLeft(spec, "*[]")
		if spec == "" || spec == "any" || spec == "interface{}" || strings.HasPrefix(spec, "map[") {
			return
		}
		pkgPath, _, ok := strings.CutLast(spec, ".")
		if !ok || pkgPath == "" || seen[pkgPath] {
			return
		}
		seen[pkgPath] = true
		paths = append(paths, pkgPath)
	}

	for _, def := range schema.Types {
		if def.Kind != ast.InputObject || models.UserDefined(def.Name) {
			continue
		}
		entry := models[def.Name]
		for _, f := range def.Fields {
			typeName := f.Type.Name()
			if models.UserDefined(typeName) {
				for _, m := range models[typeName].Model {
					addPkg(m)
				}
			}
			if fieldOverride := entry.Fields[f.Name].Type; fieldOverride != "" {
				addPkg(fieldOverride)
			}
		}
		for _, ef := range entry.ExtraFields {
			addPkg(ef.Type)
		}
		for _, ef := range entry.EmbedExtraFields {
			addPkg(ef.Type)
		}
	}

	return paths
}

// compactReferencedDefs temporarily narrows pkg.TypesInfo.Defs of bound packages down to the exact symbols
// modelgen's Binder looks up for modelSchema, and returns a function restoring the package-scope Defs maps.
// gqlgen's modelgen creates a new config.Binder per InputObject, and Binder.indexDefs scans all of pkg.TypesInfo.Defs
// on each InputObject.
func compactReferencedDefs(gqlgenCfg *gqlgenconfig.Config, modelSchema *ast.Schema) func() {
	if gqlgenCfg.Packages == nil {
		return func() {}
	}

	wanted := map[string]map[string]bool{
		"github.com/99designs/gqlgen/graphql": {"Omittable": true},
	}
	addSymbol := func(spec string) {
		if spec == "" || spec == "any" || spec == "interface{}" || strings.HasPrefix(spec, "map[") {
			return
		}
		pkgPath, typeName, ok := strings.CutLast(spec, ".")
		if !ok || pkgPath == "" || typeName == "" {
			return
		}
		syms := wanted[pkgPath]
		if syms == nil {
			syms = map[string]bool{}
			wanted[pkgPath] = syms
		}
		syms[typeName] = true
		syms["Marshal"+typeName] = true
	}

	for _, def := range modelSchema.Types {
		if def.Kind != ast.InputObject || gqlgenCfg.Models.UserDefined(def.Name) {
			continue
		}
		for _, field := range def.Fields {
			typeName := field.Type.Name()
			if gqlgenCfg.Models.UserDefined(typeName) {
				for _, m := range gqlgenCfg.Models[typeName].Model {
					addSymbol(m)
				}
			}
		}
	}

	pkgPaths := slices.Sorted(maps.Keys(wanted))
	gqlgenCfg.Packages.LoadAll(pkgPaths...)
	gqlgenCfg.Packages.LoadAllNames(slices.Concat(pkgPaths, ReferencedInputPackages(modelSchema, gqlgenCfg.Models))...)

	type savedDefs struct {
		pkg  *packages.Package
		defs map[*goast.Ident]types.Object
	}
	var saved []savedDefs
	for _, pkgPath := range pkgPaths {
		pkg := gqlgenCfg.Packages.LoadWithTypes(pkgPath)
		if pkg == nil || pkg.Types == nil || pkg.TypesInfo == nil || len(pkg.TypesInfo.Defs) == 0 {
			continue
		}
		scope := pkg.Types.Scope()
		var scopeDefs map[*goast.Ident]types.Object
		if len(pkg.TypesInfo.Defs) > scope.Len()*2 {
			scopeDefs = make(map[*goast.Ident]types.Object, scope.Len())
			for ident, def := range pkg.TypesInfo.Defs {
				if def != nil && def.Parent() == scope {
					scopeDefs[ident] = def
				}
			}
		} else {
			scopeDefs = pkg.TypesInfo.Defs
		}

		syms := wanted[pkgPath]
		narrow := make(map[*goast.Ident]types.Object, len(syms))
		for ident, def := range scopeDefs {
			if def != nil && def.Parent() == scope && syms[ident.Name] {
				narrow[ident] = def
			}
		}
		pkg.TypesInfo.Defs = narrow
		saved = append(saved, savedDefs{pkg: pkg, defs: scopeDefs})
	}

	return func() {
		for _, entry := range saved {
			entry.pkg.TypesInfo.Defs = entry.defs
		}
	}
}

type parsedImportSpec struct {
	alias string
	path  string
	raw   string
}

// groupModelFileImports groups the imports of filename into standard-library and external packages separated by a
// blank line, matching golang.org/x/tools/imports without spawning go env or reparsing the declarations body.
// It returns prevalidated=true when gqlgen's go/format.Source succeeded on the file.
func groupModelFileImports(filename string) (bool, error) {
	src, err := os.ReadFile(filename)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return true, nil
		}

		return false, fmt.Errorf("read %s: %w", filename, err)
	}

	// When gqlgen's imports.Prune fails (e.g. "*invalid type"), templates.write writes the unformatted source whose
	// reserved import lines have no leading tab. Leave it untouched so validateOutputs reports the exact error line.
	if bytes.Contains(src, []byte("\nimport (\n\"")) {
		return false, nil
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.ImportsOnly)
	if err != nil {
		return false, nil //nolint:nilerr // leave unparsable output to validateOutputs for line-annotated reporting
	}
	if len(file.Decls) == 0 {
		return true, nil
	}

	decl, ok := file.Decls[0].(*goast.GenDecl)
	if !ok || decl.Tok != token.IMPORT || !decl.Lparen.IsValid() || len(decl.Specs) <= 1 {
		return true, nil
	}

	var stdSpecs, extSpecs []parsedImportSpec
	for _, s := range decl.Specs {
		imp, isImport := s.(*goast.ImportSpec)
		if !isImport || imp.Path == nil {
			return true, nil
		}
		path, unquoteErr := strconv.Unquote(imp.Path.Value)
		if unquoteErr != nil {
			return true, nil //nolint:nilerr // keep already-valid file untouched on unexpected literal
		}
		alias := ""
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		item := parsedImportSpec{alias: alias, path: path, raw: imp.Path.Value}
		if isStandardImportPath(path) {
			stdSpecs = append(stdSpecs, item)
		} else {
			extSpecs = append(extSpecs, item)
		}
	}

	// If all imports belong to a single group, go/format.Source already sorted them identically.
	if len(stdSpecs) == 0 || len(extSpecs) == 0 {
		return true, nil
	}

	cmpSpec := func(a, b parsedImportSpec) int {
		if c := cmp.Compare(a.path, b.path); c != 0 {
			return c
		}

		return cmp.Compare(a.alias, b.alias)
	}
	slices.SortFunc(stdSpecs, cmpSpec)
	slices.SortFunc(extSpecs, cmpSpec)

	tokFile := fset.File(decl.Pos())
	start := tokFile.Offset(decl.Pos())
	end := tokFile.Offset(decl.End())

	var grouped bytes.Buffer
	grouped.Grow(end - start + 4)
	grouped.WriteString("import (\n")
	writeImportGroup(&grouped, stdSpecs)
	grouped.WriteByte('\n')
	writeImportGroup(&grouped, extSpecs)
	grouped.WriteByte(')')

	if bytes.Equal(src[start:end], grouped.Bytes()) {
		return true, nil
	}

	f, err := os.OpenFile(filename, os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return false, fmt.Errorf("write %s: %w", filename, err)
	}
	_, wErr1 := f.Write(src[:start])
	_, wErr2 := f.Write(grouped.Bytes())
	_, wErr3 := f.Write(src[end:])
	if closeErr := errors.Join(wErr1, wErr2, wErr3, f.Close()); closeErr != nil {
		return false, fmt.Errorf("write %s: %w", filename, closeErr)
	}

	return true, nil
}

func writeImportGroup(buf *bytes.Buffer, specs []parsedImportSpec) {
	for _, spec := range specs {
		buf.WriteByte('\t')
		if spec.alias != "" {
			buf.WriteString(spec.alias)
			buf.WriteByte(' ')
		}
		buf.WriteString(spec.raw)
		buf.WriteByte('\n')
	}
}

func isStandardImportPath(path string) bool {
	firstSegment, _, _ := strings.Cut(path, "/")

	return !strings.Contains(firstSegment, ".")
}

// schemaForModels returns a copy of schema with its types narrowed to Input types, Enum types, and scalars. It does not modify schema.
func schemaForModels(schema *ast.Schema) *ast.Schema {
	return schemaForUsedModels(schema, nil)
}

func schemaForUsedModels(schema *ast.Schema, usedTypes map[string]bool) *ast.Schema {
	filtered := *schema
	filtered.Types = maps.Collect(func(yield func(string, *ast.Definition) bool) {
		for name, def := range schema.Types {
			switch def.Kind {
			case ast.Scalar:
				if !yield(name, def) {
					return
				}
			case ast.InputObject, ast.Enum:
				if usedTypes == nil || def.BuiltIn || usedTypes[name] {
					if !yield(name, def) {
						return
					}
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
