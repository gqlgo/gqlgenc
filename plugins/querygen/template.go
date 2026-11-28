// Package querygen generates the response types of operations into query_gen.go.
//
// It reads the response types built by codegen (codegen.ResponseType) and writes the type declarations and, for
// types with fragments, UnmarshalJSONFrom / MarshalJSONTo. The kind of each selection (field, fragment spread,
// inline fragment) is decided by codegen; this package does not decide it again.
//
// The generated code uses json/v2. Fragment fields (json:"-") are not filled by the default decoding, so
// UnmarshalJSONFrom is generated only for types with fragments, and it decodes, from the same JSON object, the
// fragment spreads and the inline fragments whose type condition __typename satisfies.
package querygen

import (
	"bytes"
	_ "embed" // used to load template file
	"errors"
	"fmt"
	"slices"
	"text/template"

	"github.com/Yamashou/gqlgenc/v3/codegen"
	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
)

//go:embed template.tmpl
var templateText string

// Generate writes the response types responseTypes and the operations' Document constants to the configured
// generate.query.file. The code for each type is built by genCode.
func Generate(cfg *config.Config, operations []*codegen.Operation, responseTypes []*codegen.ResponseType) error {
	imports := gosrc.NewImports(cfg.QueryGen.ImportPath)

	// UnmarshalJSONFrom / MarshalJSONTo refer to the following packages by name. Import them if at least one such
	// type is generated. Reserve the names before the packages of bound types, so that these names stay unchanged
	// even when a bound package has the same name (such as client).
	if slices.ContainsFunc(responseTypes, hasFragment) {
		if err := errors.Join(
			imports.Reserve("encoding/json/jsontext", "jsontext"),
			imports.Reserve("encoding/json/v2", "json"),
			imports.Reserve("github.com/Yamashou/gqlgenc/v3/client", "client"),
		); err != nil {
			return fmt.Errorf("%s generating failed: %w", cfg.QueryGen.Filename, err)
		}
	}

	tmpl, err := template.New("querygen").Funcs(template.FuncMap{
		"go": gosrc.ToGo,
		"genCode": func(responseType *codegen.ResponseType) string {
			return genCode(responseType, cfg.GenerateGetters, imports)
		},
	}).Parse(templateText)
	if err != nil {
		return fmt.Errorf("%s generating failed: %w", cfg.QueryGen.Filename, err)
	}

	var body bytes.Buffer
	if err := tmpl.Execute(&body, map[string]any{
		"ResponseTypes": responseTypes,
		"Operations":    operations,
	}); err != nil {
		return fmt.Errorf("%s generating failed: %w", cfg.QueryGen.Filename, err)
	}

	if err := gosrc.WriteFile(cfg.QueryGen.Filename, cfg.QueryGen.Package, imports, body.Bytes()); err != nil {
		return fmt.Errorf("%s generating failed: %w", cfg.QueryGen.Filename, err)
	}

	return nil
}
