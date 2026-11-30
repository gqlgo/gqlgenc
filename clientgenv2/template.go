package clientgenv2

import (
	"bytes"
	_ "embed" // used to load template file
	"fmt"
	"go/types"
	"strconv"
	"strings"

	"github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/codegen/templates"

	gqlgencConfig "github.com/gqlgo/gqlgenc/config"
)

// The template of the generated file, in the order it is written:
//
//   - clientHeaderTemplate: the imports, the client and its interface
//   - responseTypesTemplate: the fragments, the operation responses and the
//     types nested in them, with their getters
//   - clientOperationsTemplate: the documents and the method of each operation
//
// A part that follows another starts with a trimming action, so that the
// whitespace between the parts does not reach the output.
var (
	//go:embed client_header.gotpl
	clientHeaderTemplate string
	//go:embed response_types.gotpl
	responseTypesTemplate string
	//go:embed client_operations.gotpl
	clientOperationsTemplate string
)

// RenderTemplate writes the client and the response types to the client output.
//
// Arguments:
//   - cfg: the gqlgen config; its packages resolve the imports of the output
//   - fragments, operations, operationResponses, structSources: what to render
//   - generateCfg: the generate section of the gqlgenc config
//   - client: the client output
//
// Returns:
//   - error: non-nil if the file cannot be rendered or written
//
// Preconditions:
//   - generateCfg is not nil
//
// Postconditions:
//   - client.Filename holds the client and the response types
func RenderTemplate(cfg *config.Config, fragments []*Fragment, operations []*Operation, operationResponses []*OperationResponse, structSources []*StructSource, generateCfg *gqlgencConfig.GenerateConfig, client config.PackageConfig) error {
	return renderOutputs(cfg, fragments, operations, operationResponses, structSources, generateCfg, client, config.PackageConfig{})
}

// renderOutputs writes the client and the response types: to the client
// output, or the response types to an output of their own.
//
// Arguments:
//   - cfg: the gqlgen config; its packages resolve the imports of the outputs
//   - fragments, operations, operationResponses, structSources: what to render
//   - generateCfg: the generate section of the gqlgenc config
//   - client: the client output
//   - response: the output of the response types; not defined to write them
//     to the client output
//
// Returns:
//   - error: non-nil if a file cannot be rendered or written
//
// Preconditions:
//   - generateCfg is not nil
//   - the response types were built for the package of response when it is
//     defined, otherwise for the package of client
//
// Postconditions:
//   - when response is defined, response.Filename holds the response types and
//     client.Filename holds the client, which refers to them through an import
//     when the packages differ
//   - otherwise client.Filename holds both
func renderOutputs(cfg *config.Config, fragments []*Fragment, operations []*Operation, operationResponses []*OperationResponse, structSources []*StructSource, generateCfg *gqlgencConfig.GenerateConfig, client, response config.PackageConfig) error {
	data := map[string]any{
		"Fragment":            fragments,
		"Operation":           operations,
		"OperationResponse":   operationResponses,
		"GenerateClient":      generateCfg.ShouldGenerateClient(),
		"GenerateGetters":     generateCfg.ShouldGenerateGetters(),
		"StructSources":       structSources,
		"ClientInterfaceName": generateCfg.GetClientInterfaceName(),
	}

	if !response.IsDefined() {
		return renderFile(cfg, client, client.Pkg(), strings.Join([]string{clientHeaderTemplate, responseTypesTemplate, clientOperationsTemplate}, ""), fragments, generateCfg.ShouldReturnPointerOnlyForGeneratedStructs(), data)
	}

	// Before the client: the client imports the package of the response types,
	// which may not exist until this file is written.
	err := renderFile(cfg, response, response.Pkg(), responseTypesTemplate, fragments, generateCfg.ShouldReturnPointerOnlyForGeneratedStructs(), data)
	if err != nil {
		return err
	}

	return renderFile(cfg, client, response.Pkg(), strings.Join([]string{clientHeaderTemplate, clientOperationsTemplate}, ""), fragments, generateCfg.ShouldReturnPointerOnlyForGeneratedStructs(), data)
}

// renderFile writes one generated file.
//
// Arguments:
//   - cfg: the gqlgen config; its packages resolve the imports of the file
//   - output: the file and its package
//   - responsePackage: the package the response types are declared in
//   - fileTemplate: the template of the file
//   - fragments: every fragment, for the conversion getters
//   - pointerOnlyForGeneratedStructs: whether a getter returns a pointer only
//     for a field whose type is a generated struct
//   - data: the data of the template
//
// Returns:
//   - error: non-nil if the file cannot be rendered or written
//
// Preconditions:
//   - none
//
// Postconditions:
//   - a response type is written with the name of its package when output is
//     in another package
func renderFile(cfg *config.Config, output config.PackageConfig, responsePackage *types.Package, fileTemplate string, fragments []*Fragment, pointerOnlyForGeneratedStructs bool, data map[string]any) error {
	genGettersGenerator := &GenGettersGenerator{
		ClientPackageName:              responsePackage.Name(),
		ResponsePackagePath:            responsePackage.Path(),
		PointerOnlyForGeneratedStructs: pointerOnlyForGeneratedStructs,
	}

	// structDef spells field types with gqlgen's ref, not LookupType, because ref also writes interface{} as any.
	ref, ok := templates.Funcs()["ref"].(func(types.Type) string)
	if !ok {
		return fmt.Errorf("%s generating failed: gqlgen's ref template func has an unexpected type", output.Filename)
	}

	err := templates.Render(templates.Options{
		PackageName: output.Package,
		Filename:    output.Filename,
		Template:    fileTemplate,
		Data:        data,
		Packages:    cfg.Packages,
		PackageDoc:  "// Code generated by github.com/gqlgo/gqlgenc, DO NOT EDIT.\n",
		Funcs: map[string]any{
			"genGetters":           genGettersGenerator.GenFunc(),
			"genConversionGetters": genGettersGenerator.ConversionGettersFunc(fragments),
			"structDef": func(t types.Type) string {
				return structDef(t, ref)
			},
			// responseType spells the response type called name as the file being
			// rendered has to: with the name of its package when the file is in
			// another one.
			"responseType": func(name string) string {
				return ref(types.NewNamed(types.NewTypeName(0, responsePackage, name, nil), types.NewStruct(nil, nil), nil))
			},
		},
	})
	if err != nil {
		return fmt.Errorf("%s generating failed: %w", output.Filename, err)
	}

	return nil
}

// structDef renders the Go type of a generated type declaration.
//
// Arguments:
//   - t: the type to render
//   - lookupType: renders a type that is not a struct, and each field type of
//     a struct; the template passes the `ref` template func
//
// Returns:
//   - string: the Go type expression; for a struct, written field by field so
//     that tags come out as raw string literals (`json:"id"`) instead of the
//     escaped form go/types prints ("json:\"id\"")
//
// Preconditions:
//   - none
//
// Postconditions:
//   - field types are spelled exactly as lookupType spells them
//   - a tag that itself contains a backtick keeps the quoted form
func structDef(t types.Type, lookupType func(types.Type) string) string {
	st, ok := t.(*types.Struct)
	if !ok {
		return lookupType(t)
	}

	var b strings.Builder

	b.WriteString("struct {\n")

	for i := range st.NumFields() {
		field := st.Field(i)
		if !field.Embedded() {
			b.WriteString(field.Name() + " ")
		}

		b.WriteString(lookupType(field.Type()))

		if tag := st.Tag(i); tag != "" {
			if strings.ContainsRune(tag, '`') {
				b.WriteString(" " + strconv.Quote(tag))
			} else {
				b.WriteString(" `" + tag + "`")
			}
		}

		b.WriteString("\n")
	}

	b.WriteString("}")

	return b.String()
}

type GenGettersGenerator struct {
	ClientPackageName string
	// ResponsePackagePath is the import path of the package the generated
	// response types are declared in.
	ResponsePackagePath string
	// PointerOnlyForGeneratedStructs makes a getter return a pointer to the field
	// only when the type of the field is a generated struct. When false, every
	// field of a named type is returned as a pointer.
	PointerOnlyForGeneratedStructs bool
}

func (g *GenGettersGenerator) GenFunc() func(name string, p types.Type) (string, error) {
	// This method returns a string of getters for a struct.
	// The idea is to be able to chain calls safely without having to check for nil.
	// To make this work we need to return a pointer to the struct if the field is a struct.
	return func(name string, p types.Type) (string, error) {
		var it *types.Struct

		it, ok := p.(*types.Struct)
		if !ok {
			return "", nil
		}

		var buf bytes.Buffer

		for field := range it.Fields() {
			returns, err := g.returnTypeName(field.Type(), false)
			if err != nil {
				return "", fmt.Errorf("getter %s.Get%s: %w", name, field.Name(), err)
			}

			buf.WriteString("func (t *" + name + ") Get" + field.Name() + "() " + returns + "{\n")
			buf.WriteString("if t == nil {\n t = &" + name + "{}\n}\n")

			pointerOrNot := ""
			if named, ok := field.Type().(*types.Named); ok && g.returnsPointer(named) {
				pointerOrNot = "&"
			}

			buf.WriteString("return " + pointerOrNot + "t." + field.Name() + "\n}\n")
		}

		return buf.String(), nil
	}
}

// ConversionGettersFunc returns a template function that generates conversion getters
// for spread fragments. Each getter constructs the original fragment type from the
// flattened parent struct's fields.
//
// Arguments:
//   - allFragments: every fragment of the query documents, to resolve a spread by name
//
// Returns:
//   - func: takes the Go name and the struct type of the fragment that spreads, and
//     its spreads; returns the getters as Go source
//
// Preconditions:
//   - none
//
// Postconditions:
//   - a spread whose fragment is not in allFragments, and an owner that is not a
//     struct, produce no getter
func (g *GenGettersGenerator) ConversionGettersFunc(allFragments []*Fragment) func(ownerName string, ownerType types.Type, spreads []*SpreadFragmentInfo) string {
	fragmentMap := make(map[string]*Fragment, len(allFragments))
	for _, f := range allFragments {
		fragmentMap[f.Name] = f
	}

	return func(ownerName string, ownerType types.Type, spreads []*SpreadFragmentInfo) string {
		ownerStruct, ok := ownerType.(*types.Struct)
		if !ok || len(spreads) == 0 {
			return ""
		}

		var buf bytes.Buffer

		for _, spread := range spreads {
			targetStruct := resolveTargetFragment(fragmentMap, spread)
			if targetStruct == nil {
				continue
			}

			g.writeConversionGetter(&buf, ownerName, ownerStruct, g.typeName(spread.Type), targetStruct)
		}

		return buf.String()
	}
}

// resolveTargetFragment looks up a spread fragment's definition and returns its
// underlying struct type, or nil if not found.
func resolveTargetFragment(fragmentMap map[string]*Fragment, spread *SpreadFragmentInfo) *types.Struct {
	targetFragment, ok := fragmentMap[spread.Name]
	if !ok {
		return nil
	}

	targetStruct, ok := targetFragment.Type.(*types.Struct)
	if !ok {
		return nil
	}

	return targetStruct
}

// writeConversionGetter writes a single conversion getter method that constructs
// the target fragment type from the owner struct's fields.
//
// Arguments:
//   - buf: the buffer to write the method to
//   - ownerName: the Go name of the struct the getter is declared on
//   - ownerStruct: the struct type of the owner
//   - targetTypeName: the Go name of the fragment type the getter returns
//   - targetStruct: the struct type of that fragment
//
// Preconditions:
//   - none
//
// Postconditions:
//   - the getter is a single struct literal when every field can be written as an
//     expression, and a sequence of statements when a field needs a nil check or a loop
//   - a target field the owner does not have is left at its zero value
func (g *GenGettersGenerator) writeConversionGetter(buf *bytes.Buffer, ownerName string, ownerStruct *types.Struct, targetTypeName string, targetStruct *types.Struct) {
	buf.WriteString("func (t *" + ownerName + ") Get" + targetTypeName + "() *" + targetTypeName + " {\n")
	buf.WriteString("if t == nil {\n t = &" + ownerName + "{}\n}\n")

	literal, ok := g.structLiteral(targetTypeName, targetStruct, ownerStruct, "t")
	if ok {
		buf.WriteString("return &" + literal + "\n}\n")

		return
	}

	buf.WriteString("res := &" + targetTypeName + "{}\n")
	g.writeStructConversion(buf, "res", targetStruct, "t", ownerStruct, 0)
	buf.WriteString("return res\n}\n")
}

// structLiteral renders a struct literal of the target type whose fields are read from the source.
//
// Arguments:
//   - targetTypeName: the Go name of the target struct type
//   - targetStruct: the target struct type
//   - sourceStruct: the struct type the values are read from
//   - sourceExpr: the Go expression of the source value
//
// Returns:
//   - string: the literal, e.g. `T{A: t.A, B: U{C: t.B.C}}`
//   - bool: false when a field cannot be written as an expression
//
// Preconditions:
//   - none
//
// Postconditions:
//   - a target field the source does not have is left out of the literal
func (g *GenGettersGenerator) structLiteral(targetTypeName string, targetStruct, sourceStruct *types.Struct, sourceExpr string) (string, bool) {
	var b strings.Builder

	b.WriteString(targetTypeName + "{\n")

	for targetField := range targetStruct.Fields() {
		sourceField := fieldByName(sourceStruct, targetField.Name())
		if sourceField == nil {
			continue
		}

		expr, ok := g.conversionExpr(targetField.Type(), sourceField.Type(), sourceExpr+"."+sourceField.Name())
		if !ok {
			return "", false
		}

		b.WriteString(targetField.Name() + ": " + expr + ",\n")
	}

	b.WriteString("}")

	return b.String(), true
}

// conversionExpr renders an expression that converts a source value to the target type.
//
// Arguments:
//   - targetType: the type to produce
//   - sourceType: the type of the source value
//   - sourceExpr: the Go expression of the source value
//
// Returns:
//   - string: sourceExpr itself when the types are the same, or a struct literal
//     when both are named struct values
//   - bool: false when the conversion needs a nil check or a loop, i.e. the types
//     differ and one of them is a pointer, a slice, or not a struct
//
// Preconditions:
//   - none
//
// Postconditions:
//   - none
func (g *GenGettersGenerator) conversionExpr(targetType, sourceType types.Type, sourceExpr string) (string, bool) {
	if sameType(targetType, sourceType) {
		return sourceExpr, true
	}

	targetStruct, sourceStruct := namedStruct(targetType), namedStruct(sourceType)
	if targetStruct == nil || sourceStruct == nil {
		return "", false
	}

	return g.structLiteral(g.typeName(targetType), targetStruct, sourceStruct, sourceExpr)
}

// writeStructConversion writes statements that fill each field of the target struct from the source.
//
// Arguments:
//   - buf: the buffer to write the statements to
//   - targetExpr: the Go expression of the target value, a struct or a non-nil pointer to one
//   - targetStruct: the struct type of the target
//   - sourceExpr: the Go expression of the source value, a struct or a non-nil pointer to one
//   - sourceStruct: the struct type of the source
//   - depth: the nesting depth of loops around these statements, used to name loop variables
//
// Preconditions:
//   - none
//
// Postconditions:
//   - a target field the source does not have gets no statement
func (g *GenGettersGenerator) writeStructConversion(buf *bytes.Buffer, targetExpr string, targetStruct *types.Struct, sourceExpr string, sourceStruct *types.Struct, depth int) {
	for targetField := range targetStruct.Fields() {
		sourceField := fieldByName(sourceStruct, targetField.Name())
		if sourceField == nil {
			continue
		}

		g.writeConversion(buf, targetExpr+"."+targetField.Name(), targetField.Type(), sourceExpr+"."+sourceField.Name(), sourceField.Type(), depth)
	}
}

// writeConversion writes statements that assign the converted source value to the target.
//
// Arguments:
//   - buf: the buffer to write the statements to
//   - targetExpr: the assignable Go expression of the target
//   - targetType: the type of the target
//   - sourceExpr: the Go expression of the source value
//   - sourceType: the type of the source value
//   - depth: the nesting depth of loops around these statements, used to name loop variables
//
// Preconditions:
//   - the target holds its zero value
//
// Postconditions:
//   - a nil source pointer or slice leaves the target nil
//   - a struct value is converted to a pointer target without a nil check
//   - other types that differ in shape, e.g. a pointer and a slice, are assigned directly,
//     which does not compile; the merged struct of the owner never has such a field
func (g *GenGettersGenerator) writeConversion(buf *bytes.Buffer, targetExpr string, targetType types.Type, sourceExpr string, sourceType types.Type, depth int) {
	expr, ok := g.conversionExpr(targetType, sourceType, sourceExpr)
	if ok {
		buf.WriteString(targetExpr + " = " + expr + "\n")

		return
	}

	switch target := targetType.(type) {
	case *types.Pointer:
		// The source is a pointer too, or a struct value: a field typed as a fragment
		// is a pointer even when the owner merged the same non-null field into a struct.
		sourceElem, sourceIsPointer := pointerElem(sourceType)

		targetStruct, sourceStruct := namedStruct(target.Elem()), namedStruct(sourceElem)
		if targetStruct == nil || sourceStruct == nil {
			break
		}

		if sourceIsPointer {
			buf.WriteString("if " + sourceExpr + " != nil {\n")
		}

		literal, ok := g.structLiteral(g.typeName(target.Elem()), targetStruct, sourceStruct, sourceExpr)
		if ok {
			buf.WriteString(targetExpr + " = &" + literal + "\n")
		} else {
			buf.WriteString(targetExpr + " = &" + g.typeName(target.Elem()) + "{}\n")
			g.writeStructConversion(buf, targetExpr, targetStruct, sourceExpr, sourceStruct, depth)
		}

		if sourceIsPointer {
			buf.WriteString("}\n")
		}

		return
	case *types.Slice:
		source, ok := sourceType.(*types.Slice)
		if !ok {
			break
		}

		index := "i" + strconv.Itoa(depth)

		buf.WriteString("if " + sourceExpr + " != nil {\n")
		buf.WriteString(targetExpr + " = make(" + g.sliceTypeName(target) + ", len(" + sourceExpr + "))\n")
		buf.WriteString("for " + index + " := range " + sourceExpr + " {\n")
		g.writeConversion(buf, targetExpr+"["+index+"]", target.Elem(), sourceExpr+"["+index+"]", source.Elem(), depth+1)
		buf.WriteString("}\n}\n")

		return
	case *types.Named:
		targetStruct, sourceStruct := namedStruct(targetType), namedStruct(sourceType)
		if targetStruct == nil || sourceStruct == nil {
			break
		}

		g.writeStructConversion(buf, targetExpr, targetStruct, sourceExpr, sourceStruct, depth)

		return
	}

	buf.WriteString(targetExpr + " = " + sourceExpr + "\n")
}

// sliceTypeName renders a slice type whose element is a named type, a pointer to
// one, or another such slice, with the short name of the named type.
//
// Arguments:
//   - t: the slice type
//
// Returns:
//   - string: the Go type expression, e.g. `[]*BookMeta_Metas`
//
// Preconditions:
//   - the named type belongs to the client package
//
// Postconditions:
//   - none
func (g *GenGettersGenerator) sliceTypeName(t *types.Slice) string {
	switch elem := t.Elem().(type) {
	case *types.Slice:
		return "[]" + g.sliceTypeName(elem)
	case *types.Pointer:
		return "[]*" + g.typeName(elem.Elem())
	default:
		return "[]" + g.typeName(elem)
	}
}

// pointerElem returns the type a pointer points to.
//
// Arguments:
//   - t: the type to inspect
//
// Returns:
//   - types.Type: the element type when t is a pointer, otherwise t itself
//   - bool: whether t is a pointer
//
// Preconditions:
//   - none
//
// Postconditions:
//   - none
func pointerElem(t types.Type) (types.Type, bool) {
	pointer, ok := t.(*types.Pointer)
	if !ok {
		return t, false
	}

	return pointer.Elem(), true
}

// sameType reports whether two types are spelled the same, package path included.
// Named types are built separately for every use, so types.Identical does not
// tell that two of them are the same generated type.
//
// Arguments:
//   - a: the first type
//   - b: the second type
//
// Returns:
//   - bool: true when both types have the same full type string
//
// Preconditions:
//   - none
//
// Postconditions:
//   - none
func sameType(a, b types.Type) bool {
	return a.String() == b.String()
}

// fieldByName returns the field of a struct with the given Go name.
//
// Arguments:
//   - st: the struct type to search
//   - name: the Go name of the field
//
// Returns:
//   - *types.Var: the field, or nil when the struct has no such field
//
// Preconditions:
//   - none
//
// Postconditions:
//   - none
func fieldByName(st *types.Struct, name string) *types.Var {
	for field := range st.Fields() {
		if field.Name() == name {
			return field
		}
	}

	return nil
}

// returnTypeName renders the Go type of a getter's return value.
//
// Arguments:
//   - t: the field type
//   - nested: true when t is an element of a pointer, slice, or map, in which
//     case named types are not wrapped in a pointer
//
// Returns:
//   - string: the Go type expression, qualified with the package name when the
//     type comes from another package
//   - error: non-nil when t is a kind the generator cannot express
//
// Preconditions:
//   - none
//
// Postconditions:
//   - a named type at the top level is returned as a pointer when
//     g.returnsPointer says so, so that getters can be chained without nil checks
func (g *GenGettersGenerator) returnTypeName(t types.Type, nested bool) (string, error) {
	switch it := t.(type) {
	case *types.Basic:
		return it.String(), nil
	case *types.Pointer:
		elem, err := g.returnTypeName(it.Elem(), true)
		if err != nil {
			return "", err
		}

		return "*" + elem, nil
	case *types.Slice:
		elem, err := g.returnTypeName(it.Elem(), true)
		if err != nil {
			return "", err
		}

		return "[]" + elem, nil
	case *types.Named:
		// Prefer gqlgen's import-aware printer so getters agree with struct
		// field tags when two packages share a name (same client package name
		// as an autobound import, or two autobound packages both named
		// "domain"). Fall back to the name comparison when no render is in
		// progress (unit tests).
		var name string
		if templates.CurrentImports != nil {
			name = templates.CurrentImports.LookupType(it)
		} else {
			name = it.Obj().Name()
			if it.Obj().Pkg() != nil && it.Obj().Pkg().Name() != g.ClientPackageName {
				name = namedTypeString(it)
			}
		}

		if nested || !g.returnsPointer(it) {
			return name, nil
		}

		return "*" + name, nil
	case *types.Interface:
		return "any", nil
	case *types.Map:
		key, err := g.returnTypeName(it.Key(), true)
		if err != nil {
			return "", err
		}

		elem, err := g.returnTypeName(it.Elem(), true)
		if err != nil {
			return "", err
		}

		return "map[" + key + "]" + elem, nil
	case *types.Alias:
		return g.returnTypeName(it.Underlying(), nested)
	default:
		return "", fmt.Errorf("unsupported type %s (%T) in getter return type", t, t)
	}
}

// returnsPointer reports whether the getter of a field of a named type returns
// a pointer to the field instead of its value.
//
// Arguments:
//   - named: the type of the field
//
// Returns:
//   - bool: true for every named type by default; with
//     g.PointerOnlyForGeneratedStructs, true only for a struct declared in the
//     package of the response types
//
// Preconditions:
//   - none
//
// Postconditions:
//   - none
func (g *GenGettersGenerator) returnsPointer(named *types.Named) bool {
	if !g.PointerOnlyForGeneratedStructs {
		return true
	}

	if _, ok := named.Underlying().(*types.Struct); !ok {
		return false
	}

	pkg := named.Obj().Pkg()

	return pkg != nil && pkg.Path() == g.ResponsePackagePath
}

// typeName extracts the short type name from a types.Type.
func (g *GenGettersGenerator) typeName(t types.Type) string {
	switch it := t.(type) {
	case *types.Named:
		s := strings.Split(it.String(), ".")
		return s[len(s)-1]
	case *types.Pointer:
		return g.typeName(it.Elem())
	default:
		return t.String()
	}
}

// namedStruct returns the struct type behind a named struct type.
//
// Arguments:
//   - t: the type to inspect
//
// Returns:
//   - *types.Struct: the underlying struct, or nil when t is not a named struct;
//     a pointer to a named struct is not one
//
// Preconditions:
//   - none
//
// Postconditions:
//   - none
func namedStruct(t types.Type) *types.Struct {
	named, ok := t.(*types.Named)
	if !ok {
		return nil
	}

	st, ok := named.Underlying().(*types.Struct)
	if !ok {
		return nil
	}

	return st
}

func namedTypeString(named *types.Named) string {
	// オブジェクトからパッケージ情報を取得
	pkg := named.Obj().Pkg()

	// パッケージ情報がない場合、型名のみを返す
	if pkg == nil {
		return named.Obj().Name()
	}

	// パッケージ名と型名を結合して返す
	return fmt.Sprintf("%s.%s", pkg.Name(), named.Obj().Name())
}
