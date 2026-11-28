package config

import (
	"errors"
	"fmt"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/mod/modfile"
)

// PackageConfig represents the output location of one generated Go file.
type PackageConfig struct {
	// Filename is the absolute path of the output file (with / separators). If empty, this output is not generated.
	Filename string
	// Package is the package name of the output file: the package name of the Go files in the output directory,
	// or the directory name if there are none.
	Package string
	// ImportPath is the import path of the output directory. It is empty if neither go.mod nor GOPATH is found.
	ImportPath string
}

// newPackageConfig creates the output location for the file name filename written in the configuration. If
// filename is empty, it returns an output that is not generated (the zero value).
func newPackageConfig(filename string) (PackageConfig, error) {
	if filename == "" {
		return PackageConfig{}, nil
	}
	if !strings.HasSuffix(filename, ".go") {
		return PackageConfig{}, errors.New("filename should be path to a go source file")
	}

	absFilename, err := filepath.Abs(filename)
	if err != nil {
		return PackageConfig{}, fmt.Errorf("resolve %s: %w", filename, err)
	}
	dir := filepath.Dir(absFilename)

	return PackageConfig{
		Filename:   filepath.ToSlash(absFilename),
		Package:    packageNameForDir(dir),
		ImportPath: importPathForDir(dir),
	}, nil
}

// IsDefined reports whether this output is generated.
func (c PackageConfig) IsDefined() bool {
	return c.Filename != ""
}

// Dir returns the output directory. It returns an empty string for an output that is not generated.
func (c PackageConfig) Dir() string {
	if !c.IsDefined() {
		return ""
	}

	return filepath.Dir(c.Filename)
}

// Pkg returns the types.Package representing the output package. It returns nil for an output that is not generated.
func (c PackageConfig) Pkg() *types.Package {
	if !c.IsDefined() {
		return nil
	}

	return types.NewPackage(c.ImportPath, c.Package)
}

// invalidPackageNameChar matches characters that cannot be used in a package name.
var invalidPackageNameChar = regexp.MustCompile(`\W`)

// packageNameForDir returns the package name of directory dir. It uses the package name of the first Go file in
// dir, in name order, whose package clause can be parsed. If no file can be parsed, it returns the directory name
// with invalid characters replaced by _.
//
// gqlgen's modelgen generates the models, so this follows gqlgen's rule (internal/code.NameForDir).
func packageNameForDir(dir string) string {
	if entries, err := os.ReadDir(dir); err == nil {
		fset := token.NewFileSet()
		for _, entry := range entries {
			if !strings.HasSuffix(strings.ToLower(entry.Name()), ".go") {
				continue
			}
			if file, err := parser.ParseFile(fset, filepath.Join(dir, entry.Name()), nil, parser.PackageClauseOnly); err == nil {
				return file.Name.Name
			}
		}
	}

	return invalidPackageNameChar.ReplaceAllLiteralString(filepath.Base(dir), "_")
}

// importPathForDir returns the import path of the absolute directory dir. It walks up from dir to the first
// go.mod found and appends the path relative to the go.mod directory to its module path. Without a go.mod, it
// returns the path relative to GOPATH's src. If neither applies, it returns an empty string.
//
// gqlgen's modelgen generates the models, so this follows gqlgen's rule (internal/code.ImportPathForDir).
func importPathForDir(dir string) string {
	for modDir := dir; ; modDir = filepath.Dir(modDir) {
		if goMod, err := os.ReadFile(filepath.Join(modDir, "go.mod")); err == nil {
			modulePath := modfile.ModulePath(goMod)
			if modulePath == "" {
				break
			}

			rel, err := filepath.Rel(modDir, dir)
			if err != nil || rel == "." {
				return modulePath
			}

			return modulePath + "/" + filepath.ToSlash(rel)
		}

		// Reached the root.
		if filepath.Dir(modDir) == modDir {
			break
		}
	}

	slashDir := filepath.ToSlash(dir)
	for _, gopath := range filepath.SplitList(build.Default.GOPATH) {
		src := filepath.ToSlash(filepath.Join(gopath, "src"))
		if len(src) < len(slashDir) && strings.EqualFold(src, slashDir[:len(src)]) {
			return slashDir[len(src)+1:]
		}
	}

	return ""
}
