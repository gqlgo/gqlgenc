package querygen

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"github.com/Yamashou/gqlgenc/v3/codegen"
	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
)

// genCode returns the code of one response type. After the type declaration, it writes UnmarshalJSONFrom and
// MarshalJSONTo for types with fragments, and a getter for each field if generateGetters is true.
// The packages of field types are added to imports and written qualified with that import's name.
// Formatting is left to gofmt at write time, so no indentation is done here.
func genCode(responseType *codegen.ResponseType, generateGetters bool, imports *gosrc.Imports) string {
	var buf strings.Builder

	writeTypeDecl(&buf, responseType, imports)

	// Fragment fields do not correspond to JSON members, so the default decoding leaves them empty.
	// MarshalJSONTo is generated as a pair so that a round trip back to JSON does not drop fragment fields.
	if hasFragment(responseType) {
		writeUnmarshalMethod(&buf, responseType, imports)
		writeMarshalMethod(&buf, responseType)
	}

	if generateGetters {
		for _, field := range responseType.Fields {
			writeGetter(&buf, responseType.Name, field, imports)
		}
	}

	return buf.String()
}

// hasFragment reports whether the type has fragment spread or inline fragment fields.
func hasFragment(responseType *codegen.ResponseType) bool {
	return slices.ContainsFunc(responseType.Fields, (*codegen.Field).IsFragment)
}

// hasDecodableField reports whether the type has fields that the default decoding fills (fields that are not
// fragments). json/v2 rejects structs with no fields that can be JSON, so types without them skip the default
// decoding. A field aliased _ also has the Go name _ and cannot be JSON, so it is not counted.
func hasDecodableField(responseType *codegen.ResponseType) bool {
	return slices.ContainsFunc(responseType.Fields, func(field *codegen.Field) bool {
		return !field.IsFragment() && token.IsExported(field.GoName())
	})
}

// fieldsOfKind returns the type's fields of kind kind, in field order.
func fieldsOfKind(responseType *codegen.ResponseType, kind codegen.TypeKind) []*codegen.Field {
	var fields []*codegen.Field
	for _, field := range responseType.Fields {
		if field.TypeKind == kind {
			fields = append(fields, field)
		}
	}

	return fields
}

// writeTypeDecl writes the type declaration. Field JSON tags are written as raw strings (`json:"id"`)
// (gqlgo/gqlgenc#326). Fragment fields do not correspond to JSON members, so they get json:"-".
func writeTypeDecl(buf *strings.Builder, responseType *codegen.ResponseType, imports *gosrc.Imports) {
	fmt.Fprintf(buf, "type %s struct {\n", responseType.Name)
	for _, field := range responseType.Fields {
		jsonName := field.Name
		if field.IsFragment() {
			jsonName = "-"
		}
		fmt.Fprintf(buf, "%s %s `json:\"%s\"`\n", field.GoName(), imports.TypeString(field.Type), jsonName)
	}
	buf.WriteString("}\n")
}

// writeUnmarshalMethod writes UnmarshalJSONFrom.
//
// It reads the whole value once and decodes from the same JSON object in the following order.
//  1. Fields that are not fragments, left to the default decoding through plain, an alias type without methods
//  2. Fragment spreads, decoded directly into the fragment types
//  3. Inline fragments, for which the branch type is allocated and decoded only when __typename is a concrete
//     type satisfying the type condition
//
// When a fragment type itself has fragments, that type's UnmarshalJSONFrom decodes them.
func writeUnmarshalMethod(buf *strings.Builder, responseType *codegen.ResponseType, imports *gosrc.Imports) {
	fmt.Fprintf(buf, "func (t *%s) UnmarshalJSONFrom(dec *jsontext.Decoder) error {\n", responseType.Name)
	buf.WriteString("data, err := dec.ReadValue()\nif err != nil {\nreturn err\n}\n")

	if hasDecodableField(responseType) {
		fmt.Fprintf(buf, "type plain %s\n", responseType.Name)
		buf.WriteString("if err := json.Unmarshal(data, (*plain)(t)); err != nil {\nreturn err\n}\n")
	}

	for _, field := range fieldsOfKind(responseType, codegen.FragmentSpread) {
		fmt.Fprintf(buf, "if err := json.Unmarshal(data, &t.%s); err != nil {\nreturn err\n}\n", field.GoName())
	}

	// __typename is generated as a non-null string, so switch on it without dereferencing a pointer.
	if cases := typenameCases(fieldsOfKind(responseType, codegen.InlineFragment)); len(cases) > 0 {
		buf.WriteString("switch t.Typename {\n")
		for _, typenameCase := range cases {
			quoted := make([]string, 0, len(typenameCase.Typenames))
			for _, typename := range typenameCase.Typenames {
				quoted = append(quoted, strconv.Quote(typename))
			}
			fmt.Fprintf(buf, "case %s:\n", strings.Join(quoted, ", "))

			for _, field := range typenameCase.Fragments {
				// The type of an inline fragment field is a pointer to the branch type.
				branchType := strings.TrimPrefix(imports.TypeString(field.Type), "*")
				fmt.Fprintf(buf, "t.%s = &%s{}\n", field.GoName(), branchType)
				fmt.Fprintf(buf, "if err := json.Unmarshal(data, t.%s); err != nil {\nreturn err\n}\n", field.GoName())
			}
		}
		buf.WriteString("}\n")
	}

	buf.WriteString("return nil\n}\n")
}

// typenameCase represents one case of the switch on __typename in UnmarshalJSONFrom.
type typenameCase struct {
	// Typenames are the __typename values (names of GraphQL concrete types) listed in the case.
	Typenames []string
	// Fragments are the inline fragment fields filled in for those concrete types.
	Fragments []*codegen.Field
}

// typenameCases builds the cases of the __typename switch from the inline fragment fields.
//
// __typename is the name of the response's concrete type (an Object type), so a case lists not the names of type
// conditions but the names of the concrete types satisfying them (gqlgo/gqlgenc#325). A type condition on an
// interface / union (... on Node) is decoded in the cases of every concrete type that satisfies it. When one
// concrete type satisfies multiple type conditions, its case decodes all matching inline fragments. Concrete types
// that decode the same combination are merged into one case.
//
// For example, if User and Post implement Node and the selections are `... on Node` and `... on User`,
// case "Post" decodes Node, and case "User" decodes Node and User.
//
// A type condition satisfied by no concrete type (such as an interface with no implementing types) ends up in no case.
func typenameCases(inlineFragments []*codegen.Field) []typenameCase {
	// For each concrete type, collect the inline fragments filled in for it. Concrete types are ordered by first appearance.
	typenames := make([]string, 0, len(inlineFragments))
	fragmentsByTypename := make(map[string][]*codegen.Field, len(inlineFragments))
	for _, fragment := range inlineFragments {
		for _, typename := range fragment.PossibleTypes {
			if _, ok := fragmentsByTypename[typename]; !ok {
				typenames = append(typenames, typename)
			}
			fragmentsByTypename[typename] = append(fragmentsByTypename[typename], fragment)
		}
	}

	cases := make([]typenameCase, 0, len(typenames))
	caseIndexes := make(map[string]int, len(typenames))
	for _, typename := range typenames {
		fragments := fragmentsByTypename[typename]

		names := make([]string, 0, len(fragments))
		for _, fragment := range fragments {
			names = append(names, fragment.Name)
		}
		key := strings.Join(names, ",")

		if i, ok := caseIndexes[key]; ok {
			cases[i].Typenames = append(cases[i].Typenames, typename)
			continue
		}

		caseIndexes[key] = len(cases)
		cases = append(cases, typenameCase{Typenames: []string{typename}, Fragments: fragments})
	}

	return cases
}

// writeMarshalMethod writes MarshalJSONTo.
//
// Symmetric with UnmarshalJSONFrom, it outputs the non-fragment fields (through plain), the fragment spreads, and
// the inline fragments that hold values, combined into one JSON object. The output members are sorted by key in
// ascending order. By default json/v2 outputs map members in iteration order (which changes on every run), so
// json.Deterministic is specified to get the same JSON from the same value every time.
func writeMarshalMethod(buf *strings.Builder, responseType *codegen.ResponseType) {
	fmt.Fprintf(buf, "func (t *%s) MarshalJSONTo(enc *jsontext.Encoder) error {\n", responseType.Name)
	buf.WriteString("merged := map[string]jsontext.Value{}\n")

	if hasDecodableField(responseType) {
		fmt.Fprintf(buf, "type plain %s\n", responseType.Name)
		buf.WriteString("if err := client.MergeJSONObject(merged, (*plain)(t)); err != nil {\nreturn err\n}\n")
	}

	for _, field := range fieldsOfKind(responseType, codegen.FragmentSpread) {
		fmt.Fprintf(buf, "if err := client.MergeJSONObject(merged, &t.%s); err != nil {\nreturn err\n}\n", field.GoName())
	}

	for _, field := range fieldsOfKind(responseType, codegen.InlineFragment) {
		fmt.Fprintf(buf, "if t.%s != nil {\nif err := client.MergeJSONObject(merged, t.%s); err != nil {\nreturn err\n}\n}\n", field.GoName(), field.GoName())
	}

	buf.WriteString("return json.MarshalEncode(enc, merged, json.Deterministic(true))\n}\n")
}

// writeGetter writes the getter of a field. The getter can be called on a nil receiver, in which case it returns
// the zero value of the field.
//
// A field of a struct type is returned as a pointer to the field, so that getters can be chained
// (t.GetUser().GetName()): getters have pointer receivers, and a returned struct value is not addressable. The
// returned pointer is never nil; on a nil receiver it points to a new zero value. Other types (scalars, pointers,
// slices) are returned as values.
func writeGetter(buf *strings.Builder, typeName string, field *codegen.Field, imports *gosrc.Imports) {
	returnType, returnExpr := imports.TypeString(field.Type), "t."+field.GoName()
	if _, ok := field.Type.Underlying().(*types.Struct); ok {
		returnType, returnExpr = "*"+returnType, "&"+returnExpr
	}

	fmt.Fprintf(buf, `func (t *%s) Get%s() %s {
	if t == nil {
		t = &%s{}
	}
	return %s
}
`, typeName, field.GoName(), returnType, typeName, returnExpr)
}
