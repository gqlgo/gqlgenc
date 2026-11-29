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
	"errors"
	"fmt"
	"slices"

	"github.com/Yamashou/gqlgenc/v3/codegen"
	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
)

// Generate writes the response types responseTypes and the operations' Document constants to the configured
// generate.query.file. It returns prevalidated=true when the output was written via the pre-formatted fast path
// and is guaranteed to be syntactically valid Go.
func Generate(cfg *config.Config, operations []*codegen.Operation, responseTypes []*codegen.ResponseType) (bool, error) {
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
			return false, fmt.Errorf("%s generating failed: %w", cfg.QueryGen.Filename, err)
		}
	}

	var body bytes.Buffer
	body.Grow(estimateBodySize(responseTypes, operations, cfg.GenerateGetters))
	valid := writeBody(&body, responseTypes, operations, cfg.GenerateGetters, imports) && gosrc.IsValidIdent(cfg.QueryGen.Package)

	if valid {
		if err := gosrc.WriteFormattedFile(cfg.QueryGen.Filename, cfg.QueryGen.Package, imports, body.Bytes()); err != nil {
			return false, fmt.Errorf("%s generating failed: %w", cfg.QueryGen.Filename, err)
		}

		return true, nil
	}

	if err := gosrc.WriteFile(cfg.QueryGen.Filename, cfg.QueryGen.Package, imports, body.Bytes()); err != nil {
		return false, fmt.Errorf("%s generating failed: %w", cfg.QueryGen.Filename, err)
	}

	return false, nil
}

func estimateBodySize(responseTypes []*codegen.ResponseType, operations []*codegen.Operation, generateGetters bool) int {
	size := 64
	perField := 64
	if generateGetters {
		perField = 176
	}
	for _, rt := range responseTypes {
		size += 48 + len(rt.Name) + len(rt.Fields)*perField
		if hasFragment(rt) {
			size += 1280 + len(rt.Name)*8
		}
	}
	for _, op := range operations {
		size += 40 + len(op.Name) + len(op.Document)
	}

	return size
}
