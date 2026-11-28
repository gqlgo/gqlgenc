// Package typebind is a lightweight package loader for autobind and Go type resolution.
// gqlgen's binder loads with a mode that includes NeedSyntax | NeedTypesInfo, which parses and type-checks the
// source of the target packages, but gqlgenc only needs to resolve "import path + type name -> types.Type", so it
// loads with NeedTypes (export data) only.
package typebind

import (
	"errors"
	"fmt"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
)

// ErrTypeNotFound means the bound package has no type with the given name.
var ErrTypeNotFound = errors.New("unable to find type")

// Go types for bindings without a package ("map[string]any", "any").
var (
	mapType = types.NewMap(types.Typ[types.String], types.Universe.Lookup("any").Type())
	anyType = types.Universe.Lookup("any").Type()
)

// loadMode reads only type information from export data. Without NeedSyntax, x/tools does not type-check the
// source and uses the export data produced by go list -export. NeedModule is used to check whether an autobind
// package exists (that it is not a package belonging to no module).
const loadMode = packages.NeedName | packages.NeedFiles | packages.NeedTypes | packages.NeedModule

// Binder holds the loaded packages by import path. It is not thread-safe.
type Binder struct {
	pkgs      map[string]*packages.Package
	dirToPath map[string]string
	fallback  func(importPath string) *packages.Package
}

func New() *Binder {
	return &Binder{pkgs: map[string]*packages.Package{}, dirToPath: map[string]string{}}
}

// SetFallback sets where to resolve packages that are not in the binder's own cache. Passing gqlgen's
// Packages.LoadWithTypes reuses the packages gqlgen already loaded in Init (graphql / introspection / the
// bound types of named bindings) without loading them twice.
func (b *Binder) SetFallback(fallback func(importPath string) *packages.Package) {
	b.fallback = fallback
}

// Evict removes the package importPath from the cache. Unlike EvictDir, it can also remove the negative cache
// entry (nil) of a failed load. It is used so that later processing within the same config reloads, in its
// post-generation state, a package whose files were rewritten by generation.
func (b *Binder) Evict(importPath string) {
	pkg, ok := b.pkgs[importPath]
	if !ok {
		return
	}
	delete(b.pkgs, importPath)
	if pkg != nil && pkg.Dir != "" {
		delete(b.dirToPath, pkg.Dir)
	}
}

// EvictDir removes the package in dir from the cache, so that a later config binding a package whose files were
// rewritten by generation reloads it in its post-generation state.
func (b *Binder) EvictDir(dir string) {
	path, ok := b.dirToPath[dir]
	if !ok {
		return
	}
	delete(b.pkgs, path)
	delete(b.dirToPath, dir)
}

// Load loads the import paths not yet loaded with a single go list and caches them.
func (b *Binder) Load(importPaths ...string) error {
	missing := make([]string, 0, len(importPaths))
	seen := make(map[string]bool, len(importPaths))
	for _, path := range importPaths {
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		if _, ok := b.pkgs[path]; !ok {
			missing = append(missing, path)
		}
	}
	if len(missing) == 0 {
		return nil
	}

	pkgs, err := packages.Load(&packages.Config{Mode: loadMode}, missing...)
	if err != nil {
		return fmt.Errorf("load packages %v: %w", missing, err)
	}
	for _, pkg := range pkgs {
		b.pkgs[pkg.PkgPath] = pkg
		if pkg.Dir != "" {
			b.dirToPath[pkg.Dir] = pkg.PkgPath
		}
	}
	// Record nil for paths that were not found, too, to prevent reloading them.
	for _, path := range missing {
		if _, ok := b.pkgs[path]; !ok {
			b.pkgs[path] = nil
		}
	}

	return nil
}

// FindTypeFromName resolves a binding string of the form "import/path.TypeName" to a types.Type.
func (b *Binder) FindTypeFromName(name string) (types.Type, error) {
	pkgPath, typeName := pkgAndType(name)

	return b.FindType(pkgPath, typeName)
}

// FindType resolves a type with the same rules as gqlgen's Binder.FindType.
// If a Marshal<TypeName> function exists, the type of its first parameter takes precedence
// (bindings to function-based marshalers such as graphql.String).
func (b *Binder) FindType(pkgPath, typeName string) (types.Type, error) {
	if pkgPath == "" {
		switch typeName {
		case "map[string]any", "map[string]interface{}":
			return mapType, nil
		case "any", "interface{}":
			return anyType, nil
		default:
			return nil, fmt.Errorf("package cannot be empty for type: %s", typeName)
		}
	}

	pkg, err := b.pkg(pkgPath)
	if err != nil {
		return nil, err
	}

	scope := pkg.Types.Scope()
	obj := scope.Lookup("Marshal" + typeName)
	if obj == nil {
		obj = scope.Lookup(typeName)
	}
	if obj == nil {
		// A package with load errors has no types at all, so attach the errors as the reason the type is missing.
		return nil, fmt.Errorf("%w: %s.%s%s", ErrTypeNotFound, pkgPath, typeName, loadErrorsNote(pkg))
	}

	t := types.Unalias(obj.Type())
	if sig, ok := t.(*types.Signature); ok {
		return types.Unalias(sig.Params().At(0).Type()), nil
	}

	return t, nil
}

// AutobindType searches the autobind packages in order for a Go type with the same name as the schema type
// schemaTypeName (or the name converted to a Go name), and returns the first one found in the form
// "import/path.TypeName". It returns an empty string if no package has it. The search works the same as gqlgen's
// Config.autobind.
//
// A nonexistent import path (a package belonging to no module) is loaded as an empty package with no types, and
// generation would succeed without binding any type. As in gqlgen's autobind, it is an error.
func (b *Binder) AutobindType(schemaTypeName string, autobindPkgs []string) (string, error) {
	for _, path := range autobindPkgs {
		pkg, err := b.modulePkg(path)
		if err != nil {
			return "", err
		}

		for _, lookupName := range []string{schemaTypeName, gosrc.ToGo(schemaTypeName)} {
			if obj := pkg.Types.Scope().Lookup(lookupName); obj != nil {
				return obj.Pkg().Path() + "." + obj.Name(), nil
			}
		}
	}

	return "", nil
}

// QualifyShortBinding looks up the short-form binding "packagename.TypeName" in the autobind packages and
// returns it in the form "import/path.TypeName". It returns false when binding is not in short form (it contains
// an import path or has no package name) and when no matching type exists.
func (b *Binder) QualifyShortBinding(binding string, autobindPkgs []string) (string, bool) {
	pkgName, typeName := pkgAndType(binding)
	if pkgName == "" || strings.Contains(pkgName, "/") {
		return "", false
	}

	for _, path := range autobindPkgs {
		pkg, err := b.pkg(path)
		if err != nil || pkg.Name != pkgName {
			continue
		}
		if obj := pkg.Types.Scope().Lookup(typeName); obj != nil {
			return obj.Pkg().Path() + "." + obj.Name(), true
		}
	}

	return "", false
}

// RequireModules returns an error if any of the packages at importPaths cannot be loaded or belongs to no module
// (a nonexistent import path). It is used to check the autobind packages (bind.type.packages,
// bind.fragment.packages) before looking up bindings.
func (b *Binder) RequireModules(importPaths []string) error {
	for _, path := range importPaths {
		if _, err := b.modulePkg(path); err != nil {
			return err
		}
	}

	return nil
}

// modulePkg returns the autobind package importPath. A nonexistent import path is loaded as an empty package with
// no types, and generation would succeed without binding any type, so, as in gqlgen's autobind, a package that
// belongs to no module is an error.
func (b *Binder) modulePkg(importPath string) (*packages.Package, error) {
	pkg, err := b.pkg(importPath)
	if err == nil && pkg.Module == nil {
		err = fmt.Errorf("package does not belong to any module: %s%s", importPath, loadErrorsNote(pkg))
	}
	if err != nil {
		return nil, fmt.Errorf("unable to load %s - make sure you're using an import path to a package that exists: %w", importPath, err)
	}

	return pkg, nil
}

func (b *Binder) pkg(importPath string) (*packages.Package, error) {
	pkg, ok := b.pkgs[importPath]
	if !ok && b.fallback != nil {
		pkg = b.fallback(importPath)
		b.pkgs[importPath] = pkg
		if pkg != nil && pkg.Dir != "" {
			b.dirToPath[pkg.Dir] = pkg.PkgPath
		}
		ok = true
	}
	if !ok {
		if err := b.Load(importPath); err != nil {
			return nil, err
		}
		pkg = b.pkgs[importPath]
	}
	if pkg == nil || pkg.Types == nil {
		return nil, fmt.Errorf("package could not be loaded: %s%s", importPath, loadErrorsNote(pkg))
	}

	return pkg, nil
}

// pkgAndType splits "import/path.TypeName" into the import path and the type name.
func pkgAndType(name string) (string, string) {
	pkgPath, typeName, found := strings.CutLast(name, ".")
	if !found {
		return "", name
	}

	return pkgPath, typeName
}
