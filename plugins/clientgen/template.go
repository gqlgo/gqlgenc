// Package clientgen generates the per-operation variable types and Operation values into client_gen.go.
package clientgen

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Yamashou/gqlgenc/v3/codegen"
	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
)

type preparedArg struct {
	arg       *codegen.OperationArgument
	goName    string
	typeStr   string
	nameRunes int
	typeRunes int
}

const spacesPadding = "                                                                "

func writeSpaces(buf *bytes.Buffer, n int) {
	for n > len(spacesPadding) {
		buf.WriteString(spacesPadding)
		n -= len(spacesPadding)
	}
	if n > 0 {
		buf.WriteString(spacesPadding[:n])
	}
}

func displayRunes(s string) int {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return utf8.RuneCountInString(s)
		}
	}

	return len(s)
}

// Generate writes the variable types (<Name>Vars) and Operation values (<Name>Op) of operations to the configured
// generate.client.file. It returns prevalidated=true when the output was written via the pre-formatted fast path
// and is guaranteed to be syntactically valid Go.
func Generate(cfg *config.Config, operations []*codegen.Operation) (bool, error) {
	// The response types and Document constants live in the package of generate.query.file. If the output is in the
	// same package, refer to them unqualified.
	samePackage := cfg.ClientGen.ImportPath == cfg.QueryGen.ImportPath

	// Packages the generated code refers to by name. Unused ones are not written.
	// When query is in the same package, Reserve does not add it to the imports.
	imports := gosrc.NewImports(cfg.ClientGen.ImportPath)
	if err := errors.Join(
		imports.Reserve("github.com/Yamashou/gqlgenc/v3/client", "client"),
		imports.Reserve("github.com/99designs/gqlgen/graphql", "graphql"),
		imports.Reserve(cfg.QueryGen.ImportPath, cfg.QueryGen.Package),
	); err != nil {
		return false, fmt.Errorf("%s generating failed: %w", cfg.ClientGen.Filename, err)
	}

	var body bytes.Buffer
	body.Grow(len(operations) * 288)
	valid := writeBody(&body, operations, cfg.QueryGen.Package, samePackage, imports) && gosrc.IsValidIdent(cfg.ClientGen.Package)

	if valid {
		if err := gosrc.WriteFormattedFile(cfg.ClientGen.Filename, cfg.ClientGen.Package, imports, body.Bytes()); err != nil {
			return false, fmt.Errorf("%s generating failed: %w", cfg.ClientGen.Filename, err)
		}

		return true, nil
	}

	if err := gosrc.WriteFile(cfg.ClientGen.Filename, cfg.ClientGen.Package, imports, body.Bytes()); err != nil {
		return false, fmt.Errorf("%s generating failed: %w", cfg.ClientGen.Filename, err)
	}

	return false, nil
}

func writeBody(
	buf *bytes.Buffer,
	operations []*codegen.Operation,
	queryPackage string,
	samePackage bool,
	imports *gosrc.Imports,
) bool {
	valid := samePackage || gosrc.IsValidIdent(queryPackage)

	var stackArgs [16]preparedArg
	for i, op := range operations {
		if i > 0 {
			buf.WriteByte('\n')
		}

		goOpName := gosrc.ToGo(op.Name)
		if !gosrc.IsValidIdent(goOpName) || strings.ContainsAny(op.Name, "\"\\\n\r") {
			valid = false
		}

		var prepared []preparedArg
		if len(op.Args) <= len(stackArgs) {
			prepared = stackArgs[:0]
		} else {
			prepared = make([]preparedArg, 0, len(op.Args))
		}

		maxNameRunes := 0
		maxTypeRunes := 0
		for _, arg := range op.Args {
			goVar := gosrc.ToGo(arg.Variable)
			if goVar != "_" && !gosrc.IsValidIdent(goVar) {
				valid = false
			}
			baseType := imports.TypeString(arg.Type)
			if !gosrc.IsSimpleValidTypeExpr(baseType) {
				valid = false
			}
			typeStr := baseType
			if arg.Omittable {
				imports.MarkUsed("graphql")
				typeStr = "graphql.Omittable[" + baseType + "]"
			}
			if strings.ContainsAny(arg.Variable, "`\n\r") {
				valid = false
			}

			nameRunes := displayRunes(goVar)
			typeRunes := displayRunes(typeStr)
			if nameRunes > maxNameRunes {
				maxNameRunes = nameRunes
			}
			if typeRunes > maxTypeRunes {
				maxTypeRunes = typeRunes
			}

			prepared = append(prepared, preparedArg{
				arg:       arg,
				goName:    goVar,
				typeStr:   typeStr,
				nameRunes: nameRunes,
				typeRunes: typeRunes,
			})
		}

		buf.WriteString("type ")
		buf.WriteString(goOpName)
		buf.WriteString("Vars struct {\n")
		for _, pa := range prepared {
			buf.WriteByte('\t')
			buf.WriteString(pa.goName)
			writeSpaces(buf, maxNameRunes-pa.nameRunes+1)
			buf.WriteString(pa.typeStr)
			writeSpaces(buf, maxTypeRunes-pa.typeRunes+1)
			buf.WriteString("`json:\"")
			buf.WriteString(pa.arg.Variable)
			if pa.arg.Omittable {
				buf.WriteString(",omitzero")
			}
			buf.WriteString("\"`\n")
		}
		buf.WriteString("}\n\n")

		imports.MarkUsed("client")
		if !samePackage {
			imports.MarkUsed(queryPackage)
		}

		buf.WriteString("var ")
		buf.WriteString(goOpName)
		buf.WriteString("Op = client.Operation[client.")
		buf.WriteString(op.Kind)
		buf.WriteString(", ")
		buf.WriteString(goOpName)
		buf.WriteString("Vars, ")
		if !samePackage {
			buf.WriteString(queryPackage)
			buf.WriteByte('.')
		}
		buf.WriteString(goOpName)
		buf.WriteString("]{\n\tName:     \"")
		buf.WriteString(op.Name)
		buf.WriteString("\",\n\tDocument: ")
		if !samePackage {
			buf.WriteString(queryPackage)
			buf.WriteByte('.')
		}
		buf.WriteString(goOpName)
		buf.WriteString("Document,\n}\n")
	}

	return valid
}
