package codegen

import (
	"errors"
	"fmt"
	gotypes "go/types"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/gosrc"
	"github.com/Yamashou/gqlgenc/v3/internal/typebind"

	graphql "github.com/vektah/gqlparser/v2/ast"
)

// ResponseType represents one response type declared in query_gen.go. One is created for each operation, each
// field's selection set, each fragment, and each inline fragment branch.
type ResponseType struct {
	// Name is the Go type name.
	Name string
	// Fields are the declared fields: one per Go field name, sorted by selection name.
	Fields Fields
}

type possibleTypesKey struct {
	typeCondition string
	enclosingName string
}

type fragmentBindResult struct {
	typ  gotypes.Type
	name string
	ok   bool
}

type modelTypeKey struct {
	typeName string
	nonNull  bool
}

type modelTypeEntry struct {
	typ gotypes.Type
	err error
}

// modelTypeCache memoizes resolved bound Go types across field leaves and operation variables.
type modelTypeCache struct {
	entries map[modelTypeKey]modelTypeEntry
}

func newModelTypeCache() *modelTypeCache {
	return &modelTypeCache{entries: map[modelTypeKey]modelTypeEntry{}}
}

func (c *modelTypeCache) resolve(binder *typebind.Binder, models map[string]string, typeName string, nonNull bool) (gotypes.Type, error) {
	if c == nil {
		return resolveModelType(binder, models, typeName, nonNull)
	}

	key := modelTypeKey{typeName: typeName, nonNull: nonNull}
	if entry, ok := c.entries[key]; ok {
		return entry.typ, entry.err
	}

	typ, err := resolveModelType(binder, models, typeName, nonNull)
	c.entries[key] = modelTypeEntry{typ: typ, err: err}

	return typ, err
}

var emptyStructType = gotypes.NewStruct(nil, nil)

type typeOriginKind uint8

const (
	originOperation typeOriginKind = iota + 1
	originFragment
	originField
	originInlineFragment
)

type typeNameOrigin struct {
	kind   typeOriginKind
	name   string
	parent string
}

func (o typeNameOrigin) String() string {
	switch o.kind {
	case originOperation:
		return "operation " + o.name
	case originFragment:
		return "fragment " + o.name
	case originField:
		return fmt.Sprintf("field %s in %s", o.name, o.parent)
	case originInlineFragment:
		return fmt.Sprintf("inline fragment on %s in %s", o.name, o.parent)
	default:
		return o.name
	}
}

type GoTypeGenerator struct {
	cfg      *config.Config
	schema   *graphql.Schema
	queryPkg *gotypes.Package
	// models is the bound Go type ("import/path.TypeName") for each schema type name.
	models map[string]string
	binder *typebind.Binder
	// types is the table of types to generate, keyed by Go type name.
	types map[string]*ResponseType
	err   error
	// typeNameOrigins holds, for each generated type name, the selection that generates the type (claimTypeName).
	typeNameOrigins map[string]typeNameOrigin
	// typeNameErr is the first collision where different selections used the same type name. It is reported after err.
	typeNameErr error
	// objectTypes caches sorted concrete Object type names per schema definition name.
	objectTypes map[string][]string
	// possibleTypes caches narrowed concrete Object type names per (typeCondition, enclosing) pair.
	possibleTypes map[possibleTypesKey][]string
	// fragmentTypes caches generated named types of fragments spread more than once.
	fragmentTypes map[string]gotypes.Type
	// fragmentBindings caches @goFragment / autobind lookups per fragment name.
	fragmentBindings map[string]fragmentBindResult
	// modelTypes caches resolved Go types of leaf scalars and enums.
	modelTypes *modelTypeCache
}

// NewGoTypeGenerator creates a GoTypeGenerator. schema is the loaded schema, models are the bindings of schema
// types, and binder is the binder that resolves bound Go types.
func NewGoTypeGenerator(cfg *config.Config, schema *graphql.Schema, models map[string]string, binder *typebind.Binder) *GoTypeGenerator {
	return &GoTypeGenerator{
		cfg:              cfg,
		schema:           schema,
		queryPkg:         cfg.QueryGen.Pkg(),
		models:           models,
		binder:           binder,
		types:            map[string]*ResponseType{},
		typeNameOrigins:  map[string]typeNameOrigin{},
		typeNameErr:      nil,
		objectTypes:      map[string][]string{},
		possibleTypes:    map[possibleTypesKey][]string{},
		fragmentTypes:    map[string]gotypes.Type{},
		fragmentBindings: map[string]fragmentBindResult{},
		modelTypes:       newModelTypeCache(),
	}
}

// CreateResponseTypes creates every type representing operation responses, including the nested types of selection
// sets, and returns them sorted by type name.
func (g *GoTypeGenerator) CreateResponseTypes(operations graphql.OperationList) ([]*ResponseType, error) {
	for _, operation := range operations {
		// The Document constants in client_gen.go and query_gen.go refer to operation names converted to Go names
		// (gosrc.ToGo: getUser → GetUser, GetUserId → GetUserID). Unless the types are declared with the same
		// names, operation names not in Go-name form would leave the references dangling.
		typeName := gosrc.ToGo(operation.Name)
		fields := g.newFields(typeName, operation.SelectionSet)
		g.claimTypeName(typeName, typeNameOrigin{kind: originOperation, name: operation.Name})
		g.newResponseTypeSorted(typeName, fields)
	}

	if g.err != nil {
		return nil, g.err
	}

	// Type name collisions are reported after other errors. A Go field name collision (foo_bar and fooBar) also
	// produces overlapping type names (both <parent type>_FooBar), so the field name collision error, which shows how
	// to fix it, is returned first.
	if g.typeNameErr != nil {
		return nil, g.typeNameErr
	}

	return slices.SortedFunc(maps.Values(g.types), func(a, b *ResponseType) int {
		return strings.Compare(a.Name, b.Name)
	}), nil
}

// setErr keeps only the first error that occurred (first-error-wins). Type generation does not stop midway and
// returns g.err after the traversal, so later errors must not overwrite the first cause.
func (g *GoTypeGenerator) setErr(err error) {
	if err != nil && g.err == nil {
		g.err = err
	}
}

func (g *GoTypeGenerator) newFields(parentTypeName string, selectionSet graphql.SelectionSet) Fields {
	selectionSet = mergeSelections(selectionSet)

	fields := make(Fields, 0, len(selectionSet))
	for _, selection := range selectionSet {
		fields = append(fields, g.newField(parentTypeName, selection))
	}

	if fields.hasDuplicateGoName() {
		g.setErr(fields.checkGoNameCollision(parentTypeName))

		return fields.dedupAndSort()
	}

	slices.SortFunc(fields, func(a, b *Field) int {
		return strings.Compare(a.Name, b.Name)
	})

	return fields
}

// mergeSelections merges selections that appear multiple times in the same selection set into one, following
// GraphQL's field collection rules. Without merging, the same Go type name would be created twice, only the later
// selection would survive, and the earlier selection's subfields would be dropped from the generated type
// (gqlgo/gqlgenc#282).
//
//   - Fields with the same response key (alias): all selections are merged at the position of the first (mergeFields)
//   - Inline fragments on the same type: the later selections' selections are added to the first. Those without a
//     type condition (`... { id }`, `... @include(if: $x) { id }`) are treated as conditions on the enclosing type
//   - Spreads of the same fragment: only the first is kept
//
// Precondition: selectionSet has been validated (the ObjectDefinition of inline fragments is bound).
// The AST is also used to generate the Document sent to the server, so it is not modified; merged selections are
// returned as copies.
func mergeSelections(selectionSet graphql.SelectionSet) graphql.SelectionSet {
	if len(selectionSet) == 0 {
		return nil
	}
	if len(selectionSet) == 1 {
		if sel, ok := selectionSet[0].(*graphql.InlineFragment); ok {
			if resolved := inlineFragmentOnEnclosingType(sel); resolved != sel {
				return graphql.SelectionSet{resolved}
			}
		}

		return selectionSet
	}

	if !needsSelectionMerge(selectionSet) {
		return selectionSet
	}

	// Collect the field selections with the same response key, in order of appearance. How conditions
	// (@skip / @include) are handled is decided by looking at all selections with the same key, so they are passed
	// together rather than two at a time.
	fieldsByAlias := make(map[string][]*graphql.Field, len(selectionSet))
	for _, selection := range selectionSet {
		if field, ok := selection.(*graphql.Field); ok {
			fieldsByAlias[field.Alias] = append(fieldsByAlias[field.Alias], field)
		}
	}

	merged := make(graphql.SelectionSet, 0, len(selectionSet))
	// To merge at the position of first appearance, remember the position in merged per selection kind and key.
	positions := make(map[string]int, len(selectionSet))
	inlineFragments := make(map[string]*graphql.InlineFragment)

	for _, selection := range selectionSet {
		switch sel := selection.(type) {
		case *graphql.Field:
			key := "field:" + sel.Alias
			if _, ok := positions[key]; ok {
				continue
			}
			positions[key] = len(merged)
			merged = append(merged, mergeFields(fieldsByAlias[sel.Alias]))
		case *graphql.InlineFragment:
			sel = inlineFragmentOnEnclosingType(sel)
			key := "inlineFragment:" + sel.TypeCondition
			if first, ok := inlineFragments[sel.TypeCondition]; ok {
				sel = mergeInlineFragment(first, sel)
				merged[positions[key]] = sel
			} else {
				positions[key] = len(merged)
				merged = append(merged, sel)
			}
			inlineFragments[sel.TypeCondition] = sel
		case *graphql.FragmentSpread:
			key := "fragmentSpread:" + sel.Name
			if _, ok := positions[key]; ok {
				continue
			}
			positions[key] = len(merged)
			merged = append(merged, sel)
		}
	}

	return merged
}

// needsSelectionMerge reports whether selectionSet has duplicate field aliases, duplicate inline fragment type
// conditions, typeless inline fragments that need resolving, or duplicate fragment spreads. Most selection sets
// have none of these and can be used as-is without allocating maps.
func needsSelectionMerge(selectionSet graphql.SelectionSet) bool {
	const smallSelectionSetLimit = 16
	if len(selectionSet) > smallSelectionSetLimit {
		return true
	}

	for i, sel := range selectionSet {
		switch a := sel.(type) {
		case *graphql.Field:
			for _, prev := range selectionSet[:i] {
				if b, ok := prev.(*graphql.Field); ok && a.Alias == b.Alias {
					return true
				}
			}
		case *graphql.InlineFragment:
			if a.TypeCondition == "" && a.ObjectDefinition != nil {
				return true
			}
			for _, prev := range selectionSet[:i] {
				if b, ok := prev.(*graphql.InlineFragment); ok && a.TypeCondition == b.TypeCondition {
					return true
				}
			}
		case *graphql.FragmentSpread:
			for _, prev := range selectionSet[:i] {
				if b, ok := prev.(*graphql.FragmentSpread); ok && a.Name == b.Name {
					return true
				}
			}
		}
	}

	return false
}

// mergeFields returns a copy merging the selections with the same response key (in order of appearance) into one.
// If there is only one selection, it is returned as is. The subselections of all selections are concatenated in
// order (mergeSelections at the next level merges them further).
//
// @skip / @include are handled as follows.
//   - The merged field: if any selection has no condition, the conditions are removed (the server always returns
//     the field, so a non-null field is not made a pointer). Otherwise the first selection's conditions are kept (if
//     every condition is false the field is not returned, so it becomes a pointer)
//   - Subselections: if the selections' conditions differ, the subselections of each conditional selection get
//     that selection's conditions. Even when the merged field is in the response, subfields of a selection whose
//     condition is false are not returned, so everything except what also appears in an unconditional selection
//     becomes a pointer
//
// Precondition: fields is not empty, and all have the same Alias.
func mergeFields(fields []*graphql.Field) *graphql.Field {
	first := fields[0]
	if len(fields) == 1 {
		return first
	}

	sameConditions := true
	for _, field := range fields[1:] {
		if conditionKey(field.Directives) != conditionKey(first.Directives) {
			sameConditions = false
			break
		}
	}

	merged := *first
	merged.SelectionSet = nil
	unconditional := false
	for _, field := range fields {
		conditions := conditionalDirectives(field.Directives)
		if len(conditions) == 0 {
			unconditional = true
		}

		if sameConditions || len(conditions) == 0 {
			merged.SelectionSet = append(merged.SelectionSet, field.SelectionSet...)
			continue
		}
		merged.SelectionSet = append(merged.SelectionSet, withConditions(field.SelectionSet, conditions)...)
	}

	if unconditional {
		merged.Directives = withoutConditionalDirectives(first.Directives)
	}

	return &merged
}

// conditionalDirectives returns only @skip / @include, in the order written.
func conditionalDirectives(directives graphql.DirectiveList) graphql.DirectiveList {
	var conditions graphql.DirectiveList
	for _, directive := range directives {
		if directive.Name == skipDirectiveName || directive.Name == includeDirectiveName {
			conditions = append(conditions, directive)
		}
	}

	return conditions
}

// conditionKey turns the names and arguments of @skip / @include into one string. Selections with the same
// conditions produce the same string.
func conditionKey(directives graphql.DirectiveList) string {
	var key strings.Builder
	for _, directive := range conditionalDirectives(directives) {
		key.WriteString("@" + directive.Name)
		for _, argument := range directive.Arguments {
			key.WriteString("(" + argument.Name + ":" + argument.Value.String() + ")")
		}
	}

	return key.String()
}

// withConditions returns a copy of the selection set with conditions (@skip / @include) added to each field.
// For inline fragments, they are added to the selections inside. Fragment spreads are returned as is (a fragment's
// type is shared with other selections, so adding conditions would not change the type).
func withConditions(selectionSet graphql.SelectionSet, conditions graphql.DirectiveList) graphql.SelectionSet {
	conditioned := make(graphql.SelectionSet, 0, len(selectionSet))
	for _, selection := range selectionSet {
		switch sel := selection.(type) {
		case *graphql.Field:
			field := *sel
			field.Directives = slices.Concat(sel.Directives, conditions)
			conditioned = append(conditioned, &field)
		case *graphql.InlineFragment:
			fragment := *sel
			fragment.SelectionSet = withConditions(sel.SelectionSet, conditions)
			conditioned = append(conditioned, &fragment)
		default:
			conditioned = append(conditioned, selection)
		}
	}

	return conditioned
}

// withoutConditionalDirectives returns a copy of the directives without @skip / @include.
func withoutConditionalDirectives(directives graphql.DirectiveList) graphql.DirectiveList {
	kept := make(graphql.DirectiveList, 0, len(directives))
	for _, directive := range directives {
		if directive.Name != skipDirectiveName && directive.Name != includeDirectiveName {
			kept = append(kept, directive)
		}
	}

	return kept
}

// mergeInlineFragment returns a copy merging two inline fragments on the same type into one.
func mergeInlineFragment(first, later *graphql.InlineFragment) *graphql.InlineFragment {
	merged := *first
	merged.SelectionSet = slices.Concat(first.SelectionSet, later.SelectionSet)

	return &merged
}

// inlineFragmentOnEnclosingType returns a copy of an inline fragment without a type condition, with the enclosing
// type as its condition. Fragments with a type condition are returned as is. Without a type condition, a field and
// a type with empty names would be created, producing code that does not compile.
func inlineFragmentOnEnclosingType(sel *graphql.InlineFragment) *graphql.InlineFragment {
	if sel.TypeCondition != "" || sel.ObjectDefinition == nil {
		return sel
	}

	resolved := *sel
	resolved.TypeCondition = sel.ObjectDefinition.Name

	return &resolved
}

func (g *GoTypeGenerator) newField(parentTypeName string, selection graphql.Selection) *Field {
	switch sel := selection.(type) {
	case *graphql.Field:
		// When @goFragment(type:) binds a field selection to an existing Go type, use the bound type as is without
		// recursing into the selection set.
		var typeKind TypeKind
		var t gotypes.Type
		if baseType, _, ok := g.boundGoType(sel.Directives); ok {
			typeKind, t = Scalar, g.newObjectGoType(baseType, sel.Definition.Type)
		} else if fieldType, ok := g.goFieldType(sel); ok {
			// A leaf field whose schema definition has @goField(type:) uses that Go type, as gqlgen's models do.
			typeKind, t = Scalar, fieldType
		} else {
			typeKind, t = g.newTypeKindAndGoType(parentTypeName, sel)
		}
		// A field with @skip / @include may be conditionally missing from the response, so make it a pointer even
		// for a non-null type, so that "missing = nil" can be expressed.
		// __typename is excluded, because querygen switches on it as a string and a pointer would not compile.
		// When conditional selections are merged, the __typename gqlparser injected into them also gets the
		// conditions (mergeFields). When it is missing it becomes an empty string and matches no branch.
		if hasConditionalDirective(sel.Directives) && sel.Name != typenameFieldName {
			t = pointerize(t)
		}
		return &Field{Name: sel.Alias, Type: t, TypeKind: typeKind, PossibleTypes: nil}
	case *graphql.FragmentSpread:
		// When @goFragment(type:) or autobind binds the fragment to an existing Go type, use the bound type as is
		// without generating a type. The field name is the bound type's name.
		if baseType, name, ok := g.fragmentBinding(sel.Definition); ok {
			return &Field{Name: name, Type: baseType, TypeKind: FragmentSpread, PossibleTypes: nil}
		}
		// Response types are always exported, so that users can name the fragment type (productFragment →
		// ProductFragment). Only the first letter is upper-cased, as for the parent name in fieldTypeName, so the
		// nested types (ProductFragment_Owner) start with this name. The field gets the same name, so that it is
		// sorted among the other fields by its Go name.
		typeName := firstUpper(sel.Name)
		namedType, ok := g.fragmentTypes[sel.Name]
		if !ok {
			fields := g.newFields(typeName, sel.Definition.SelectionSet)
			g.claimTypeName(typeName, typeNameOrigin{kind: originFragment, name: sel.Name})
			namedType = g.newResponseTypeSorted(typeName, fields)
			g.fragmentTypes[sel.Name] = namedType
		}
		return &Field{Name: typeName, Type: namedType, TypeKind: FragmentSpread, PossibleTypes: nil}
	case *graphql.InlineFragment:
		// Inline fragment branches are also generated as named types. With anonymous structs, Go's type identity
		// rules would force users building values to write literals matching even the json tags, making tests and
		// conversion code impractical. The type name is <parent type name>_<type condition> (e.g.
		// UserOperation_User_User).
		typeName := fieldTypeName(parentTypeName, sel.TypeCondition)
		fields := g.newFields(typeName, sel.SelectionSet)
		g.claimTypeName(typeName, typeNameOrigin{kind: originInlineFragment, name: sel.TypeCondition, parent: parentTypeName})
		namedType := g.newResponseTypeSorted(typeName, fields)
		// A branch is filled when the response's __typename is a concrete type satisfying the type condition. A type
		// condition on an interface / union does not match __typename by name, so the satisfying concrete types are
		// passed to querygen.
		return &Field{
			Name:          sel.TypeCondition,
			Type:          gotypes.NewPointer(namedType),
			TypeKind:      InlineFragment,
			PossibleTypes: g.possibleTypeNames(sel.TypeCondition, sel.ObjectDefinition),
		}
	}
	// Precondition: selection is one of *Field, *FragmentSpread, or *InlineFragment.
	panic("unexpected selection type")
}

// possibleTypeNames returns, sorted by name, the names of the concrete types satisfying the type condition (the
// Object types that can be the response's __typename). For an Object type it is the type itself, for an interface
// the Object types implementing it, and for a union its members. Interfaces implementing the interface never
// become __typename, so they are excluded. It returns nil for a type not in the schema.
//
// enclosing is the type at the position where the inline fragment is written (nil means no narrowing). Concrete
// types that cannot be the value at that position are excluded. For example, `... on Node` inside a field returning
// File can never be a type that implements Node but not File.
func (g *GoTypeGenerator) possibleTypeNames(typeCondition string, enclosing *graphql.Definition) []string {
	if _, ok := g.schema.Types[typeCondition]; !ok {
		return nil
	}

	enclosingName := ""
	if enclosing != nil {
		enclosingName = enclosing.Name
	}

	key := possibleTypesKey{typeCondition: typeCondition, enclosingName: enclosingName}
	if cached, ok := g.possibleTypes[key]; ok {
		return cached
	}

	conditionTypes := g.concreteObjectTypeNames(g.schema.Types[typeCondition])
	if enclosing == nil || enclosing.Name == typeCondition {
		g.possibleTypes[key] = conditionTypes
		return conditionTypes
	}

	enclosingTypes := g.concreteObjectTypeNames(enclosing)
	narrowed := intersectSortedStrings(conditionTypes, enclosingTypes)
	g.possibleTypes[key] = narrowed

	return narrowed
}

// concreteObjectTypeNames returns the sorted Object type names of def, memoized by definition name.
func (g *GoTypeGenerator) concreteObjectTypeNames(def *graphql.Definition) []string {
	if def.Kind == graphql.Object {
		if cached, ok := g.objectTypes[def.Name]; ok {
			return cached
		}
		single := []string{def.Name}
		g.objectTypes[def.Name] = single
		return single
	}

	if cached, ok := g.objectTypes[def.Name]; ok {
		return cached
	}

	possibleTypes := g.schema.GetPossibleTypes(def)
	typeNames := make([]string, 0, len(possibleTypes))
	for _, possibleType := range possibleTypes {
		if possibleType.Kind == graphql.Object {
			typeNames = append(typeNames, possibleType.Name)
		}
	}
	slices.Sort(typeNames)
	g.objectTypes[def.Name] = typeNames

	return typeNames
}

// intersectSortedStrings returns the sorted intersection of two sorted slices a and b (always non-nil).
// When one slice is tiny (such as a single Object type condition inside a 3,000-member Node interface), binary
// search avoids scanning the large slice.
func intersectSortedStrings(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return []string{}
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(a) == 1 {
		if _, ok := slices.BinarySearch(b, a[0]); ok {
			return a
		}
		return []string{}
	}

	out := make([]string, 0, len(a))
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch strings.Compare(a[i], b[j]) {
		case -1:
			i++
		case 1:
			j++
		default:
			out = append(out, a[i])
			i++
			j++
		}
	}

	return out
}

const (
	skipDirectiveName    = "skip"
	includeDirectiveName = "include"
)

// hasConditionalDirective reports whether @skip / @include is present. These can make a field conditionally
// missing from the response.
func hasConditionalDirective(directives graphql.DirectiveList) bool {
	return directives.ForName(skipDirectiveName) != nil || directives.ForName(includeDirectiveName) != nil
}

// pointerize wraps the type in a pointer unless it already is one (a pointer is returned as is).
func pointerize(t gotypes.Type) gotypes.Type {
	if _, ok := t.(*gotypes.Pointer); ok {
		return t
	}
	return gotypes.NewPointer(t)
}

func (g *GoTypeGenerator) newTypeKindAndGoType(parentTypeName string, sel *graphql.Field) (TypeKind, gotypes.Type) {
	if len(sel.SelectionSet) == 0 {
		fieldType := sel.Definition.Type
		if sel.Name == typenameFieldName {
			fieldType = &graphql.Type{NamedType: fieldType.NamedType, NonNull: true}
		}
		t := scalarGoTypeCached(g.binder, g.models, g.modelTypes, fieldType, g.setErr)
		return Scalar, t
	}

	typeName := fieldTypeName(parentTypeName, sel.Alias)
	fields := g.newFields(typeName, sel.SelectionSet)
	if len(fields) == 0 {
		fieldType := sel.Definition.Type
		if sel.Name == typenameFieldName {
			fieldType = &graphql.Type{NamedType: fieldType.NamedType, NonNull: true}
		}
		t := scalarGoTypeCached(g.binder, g.models, g.modelTypes, fieldType, g.setErr)
		return Scalar, t
	}

	// Create base type (always non-null) then wrap with list structure
	g.claimTypeName(typeName, typeNameOrigin{kind: originField, name: sel.Alias, parent: parentTypeName})
	baseType := g.newResponseTypeSorted(typeName, fields)
	t := g.newObjectGoType(baseType, sel.Definition.Type)
	return Object, t
}

// scalarGoTypeCached converts a scalar-like GraphQL type (a leaf scalar/enum in a response, or an Input type of a
// variable) into a Go type, preserving the list structure. Lists become slices of the element type, and nullable
// lists are wrapped in a pointer. The innermost named type is resolved from the model map (memoized via cache), and
// the first resolution error is passed to setErr.
func scalarGoTypeCached(binder *typebind.Binder, models map[string]string, cache *modelTypeCache, t *graphql.Type, setErr func(error)) gotypes.Type {
	// Base case: named type (e.g., String, Int, Status)
	if t.NamedType != "" {
		goType, err := cache.resolve(binder, models, t.NamedType, t.NonNull)
		setErr(err)
		return goType
	}

	// List type case
	if t.Elem != nil {
		sliceType := gotypes.NewSlice(scalarGoTypeCached(binder, models, cache, t.Elem, setErr))
		if !t.NonNull {
			return gotypes.NewPointer(sliceType)
		}
		return sliceType
	}

	// Precondition: t has either a NamedType or a list (Elem).
	panic(fmt.Sprintf("unexpected GraphQL type structure: %+v", t))
}

// newObjectGoType wraps object base type with GraphQL type structure (elements are always pointers)
func (g *GoTypeGenerator) newObjectGoType(baseType gotypes.Type, gqlType *graphql.Type) gotypes.Type {
	// Base case: named type
	if gqlType.NamedType != "" {
		if !gqlType.NonNull {
			return gotypes.NewPointer(baseType)
		}
		return baseType
	}

	// List type case: object elements are always a single pointer. The element
	// pointer must be added once, at the innermost level, not once per list
	// level (else [[Cell!]!] would become [][]**Cell instead of [][]*Cell).
	if gqlType.Elem != nil {
		var elemType gotypes.Type
		if gqlType.Elem.NamedType != "" {
			elemType = gotypes.NewPointer(baseType)
		} else {
			elemType = g.newObjectGoType(baseType, gqlType.Elem)
		}
		sliceType := gotypes.NewSlice(elemType)
		if !gqlType.NonNull {
			return gotypes.NewPointer(sliceType)
		}
		return sliceType
	}

	// Precondition: gqlType has either a NamedType or a list (Elem).
	panic(fmt.Sprintf("unexpected GraphQL type structure: %+v", gqlType))
}

// newResponseTypeSorted records a type named typeName with sorted, deduplicated fields sortedFields as a type to generate.
// It returns the go/types type used to refer to this type from fields of other types. It is used only for how the
// reference is written (package qualification, pointers, slices), so its underlying type is an empty struct.
// The fields are held by ResponseType.
func (g *GoTypeGenerator) newResponseTypeSorted(typeName string, sortedFields Fields) gotypes.Type {
	g.types[typeName] = &ResponseType{Name: typeName, Fields: sortedFields}

	return gotypes.NewNamed(gotypes.NewTypeName(0, g.queryPkg, typeName, nil), emptyStructType, nil)
}

// claimTypeName records the generated type name typeName as used by origin (the selection that generates the type).
// If a different origin already uses the same name, the first collision is kept in typeNameErr. Allowing collisions
// would either declare a type with the same name twice, producing code that does not compile (types of an operation
// and a fragment), or let the later type overwrite the earlier one so that the earlier selection's fields are dropped
// from the generated type (types with the same key in g.types).
// The same origin using the same name, as when the same fragment is spread multiple times, is not a collision.
func (g *GoTypeGenerator) claimTypeName(typeName string, origin typeNameOrigin) {
	existing, ok := g.typeNameOrigins[typeName]
	if !ok {
		g.typeNameOrigins[typeName] = origin
		return
	}

	if existing != origin && g.typeNameErr == nil {
		g.typeNameErr = fmt.Errorf("%s and %s generate the same Go type name %q: rename one of them in the query", existing, origin, typeName)
	}
}

// resolveModelType resolves the Go type bound to a GraphQL type name from the binding table models (in the form
// "import/path.TypeName"). Nullable types are wrapped in a pointer. Type resolution in codegen is centralized here.
func resolveModelType(binder *typebind.Binder, models map[string]string, typeName string, nonNull bool) (gotypes.Type, error) {
	binding := models[typeName]
	if binding == "" {
		// Reached in UC1 (generate.model.file not set) when an enum / input is bound by neither
		// bind.type.packages nor @goModel. Fail with an error showing the cause and the fix, not a panic.
		err := fmt.Errorf("no Go model is bound for GraphQL type %q: generate it by setting generate.model.file, or bind it via bind.type.packages / @goModel", typeName)
		// If a bound package could not be loaded, none of its types get bound and they arrive here.
		// Attach the load errors so this can be told apart from a configuration mistake where the bound package lacks the type.
		if loadErr := binder.LoadErrors(); loadErr != nil {
			err = fmt.Errorf("%w (%w)", err, loadErr)
		}

		return gotypes.Typ[gotypes.Invalid], err
	}

	goType, err := binder.FindTypeFromName(binding)
	if err != nil {
		return gotypes.Typ[gotypes.Invalid], fmt.Errorf("resolve Go model for GraphQL type %q: %w", typeName, err)
	}
	if !nonNull {
		goType = gotypes.NewPointer(goType)
	}

	return goType, nil
}

// boundGoType returns the bound Go type and its unqualified name if there is a @goFragment(type:) directive.
// It is used to bind fragments and field selections to existing Go types.
//
// Return values:
//   - gotypes.Type: the bound Go type (the element type; wrapping in list/NonNull is done by the caller)
//   - string: the unqualified name of the bound type (used as the field name)
//   - bool: true if @goFragment is present
func (g *GoTypeGenerator) boundGoType(directives graphql.DirectiveList) (gotypes.Type, string, bool) {
	directive := directives.ForName(goFragmentDirectiveName)
	if directive == nil {
		return nil, "", false
	}

	arg := directive.Arguments.ForName(goFragmentArgType)
	if arg == nil {
		return nil, "", false
	}

	value, err := arg.Value.Value(nil)
	if err != nil {
		g.setErr(fmt.Errorf("@goFragment: %w", err))
		return nil, "", false
	}

	typeName, ok := value.(string)
	if !ok {
		g.setErr(errors.New("@goFragment: type argument must be a string"))
		return nil, "", false
	}

	goType, err := g.binder.FindTypeFromName(typeName)
	if err != nil {
		g.setErr(fmt.Errorf("@goFragment: failed to resolve %q: %w", typeName, err))
		return nil, "", false
	}

	return goType, goTypeName(goType), true
}

// autobindFragment is the query counterpart of gqlgen's autobind. If a package listed in bind.fragment.packages
// has a type with the same name as the fragment, it returns that Go type and its unqualified name.
// Unlike @goFragment(type:), it binds a fragment to an existing Go type through the YAML configuration alone,
// without writing anything in the query. The return values are the same as boundGoType (bound Go type, field name,
// whether it was found).
func (g *GoTypeGenerator) autobindFragment(fragmentName string) (gotypes.Type, string, bool) {
	for _, pkgPath := range g.cfg.FragmentAutobind {
		goType, err := g.binder.FindType(pkgPath, fragmentName)
		if err != nil {
			if errors.Is(err, typebind.ErrTypeNotFound) {
				continue
			}
			g.setErr(fmt.Errorf("autobind: failed to load package %q: %w", pkgPath, err))
			return nil, "", false
		}

		return goType, goTypeName(goType), true
	}

	return nil, "", false
}

// fragmentBinding returns the existing Go type a fragment spread is bound to.
// An explicit @goFragment(type:) directive takes precedence; otherwise it tries a name match via autobind. If
// neither applies, it returns ok=false and the caller generates the type.
func (g *GoTypeGenerator) fragmentBinding(def *graphql.FragmentDefinition) (gotypes.Type, string, bool) {
	if cached, ok := g.fragmentBindings[def.Name]; ok {
		return cached.typ, cached.name, cached.ok
	}

	if baseType, name, ok := g.boundGoType(def.Directives); ok {
		g.fragmentBindings[def.Name] = fragmentBindResult{typ: baseType, name: name, ok: true}
		return baseType, name, true
	}

	baseType, name, ok := g.autobindFragment(def.Name)
	g.fragmentBindings[def.Name] = fragmentBindResult{typ: baseType, name: name, ok: ok}

	return baseType, name, ok
}

// fieldTypeName builds the generated subtype name. Query response types are
// always exported, so the parent name is upper-cased.
func fieldTypeName(parentTypeName, fieldName string) string {
	return firstUpper(parentTypeName) + "_" + gosrc.ToGo(fieldName)
}

func firstUpper(s string) string {
	if len(s) == 0 {
		return s
	}
	if b := s[0]; b < 0x80 {
		if b >= 'A' && b <= 'Z' {
			return s
		}
		if b >= 'a' && b <= 'z' {
			buf := make([]byte, len(s))
			buf[0] = b - ('a' - 'A')
			copy(buf[1:], s[1:])
			return string(buf)
		}
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

//////////////////////////////////////////////////////////////////////////////////////////////////
// Field

type TypeKind string

const (
	Scalar         TypeKind = "Scalar"
	Object         TypeKind = "Object"
	FragmentSpread TypeKind = "FragmentSpread"
	InlineFragment TypeKind = "InlineFragment"
)

// typenameFieldName is the GraphQL meta-field that discriminates interfaces / unions. gqlparser binds the injected
// __typename as a nullable String, but __typename is always present and non-null, so it is generated as string.
const typenameFieldName = "__typename"

// Field represents one field of a response type. It corresponds to one selection in a selection set.
type Field struct {
	// Name is the selection's name: for a field, its alias (or the field name if there is no alias); for a fragment
	// spread, the fragment name (or the type name when bound to an existing Go type); for an inline fragment, the
	// type name of its type condition.
	Name string
	// Type is the Go type of the field.
	Type gotypes.Type
	// TypeKind is the kind of selection.
	TypeKind TypeKind
	// PossibleTypes are the names of the concrete types satisfying the inline fragment's type condition (the Object
	// types that can be the response's __typename), sorted by name. nil unless this is an inline fragment.
	PossibleTypes []string
}

// GoName returns the Go field name.
//
// Fragments are also named fields, not embedded. Embedding would make same-named fields of multiple fragments
// ambiguous under Go's field promotion (ambiguous selector), and users could not read t.Field. Access is always
// t.<FragmentName>.Field.
func (r *Field) GoName() string {
	return gosrc.ToGo(r.Name)
}

// IsFragment reports whether this is a fragment spread or an inline fragment. Fragment fields have no
// corresponding member in the response JSON and are decoded from the same JSON object as the parent.
func (r *Field) IsFragment() bool {
	return r.TypeKind == FragmentSpread || r.TypeKind == InlineFragment
}

type Fields []*Field

func (fs Fields) dedupAndSort() Fields {
	// Different selection names can collide on the Go field name, so keep one per Go name
	// (a Go struct cannot have two fields with the same name; checkGoNameCollision reports collisions as errors).
	fieldMapByName := make(map[string]*Field, len(fs))
	for _, field := range fs {
		fieldMapByName[field.GoName()] = field
	}
	return slices.SortedFunc(maps.Values(fieldMapByName), func(a *Field, b *Field) int {
		return strings.Compare(a.Name, b.Name)
	})
}

func (fs Fields) hasDuplicateGoName() bool {
	const smallFieldsLimit = 16
	if len(fs) <= smallFieldsLimit {
		for i, f := range fs {
			name := f.GoName()
			for _, prev := range fs[:i] {
				if prev.GoName() == name {
					return true
				}
			}
		}
		return false
	}

	seen := make(map[string]struct{}, len(fs))
	for _, f := range fs {
		name := f.GoName()
		if _, ok := seen[name]; ok {
			return true
		}
		seen[name] = struct{}{}
	}

	return false
}

// checkGoNameCollision detects collisions where different selections convert to the same Go field name
// (e.g. foo_bar and fooBar both become FooBar). Selections of different kinds (field, inline fragment, fragment
// spread) are treated as different selections even with the same name (e.g. a field aliased Item and
// `... on Item` both become Item). uniqueByName keeps only one per Go name, so allowing collisions would drop
// selections from the generated type. A collision can only be resolved in the query, by adding an alias or renaming
// a fragment, so it is reported as an error.
func (fs Fields) checkGoNameCollision(parentTypeName string) error {
	if !fs.hasDuplicateGoName() {
		return nil
	}

	selectionsByGoName := make(map[string][]string, len(fs))
	for _, field := range fs {
		goName := field.GoName()
		selection := field.selectionLabel()
		if !slices.Contains(selectionsByGoName[goName], selection) {
			selectionsByGoName[goName] = append(selectionsByGoName[goName], selection)
		}
	}

	for _, goName := range slices.Sorted(maps.Keys(selectionsByGoName)) {
		selections := selectionsByGoName[goName]
		if len(selections) < 2 {
			continue
		}
		slices.Sort(selections)
		return fmt.Errorf("%s in %s map to the same Go field name %q: add an alias to a field or rename a fragment in the query", strings.Join(selections, " and "), parentTypeName, goName)
	}

	return nil
}

// selectionLabel returns the string identifying the selection in error messages (e.g. field foo_bar, inline fragment on Item).
func (r *Field) selectionLabel() string {
	switch r.TypeKind {
	case FragmentSpread:
		return "fragment spread " + r.Name
	case InlineFragment:
		return "inline fragment on " + r.Name
	default:
		return "field " + r.Name
	}
}

// goFragmentDirectiveName / goFragmentArgType are the names in @goFragment(type:).
const (
	goFragmentDirectiveName = "goFragment"
	goFragmentArgType       = "type"
)

// goFieldDirectiveName / goFieldArgType are the names in the schema's @goField(type:).
const (
	goFieldDirectiveName = "goField"
	goFieldArgType       = "type"
)

// goFieldType returns the Go type given by @goField(type:) on the schema definition of a leaf field (a scalar or
// enum field without a selection set).
//
// The type string is used as the whole Go type of the field, with the same rules as gqlgen's modelgen: a leading
// "*" makes a pointer, a leading "[]" makes a slice, a name without "." is a predeclared type (e.g. "string"), and
// "import/path.TypeName" is a type in that package. The nullability and list structure of the GraphQL type are not
// added, so write them in the type string (e.g. "*example.com/domain.UserID" for a nullable field).
//
// Return values:
//   - gotypes.Type: the Go type of the field
//   - bool: true if the field is a leaf with @goField(type:) and the type was resolved. When the type cannot be
//     resolved, the error is passed to setErr and false is returned
func (g *GoTypeGenerator) goFieldType(sel *graphql.Field) (gotypes.Type, bool) {
	if len(sel.SelectionSet) != 0 || sel.Definition == nil {
		return nil, false
	}

	directive := sel.Definition.Directives.ForName(goFieldDirectiveName)
	if directive == nil {
		return nil, false
	}

	arg := directive.Arguments.ForName(goFieldArgType)
	if arg == nil {
		return nil, false
	}

	value, err := arg.Value.Value(nil)
	if err != nil {
		g.setErr(fmt.Errorf("@goField on %s: %w", sel.Name, err))
		return nil, false
	}

	typeString, ok := value.(string)
	if !ok || typeString == "" {
		g.setErr(fmt.Errorf("@goField on %s: type argument must be a non-empty string", sel.Name))
		return nil, false
	}

	goType, err := g.goTypeFromString(typeString)
	if err != nil {
		g.setErr(fmt.Errorf("@goField on %s: failed to resolve %q: %w", sel.Name, typeString, err))
		return nil, false
	}

	return goType, true
}

// goTypeFromString resolves a Go type string in the form gqlgen's @goField(type:) accepts ("*T", "[]T",
// a predeclared type name, or "import/path.TypeName").
func (g *GoTypeGenerator) goTypeFromString(typeString string) (gotypes.Type, error) {
	switch {
	case strings.HasPrefix(typeString, "*"):
		elem, err := g.goTypeFromString(typeString[1:])
		if err != nil {
			return nil, err
		}
		return gotypes.NewPointer(elem), nil
	case strings.HasPrefix(typeString, "[]"):
		elem, err := g.goTypeFromString(typeString[2:])
		if err != nil {
			return nil, err
		}
		return gotypes.NewSlice(elem), nil
	case !strings.Contains(typeString, "."):
		obj := gotypes.Universe.Lookup(typeString)
		if obj == nil {
			// map[string]any and interface{} are not predeclared names; the binder resolves them.
			goType, err := g.binder.FindType("", typeString)
			if err != nil {
				return nil, fmt.Errorf("find type %q: %w", typeString, err)
			}
			return goType, nil
		}
		if _, ok := obj.(*gotypes.TypeName); !ok {
			return nil, fmt.Errorf("%q is not a Go type", typeString)
		}
		return obj.Type(), nil
	default:
		goType, err := g.binder.FindTypeFromName(typeString)
		if err != nil {
			return nil, fmt.Errorf("find type %q: %w", typeString, err)
		}
		return goType, nil
	}
}

// goTypeName returns the unqualified name of the bound Go type (used as the field name).
func goTypeName(t gotypes.Type) string {
	if named, ok := t.(*gotypes.Named); ok {
		return named.Obj().Name()
	}
	if pointer, ok := t.(*gotypes.Pointer); ok {
		return goTypeName(pointer.Elem())
	}
	return ""
}
