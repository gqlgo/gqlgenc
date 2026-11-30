package clientgenv2

import (
	"fmt"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/codegen/templates"
)

// responseTypeNames lists the Go names of the response types to be declared.
//
// Arguments:
//   - fragments: the fragments
//   - operationResponses: the operation responses
//   - structSources: the types nested in the fragments and the operation responses
//
// Returns:
//   - []string: the names, as the template declares them
//
// Preconditions:
//   - none
//
// Postconditions:
//   - none
func responseTypeNames(fragments []*Fragment, operationResponses []*OperationResponse, structSources []*StructSource) []string {
	names := make([]string, 0, len(fragments)+len(operationResponses)+len(structSources))

	for _, fragment := range fragments {
		names = append(names, templates.ToGo(fragment.Name))
	}

	for _, structSource := range structSources {
		names = append(names, structSource.Name)
	}

	for _, operationResponse := range operationResponses {
		names = append(names, templates.ToGo(operationResponse.Name))
	}

	return names
}

// checkResponseOutput checks that the response types can be written to an
// output of their own, before any of them is written.
//
// Arguments:
//   - cfg: the gqlgen config; its packages load the package of response
//   - client: the client output
//   - response: the output of the response types
//   - typeNames: the Go names of the response types to be declared
//
// Returns:
//   - error: non-nil if the package of response already declares one of
//     typeNames, or imports the package of client
//
// Preconditions:
//   - response is defined
//   - the previous response output is not at response.Filename, so that its
//     own declarations are not found
//
// Postconditions:
//   - no file is written
func checkResponseOutput(cfg *config.Config, client, response config.PackageConfig, typeNames []string) error {
	responseImportPath := response.ImportPath()

	err := checkResponseTypeNamesAreFree(cfg, responseImportPath, typeNames)
	if err != nil {
		return err
	}

	clientImportPath := client.ImportPath()
	if clientImportPath == responseImportPath {
		return nil
	}

	return checkResponsePackageDoesNotImport(responseImportPath, clientImportPath)
}

// checkResponseTypeNamesAreFree checks that the package the response types are
// written to does not declare one of their names already.
//
// Arguments:
//   - cfg: the gqlgen config; its packages load the package
//   - responseImportPath: the import path of the package of the response types
//   - typeNames: the Go names of the response types to be declared
//
// Returns:
//   - error: non-nil if a name is declared; it lists every such name with the
//     position of its declaration
//
// Preconditions:
//   - the previous response output is not in the package
//
// Postconditions:
//   - a package that does not exist yet, or cannot be loaded, is not an error
func checkResponseTypeNamesAreFree(cfg *config.Config, responseImportPath string, typeNames []string) error {
	// Loaded again: the cached package may predate the files of this run.
	cfg.Packages.Evict(responseImportPath)

	responsePackage := cfg.Packages.Load(responseImportPath)
	if responsePackage == nil || responsePackage.Types == nil {
		return nil
	}

	var declared []string

	for _, typeName := range typeNames {
		object := responsePackage.Types.Scope().Lookup(typeName)
		if object == nil {
			continue
		}

		declared = append(declared, fmt.Sprintf("%s (%s)", typeName, responsePackage.Fset.Position(object.Pos())))
	}

	if len(declared) == 0 {
		return nil
	}

	slices.Sort(declared)

	return fmt.Errorf(
		"config.response: package %s already declares %s; rename the fragment or the operation, or the declaration",
		responseImportPath, strings.Join(declared, ", "),
	)
}

// checkResponsePackageDoesNotImport checks that the package the response types
// are written to does not import the client package: the client imports the
// response types, so that would be an import cycle.
//
// Arguments:
//   - responseImportPath: the import path of the package of the response types
//   - clientImportPath: the import path of the client package
//
// Returns:
//   - error: non-nil if the package imports the client package, directly or
//     through other packages; it shows the chain of imports
//
// Preconditions:
//   - the two import paths differ
//
// Postconditions:
//   - a package that does not exist yet, or cannot be loaded, is not an error
func checkResponsePackageDoesNotImport(responseImportPath, clientImportPath string) error {
	loaded, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps,
	}, responseImportPath)
	if err != nil || len(loaded) != 1 {
		return nil //nolint:nilerr // a package that cannot be loaded has no imports to check
	}

	importChain := importChainTo(loaded[0], clientImportPath)
	if importChain == nil {
		return nil
	}

	return fmt.Errorf(
		"config.response: package %s imports the client package, which has to import it for the response types: %s",
		responseImportPath, strings.Join(importChain, " -> "),
	)
}

// importChainTo finds how a package imports another.
//
// Arguments:
//   - from: the package to start at, loaded with its imports
//   - targetImportPath: the import path to look for
//
// Returns:
//   - []string: the import paths from the package to the target, both
//     included; nil if the package does not import the target
//
// Preconditions:
//   - from was loaded with packages.NeedImports and packages.NeedDeps
//
// Postconditions:
//   - the chain is a shortest one
func importChainTo(from *packages.Package, targetImportPath string) []string {
	type step struct {
		pkg   *packages.Package
		chain []string
	}

	visited := map[string]bool{from.PkgPath: true}
	queue := []step{{pkg: from, chain: []string{from.PkgPath}}}

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		// Sorted, so that the same chain is reported on every run.
		importPaths := make([]string, 0, len(current.pkg.Imports))
		for importPath := range current.pkg.Imports {
			importPaths = append(importPaths, importPath)
		}

		slices.Sort(importPaths)

		for _, importPath := range importPaths {
			imported := current.pkg.Imports[importPath]
			if visited[imported.PkgPath] {
				continue
			}

			visited[imported.PkgPath] = true

			chain := append(slices.Clone(current.chain), imported.PkgPath)
			if imported.PkgPath == targetImportPath {
				return chain
			}

			queue = append(queue, step{pkg: imported, chain: chain})
		}
	}

	return nil
}
