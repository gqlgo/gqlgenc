package querygen

import (
	"bytes"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"pgregory.net/rapid"

	"github.com/Yamashou/gqlgenc/v3/codegen"
	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
)

// TestWriteBody_Property checks that pre-formatted output written via gosrc.WriteFormattedFile is byte-for-byte
// identical to go/format.Source + lexical import pruning (gosrc.WriteFile) across random response types and operations.
func TestWriteBody_Property(t *testing.T) {
	t.Parallel()

	gqlName := rapid.StringMatching(`[A-Za-z][_0-9A-Za-z]{0,10}`)
	extPkg1 := types.NewPackage("example.com/shop/domain", "domain")
	extPkg2 := types.NewPackage("example.com/billing/domain", "domain")
	candidateTypes := []types.Type{
		types.Typ[types.String],
		types.Typ[types.Int],
		types.Typ[types.Bool],
		types.NewPointer(types.Typ[types.String]),
		types.NewSlice(types.Typ[types.String]),
		types.NewPointer(types.NewSlice(types.NewPointer(types.Typ[types.Int]))),
		types.NewMap(types.Typ[types.String], types.Universe.Lookup("any").Type()),
		types.NewNamed(types.NewTypeName(0, extPkg1, "Status", nil), types.Typ[types.String], nil),
		types.NewPointer(types.NewNamed(types.NewTypeName(0, extPkg2, "Amount", nil), types.NewStruct(nil, nil), nil)),
		types.NewNamed(types.NewTypeName(0, nil, "NestedObj", nil), types.NewStruct(nil, nil), nil),
	}

	newImports := func(tb testing.TB) *gosrc.Imports {
		tb.Helper()
		imports := gosrc.NewImports("example.com/shop/gen")
		for _, pair := range [][2]string{
			{"encoding/json/jsontext", "jsontext"},
			{"encoding/json/v2", "json"},
			{"github.com/Yamashou/gqlgenc/v3/client", "client"},
		} {
			if err := imports.Reserve(pair[0], pair[1]); err != nil {
				tb.Fatalf("Reserve(%q) failed: %v", pair[0], err)
			}
		}

		return imports
	}

	dir := t.TempDir()

	rapid.Check(t, func(rt *rapid.T) {
		generateGetters := rapid.Bool().Draw(rt, "generateGetters")
		numTypes := rapid.IntRange(0, 4).Draw(rt, "numTypes")

		usedTypeNames := map[string]bool{}
		var responseTypes []*codegen.ResponseType
		for range numTypes {
			typeName := gosrc.ToGo(gqlName.Draw(rt, "typeName"))
			if usedTypeNames[typeName] || !gosrc.IsValidIdent(typeName) {
				continue
			}
			usedTypeNames[typeName] = true

			numFields := rapid.IntRange(1, 5).Draw(rt, "numFields")
			seenGoNames := map[string]bool{}
			var fields codegen.Fields
			for range numFields {
				rawName := gqlName.Draw(rt, "fieldName")
				goName := gosrc.ToGo(rawName)
				if seenGoNames[goName] || !gosrc.IsValidIdent(goName) {
					continue
				}
				seenGoNames[goName] = true

				kind := rapid.SampledFrom([]codegen.TypeKind{
					codegen.Scalar,
					codegen.Object,
					codegen.FragmentSpread,
					codegen.InlineFragment,
				}).Draw(rt, "kind")

				var fieldType types.Type
				var possibleTypes []string
				switch kind {
				case codegen.FragmentSpread:
					fieldType = types.NewNamed(types.NewTypeName(0, nil, goName, nil), types.NewStruct(nil, nil), nil)
				case codegen.InlineFragment:
					branch := types.NewNamed(types.NewTypeName(0, nil, typeName+"_"+goName, nil), types.NewStruct(nil, nil), nil)
					fieldType = types.NewPointer(branch)
					possibleTypes = rapid.SliceOfDistinct(gqlName, func(s string) string { return s }).Draw(rt, "possibleTypes")
					slices.Sort(possibleTypes)
				default:
					fieldType = rapid.SampledFrom(candidateTypes).Draw(rt, "fieldType")
				}

				fields = append(fields, &codegen.Field{
					Name:          rawName,
					Type:          fieldType,
					TypeKind:      kind,
					PossibleTypes: possibleTypes,
				})
			}

			slices.SortFunc(fields, func(a, b *codegen.Field) int {
				return strings.Compare(a.Name, b.Name)
			})
			responseTypes = append(responseTypes, &codegen.ResponseType{Name: typeName, Fields: fields})
		}

		numOps := rapid.IntRange(0, 3).Draw(rt, "numOps")
		seenOps := map[string]bool{}
		var operations []*codegen.Operation
		for range numOps {
			opName := gqlName.Draw(rt, "opName")
			goOp := gosrc.ToGo(opName)
			if seenOps[goOp] || !gosrc.IsValidIdent(goOp+"Document") {
				continue
			}
			seenOps[goOp] = true
			operations = append(operations, &codegen.Operation{
				Name:     opName,
				Document: "query " + opName + " { id }",
				Kind:     "Query",
			})
		}

		fastImports := newImports(t)
		var fastBody bytes.Buffer
		if !writeBody(&fastBody, responseTypes, operations, generateGetters, fastImports) {
			rt.Skip("generated input requires fallback path")
		}

		refImports := newImports(t)
		var refBody bytes.Buffer
		_ = writeBody(&refBody, responseTypes, operations, generateGetters, refImports)

		fastPath := filepath.Join(dir, "fast.go")
		refPath := filepath.Join(dir, "ref.go")
		_ = os.Remove(fastPath)
		_ = os.Remove(refPath)

		if err := gosrc.WriteFormattedFile(fastPath, "gen", fastImports, fastBody.Bytes()); err != nil {
			rt.Fatalf("WriteFormattedFile error: %v", err)
		}
		if err := gosrc.WriteFile(refPath, "gen", refImports, refBody.Bytes()); err != nil {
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
