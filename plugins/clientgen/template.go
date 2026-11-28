// Package clientgen generates the per-operation variable types and Operation values into client_gen.go.
package clientgen

import (
	"bytes"
	_ "embed" // used to load template file
	"errors"
	"fmt"
	"text/template"

	"github.com/Yamashou/gqlgenc/v3/codegen"
	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
)

//go:embed template.tmpl
var templateText string

// Generate writes the variable types (<Name>Vars) and Operation values (<Name>Op) of operations to the configured
// generate.client.file.
func Generate(cfg *config.Config, operations []*codegen.Operation) error {
	// The response types and Document constants live in the package of generate.query.file. If the output is in the
	// same package, refer to them unqualified.
	samePackage := cfg.ClientGen.ImportPath == cfg.QueryGen.ImportPath

	// Packages the template refers to by name. Unused ones are not written.
	// When query is in the same package, Reserve does not add it to the imports.
	imports := gosrc.NewImports(cfg.ClientGen.ImportPath)
	if err := errors.Join(
		imports.Reserve("github.com/Yamashou/gqlgenc/v3/client", "client"),
		imports.Reserve("github.com/99designs/gqlgen/graphql", "graphql"),
		imports.Reserve(cfg.QueryGen.ImportPath, cfg.QueryGen.Package),
	); err != nil {
		return fmt.Errorf("%s generating failed: %w", cfg.ClientGen.Filename, err)
	}

	tmpl, err := template.New("clientgen").Funcs(template.FuncMap{
		"go":  gosrc.ToGo,
		"ref": imports.TypeString,
	}).Parse(templateText)
	if err != nil {
		return fmt.Errorf("%s generating failed: %w", cfg.ClientGen.Filename, err)
	}

	var body bytes.Buffer
	if err := tmpl.Execute(&body, map[string]any{
		"QueryPackage": cfg.QueryGen.Package,
		"SamePackage":  samePackage,
		"Operations":   operations,
	}); err != nil {
		return fmt.Errorf("%s generating failed: %w", cfg.ClientGen.Filename, err)
	}

	if err := gosrc.WriteFile(cfg.ClientGen.Filename, cfg.ClientGen.Package, imports, body.Bytes()); err != nil {
		return fmt.Errorf("%s generating failed: %w", cfg.ClientGen.Filename, err)
	}

	return nil
}
