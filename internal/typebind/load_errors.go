package typebind

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// maxLoadErrorsPerPackage is the maximum number of load errors per package included in an error message.
// A package that does not compile may return many errors with the same cause, so only the first ones are included.
const maxLoadErrorsPerPackage = 3

// maxLoadErrorPackages is the maximum number of packages with load errors included in an error message.
// Even with a single cause (e.g. export data cannot be read), every loaded package may fail, so only the first
// ones are included.
const maxLoadErrorPackages = 3

// LoadErrors returns the load errors of the loaded packages combined into one error.
// It returns nil if no package has load errors, and also when b is nil.
//
// loadMode reads types from export data, so a package that does not compile, or one whose files are all excluded
// by build constraints, is loaded as an empty package with no types. None of its types get bound, which to the
// caller looks the same as a configuration mistake where the bound package lacks the type. It is used to attach
// candidate causes to the error when a type could not be bound.
//
// Postcondition: packages are sorted by import path in ascending order and at most maxLoadErrorPackages are
// included (the same state produces the same message). The rest are given as a count.
func (b *Binder) LoadErrors() error {
	if b == nil {
		return nil
	}

	paths := make([]string, 0, len(b.pkgs))
	for path, pkg := range b.pkgs {
		if pkg != nil && len(pkg.Errors) > 0 {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	slices.Sort(paths)

	shown := paths[:min(len(paths), maxLoadErrorPackages)]
	msgs := make([]string, 0, len(shown)+1)
	for _, path := range shown {
		msgs = append(msgs, packageLoadErrors(b.pkgs[path]))
	}
	if rest := len(paths) - len(shown); rest > 0 {
		msgs = append(msgs, fmt.Sprintf("and %d more package(s)", rest))
	}

	return errors.New(strings.Join(msgs, "; "))
}

// packageLoadErrors combines the load errors of pkg into one sentence. At most maxLoadErrorsPerPackage errors are
// included, and the rest are given as a count.
//
// Precondition: pkg is not nil and pkg.Errors is not empty.
func packageLoadErrors(pkg *packages.Package) string {
	shown := pkg.Errors[:min(len(pkg.Errors), maxLoadErrorsPerPackage)]
	msgs := make([]string, 0, len(shown))
	for _, loadErr := range shown {
		msgs = append(msgs, loadErrorMessage(loadErr))
	}

	rest := ""
	if n := len(pkg.Errors) - len(shown); n > 0 {
		rest = fmt.Sprintf(" (and %d more)", n)
	}

	return fmt.Sprintf("package %s was loaded with errors: %s%s", pkg.PkgPath, strings.Join(msgs, ", "), rest)
}

// loadErrorMessage returns the message, prefixed with the position for errors whose position is known.
// packages.Error's Error method adds "-" when there is no position, so it is not used.
func loadErrorMessage(loadErr packages.Error) string {
	if loadErr.Pos == "" {
		return loadErr.Msg
	}

	return loadErr.Pos + ": " + loadErr.Msg
}

// hasParseError reports whether pkg has a file that cannot be parsed. Such a file contributes none (an empty file)
// or only some (a truncated file) of its declarations to pkg.Types.
func hasParseError(pkg *packages.Package) bool {
	return slices.ContainsFunc(pkg.Errors, func(loadErr packages.Error) bool {
		return loadErr.Kind == packages.ParseError
	})
}

// loadErrorsNote returns a note appended to the end of an error message if pkg has load errors.
// Otherwise it returns an empty string.
func loadErrorsNote(pkg *packages.Package) string {
	if pkg == nil || len(pkg.Errors) == 0 {
		return ""
	}

	return ": " + packageLoadErrors(pkg)
}
