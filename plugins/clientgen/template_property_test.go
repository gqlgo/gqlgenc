package clientgen

import (
	"bytes"
	"go/types"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"pgregory.net/rapid"

	"github.com/Yamashou/gqlgenc/v3/codegen"
	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
)

// TestWriteBody_Property checks that pre-formatted output written via gosrc.WriteFormattedFile is byte-for-byte
// identical to go/format.Source + lexical import pruning (gosrc.WriteFile) across random operations and arguments.
func TestWriteBody_Property(t *testing.T) {
	t.Parallel()

	gqlName := rapid.StringMatching(`[A-Za-z][_0-9A-Za-z]{0,10}`)
	extPkg := types.NewPackage("example.com/shop/domain", "domain")
	candidateTypes := []types.Type{
		types.Typ[types.String],
		types.Typ[types.Int],
		types.Typ[types.Bool],
		types.NewPointer(types.Typ[types.String]),
		types.NewSlice(types.Typ[types.String]),
		types.NewNamed(types.NewTypeName(0, extPkg, "FilterInput", nil), types.NewStruct(nil, nil), nil),
		types.NewPointer(types.NewNamed(types.NewTypeName(0, extPkg, "FilterInput", nil), types.NewStruct(nil, nil), nil)),
	}

	newImports := func(tb testing.TB, destPkg, queryPkgPath, queryPkgName string) *gosrc.Imports {
		tb.Helper()
		imports := gosrc.NewImports(destPkg)
		for _, pair := range [][2]string{
			{"github.com/Yamashou/gqlgenc/v3/client", "client"},
			{"github.com/99designs/gqlgen/graphql", "graphql"},
			{queryPkgPath, queryPkgName},
		} {
			if err := imports.Reserve(pair[0], pair[1]); err != nil {
				tb.Fatalf("Reserve(%q) failed: %v", pair[0], err)
			}
		}

		return imports
	}

	dir := t.TempDir()

	rapid.Check(t, func(rt *rapid.T) {
		samePackage := rapid.Bool().Draw(rt, "samePackage")
		destPkg := "example.com/shop/clientgen"
		queryPkgPath := "example.com/shop/querygen"
		queryPkgName := "querygen"
		if samePackage {
			queryPkgPath = destPkg
			queryPkgName = "clientgen"
		}

		numOps := rapid.IntRange(0, 4).Draw(rt, "numOps")
		seenOps := map[string]bool{}
		var operations []*codegen.Operation
		for range numOps {
			opName := gqlName.Draw(rt, "opName")
			goOp := gosrc.ToGo(opName)
			if seenOps[goOp] || !gosrc.IsValidIdent(goOp) {
				continue
			}
			seenOps[goOp] = true

			numArgs := rapid.IntRange(0, 4).Draw(rt, "numArgs")
			seenArgs := map[string]bool{}
			var args []*codegen.OperationArgument
			for range numArgs {
				varName := gqlName.Draw(rt, "varName")
				goVar := gosrc.ToGo(varName)
				if seenArgs[goVar] || !gosrc.IsValidIdent(goVar) {
					continue
				}
				seenArgs[goVar] = true
				args = append(args, &codegen.OperationArgument{
					Variable:  varName,
					Type:      rapid.SampledFrom(candidateTypes).Draw(rt, "argType"),
					Omittable: rapid.Bool().Draw(rt, "omittable"),
				})
			}

			operations = append(operations, &codegen.Operation{
				Name: opName,
				Kind: rapid.SampledFrom([]string{"Query", "Mutation", "Subscription"}).Draw(rt, "kind"),
				Args: args,
			})
		}

		fastImports := newImports(t, destPkg, queryPkgPath, queryPkgName)
		var fastBody bytes.Buffer
		if !writeBody(&fastBody, operations, queryPkgName, samePackage, fastImports) {
			rt.Skip("generated input requires fallback path")
		}

		refImports := newImports(t, destPkg, queryPkgPath, queryPkgName)
		var refBody bytes.Buffer
		_ = writeBody(&refBody, operations, queryPkgName, samePackage, refImports)

		fastPath := filepath.Join(dir, "fast.go")
		refPath := filepath.Join(dir, "ref.go")
		_ = os.Remove(fastPath)
		_ = os.Remove(refPath)

		if err := gosrc.WriteFormattedFile(fastPath, "clientgen", fastImports, fastBody.Bytes()); err != nil {
			rt.Fatalf("WriteFormattedFile error: %v", err)
		}
		if err := gosrc.WriteFile(refPath, "clientgen", refImports, refBody.Bytes()); err != nil {
			rt.Fatalf("WriteFile error: %v", err)
		}

		got, err := os.ReadFile(fastPath)
		if err != nil {
			rt.Fatalf("read fast.go: %v", err)
		}
		want, err := os.ReadFile(refPath)
		if err != nil {
			rt.Fatalf("read ref.go: %v", err)
		}

		if diff := cmp.Diff(string(want), string(got)); diff != "" {
			rt.Fatalf("formatted output differs from go/format.Source (-want +got):\n%s", diff)
		}
	})
}
