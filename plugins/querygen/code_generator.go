package querygen

import (
	"bytes"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Yamashou/gqlgenc/v3/codegen"
	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
)

type preparedField struct {
	field     *codegen.Field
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

// genCode returns the gofmt-formatted code of one response type. After the type declaration, it writes
// UnmarshalJSONFrom and MarshalJSONTo for types with fragments, and a getter for each field if generateGetters is true.
// The packages of field types are added to imports and written qualified with that import's name.
func genCode(responseType *codegen.ResponseType, generateGetters bool, imports *gosrc.Imports) string {
	var buf bytes.Buffer
	_ = writeResponseType(&buf, responseType, generateGetters, imports)

	return buf.String()
}

// writeBody writes all response types and operation Document constants into buf in gofmt format.
// It returns true when every emitted identifier, type expression, and raw string literal is syntactically valid
// single-line Go, allowing the caller to write the file without running go/format.Source.
func writeBody(
	buf *bytes.Buffer,
	responseTypes []*codegen.ResponseType,
	operations []*codegen.Operation,
	generateGetters bool,
	imports *gosrc.Imports,
) bool {
	valid := true

	for i, responseType := range responseTypes {
		if i > 0 {
			buf.WriteByte('\n')
		}
		if !writeResponseType(buf, responseType, generateGetters, imports) {
			valid = false
		}
	}

	for i, op := range operations {
		if i == 0 && len(responseTypes) > 0 {
			buf.WriteByte('\n')
		}
		goOpName := gosrc.ToGo(op.Name)
		docConstName := goOpName + "Document"
		if !gosrc.IsValidIdent(docConstName) || strings.ContainsRune(op.Document, '`') {
			valid = false
		}
		buf.WriteString("const ")
		buf.WriteString(docConstName)
		buf.WriteString(" = `")
		buf.WriteString(op.Document)
		buf.WriteString("`\n")
	}

	return valid
}

// hasFragment reports whether the type has fragment spread or inline fragment fields.
func hasFragment(responseType *codegen.ResponseType) bool {
	return slices.ContainsFunc(responseType.Fields, (*codegen.Field).IsFragment)
}

// writeResponseType appends one gofmt-formatted response type (and its methods, if any) to buf.
// It returns false if any identifier, type string, or struct tag requires fallback validation.
func writeResponseType(
	buf *bytes.Buffer,
	responseType *codegen.ResponseType,
	generateGetters bool,
	imports *gosrc.Imports,
) bool {
	valid := gosrc.IsValidIdent(responseType.Name)

	var stackFields [16]preparedField
	var prepared []preparedField
	if len(responseType.Fields) <= len(stackFields) {
		prepared = stackFields[:0]
	} else {
		prepared = make([]preparedField, 0, len(responseType.Fields))
	}

	maxNameRunes := 0
	maxTypeRunes := 0
	hasFrag := false
	hasDecodable := false
	hasInline := false

	for _, field := range responseType.Fields {
		goName := field.GoName()
		if goName != "_" && !gosrc.IsValidIdent(goName) {
			valid = false
		}
		typeStr := imports.TypeString(field.Type)
		if !gosrc.IsSimpleValidTypeExpr(typeStr) {
			valid = false
		}

		nameRunes := displayRunes(goName)
		typeRunes := displayRunes(typeStr)
		if nameRunes > maxNameRunes {
			maxNameRunes = nameRunes
		}
		if typeRunes > maxTypeRunes {
			maxTypeRunes = typeRunes
		}

		switch field.TypeKind {
		case codegen.FragmentSpread:
			hasFrag = true
			if !gosrc.IsValidIdent(goName) {
				valid = false
			}
		case codegen.InlineFragment:
			hasFrag = true
			hasInline = true
			if !gosrc.IsValidIdent(goName) || !strings.HasPrefix(typeStr, "*") {
				valid = false
			}
		case codegen.Scalar, codegen.Object:
			if token.IsExported(goName) {
				hasDecodable = true
			}
		}

		prepared = append(prepared, preparedField{
			field:     field,
			goName:    goName,
			typeStr:   typeStr,
			nameRunes: nameRunes,
			typeRunes: typeRunes,
		})
	}

	if !writeTypeDecl(buf, responseType.Name, prepared, maxNameRunes, maxTypeRunes) {
		valid = false
	}

	// Fragment fields do not correspond to JSON members, so the default decoding leaves them empty.
	// MarshalJSONTo is generated as a pair so that a round trip back to JSON does not drop fragment fields.
	if hasFrag {
		imports.MarkUsed("jsontext")
		imports.MarkUsed("json")
		imports.MarkUsed("client")

		buf.WriteByte('\n')
		writeUnmarshalMethod(buf, responseType.Name, prepared, hasDecodable, hasInline)
		writeMarshalMethod(buf, responseType.Name, prepared, hasDecodable)
	}

	if generateGetters && len(prepared) > 0 {
		if !hasFrag {
			buf.WriteByte('\n')
		}
		for _, pf := range prepared {
			if !gosrc.IsValidIdent(pf.goName) {
				valid = false
			}
			writeGetter(buf, responseType.Name, pf)
		}
	}

	return valid
}

// writeTypeDecl writes the gofmt-aligned type declaration. Field JSON tags are written as raw strings (`json:"id"`)
// (gqlgo/gqlgenc#326). Fragment fields do not correspond to JSON members, so they get json:"-".
func writeTypeDecl(buf *bytes.Buffer, typeName string, fields []preparedField, maxNameRunes, maxTypeRunes int) bool {
	valid := true
	buf.WriteString("type ")
	buf.WriteString(typeName)
	buf.WriteString(" struct {\n")
	for _, pf := range fields {
		buf.WriteByte('\t')
		buf.WriteString(pf.goName)
		writeSpaces(buf, maxNameRunes-pf.nameRunes+1)
		buf.WriteString(pf.typeStr)
		writeSpaces(buf, maxTypeRunes-pf.typeRunes+1)
		buf.WriteString("`json:\"")
		if pf.field.IsFragment() {
			buf.WriteByte('-')
		} else {
			if strings.ContainsAny(pf.field.Name, "`\n\r") {
				valid = false
			}
			buf.WriteString(pf.field.Name)
		}
		buf.WriteString("\"`\n")
	}
	buf.WriteString("}\n")

	return valid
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
func writeUnmarshalMethod(buf *bytes.Buffer, typeName string, fields []preparedField, hasDecodable, hasInline bool) {
	buf.WriteString("func (t *")
	buf.WriteString(typeName)
	buf.WriteString(") UnmarshalJSONFrom(dec *jsontext.Decoder) error {\n\tdata, err := dec.ReadValue()\n\tif err != nil {\n\t\treturn err\n\t}\n")

	if hasDecodable {
		buf.WriteString("\ttype plain ")
		buf.WriteString(typeName)
		buf.WriteString("\n\tif err := json.Unmarshal(data, (*plain)(t)); err != nil {\n\t\treturn err\n\t}\n")
	}

	for _, pf := range fields {
		if pf.field.TypeKind != codegen.FragmentSpread {
			continue
		}
		buf.WriteString("\tif err := json.Unmarshal(data, &t.")
		buf.WriteString(pf.goName)
		buf.WriteString("); err != nil {\n\t\treturn err\n\t}\n")
	}

	// __typename is generated as a non-null string, so switch on it without dereferencing a pointer.
	if hasInline {
		var inlineFields []*codegen.Field
		typeStrByField := make(map[*codegen.Field]string)
		for _, pf := range fields {
			if pf.field.TypeKind == codegen.InlineFragment {
				inlineFields = append(inlineFields, pf.field)
				typeStrByField[pf.field] = pf.typeStr
			}
		}

		if cases := typenameCases(inlineFields); len(cases) > 0 {
			buf.WriteString("\tswitch t.Typename {\n")
			for _, typenameCase := range cases {
				buf.WriteString("\tcase ")
				for i, typename := range typenameCase.Typenames {
					if i > 0 {
						buf.WriteString(", ")
					}
					buf.WriteString(strconv.Quote(typename))
				}
				buf.WriteString(":\n")

				for _, field := range typenameCase.Fragments {
					goName := field.GoName()
					// The type of an inline fragment field is a pointer to the branch type.
					branchType := strings.TrimPrefix(typeStrByField[field], "*")
					buf.WriteString("\t\tt.")
					buf.WriteString(goName)
					buf.WriteString(" = &")
					buf.WriteString(branchType)
					buf.WriteString("{}\n\t\tif err := json.Unmarshal(data, t.")
					buf.WriteString(goName)
					buf.WriteString("); err != nil {\n\t\t\treturn err\n\t\t}\n")
				}
			}
			buf.WriteString("\t}\n")
		}
	}

	buf.WriteString("\treturn nil\n}\n")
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

		var key string
		if len(fragments) == 1 {
			key = fragments[0].Name
		} else {
			var kb strings.Builder
			for i, fragment := range fragments {
				if i > 0 {
					kb.WriteByte(',')
				}
				kb.WriteString(fragment.Name)
			}
			key = kb.String()
		}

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
func writeMarshalMethod(buf *bytes.Buffer, typeName string, fields []preparedField, hasDecodable bool) {
	buf.WriteString("func (t *")
	buf.WriteString(typeName)
	buf.WriteString(") MarshalJSONTo(enc *jsontext.Encoder) error {\n\tmerged := map[string]jsontext.Value{}\n")

	if hasDecodable {
		buf.WriteString("\ttype plain ")
		buf.WriteString(typeName)
		buf.WriteString("\n\tif err := client.MergeJSONObject(merged, (*plain)(t)); err != nil {\n\t\treturn err\n\t}\n")
	}

	for _, pf := range fields {
		if pf.field.TypeKind != codegen.FragmentSpread {
			continue
		}
		buf.WriteString("\tif err := client.MergeJSONObject(merged, &t.")
		buf.WriteString(pf.goName)
		buf.WriteString("); err != nil {\n\t\treturn err\n\t}\n")
	}

	for _, pf := range fields {
		if pf.field.TypeKind != codegen.InlineFragment {
			continue
		}
		buf.WriteString("\tif t.")
		buf.WriteString(pf.goName)
		buf.WriteString(" != nil {\n\t\tif err := client.MergeJSONObject(merged, t.")
		buf.WriteString(pf.goName)
		buf.WriteString("); err != nil {\n\t\t\treturn err\n\t\t}\n\t}\n")
	}

	buf.WriteString("\treturn json.MarshalEncode(enc, merged, json.Deterministic(true))\n}\n")
}

// writeGetter writes the getter of a field. The getter can be called on a nil receiver, in which case it returns
// the zero value of the field.
//
// A field of a struct type is returned as a pointer to the field, so that getters can be chained
// (t.GetUser().GetName()): getters have pointer receivers, and a returned struct value is not addressable. The
// returned pointer is never nil; on a nil receiver it points to a new zero value. Other types (scalars, pointers,
// slices) are returned as values.
func writeGetter(buf *bytes.Buffer, typeName string, pf preparedField) {
	_, isStruct := pf.field.Type.Underlying().(*types.Struct)

	buf.WriteString("func (t *")
	buf.WriteString(typeName)
	buf.WriteString(") Get")
	buf.WriteString(pf.goName)
	buf.WriteString("() ")
	if isStruct {
		buf.WriteByte('*')
	}
	buf.WriteString(pf.typeStr)
	buf.WriteString(" {\n\tif t == nil {\n\t\tt = &")
	buf.WriteString(typeName)
	buf.WriteString("{}\n\t}\n\treturn ")
	if isStruct {
		buf.WriteByte('&')
	}
	buf.WriteString("t.")
	buf.WriteString(pf.goName)
	buf.WriteString("\n}\n")
}
