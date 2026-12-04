package introspection

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"testing"

	"pgregory.net/rapid"
)

// propertyTypeNames are the candidate type names of the generated responses. The type list has most of these
// names, so most type references point to types in the list.
var propertyTypeNames = []string{"Query", "Mutation", "User", "Node", "Role", "UserFilter", "String", "ID", "Boolean", "Int"}

var propertyNamedKinds = []TypeKind{TypeKindScalar, TypeKindObject, TypeKindInterface, TypeKindUnion, TypeKindEnum, TypeKindInputObject}

var propertyAllKinds = []TypeKind{TypeKindScalar, TypeKindObject, TypeKindInterface, TypeKindUnion, TypeKindEnum, TypeKindInputObject, TypeKindList, TypeKindNonNull, "UNKNOWN", ""}

// rareDraw draws whether to mix in an out-of-spec value (a null element, a type without a name, an unknown
// kind, and so on). rapid prefers to draw the edge value (0) and also shrinks toward 0, so a value in the
// middle means "mix in". This way, shrunk counterexamples lean toward in-spec values.
func rareDraw(t *rapid.T, label string) bool {
	return rapid.IntRange(0, 999).Draw(t, label+"Rare") == 531
}

func propertyTypeName(t *rapid.T, label string) *string {
	if rareDraw(t, label+"Nil") {
		return nil
	}
	name := rapid.SampledFrom(propertyTypeNames).Draw(t, label)
	if rareDraw(t, label+"Odd") {
		name = rapid.SampledFrom([]string{"", "Missing", "__Type"}).Draw(t, label+"OddName")
	}

	return &name
}

func propertyKind(t *rapid.T, label string, wrappers bool) TypeKind {
	if rareDraw(t, label) {
		return rapid.SampledFrom(propertyAllKinds).Draw(t, label+"Any")
	}
	if wrappers {
		return rapid.SampledFrom(append([]TypeKind{TypeKindList, TypeKindNonNull}, propertyNamedKinds...)).Draw(t, label)
	}

	return rapid.SampledFrom(propertyNamedKinds).Draw(t, label)
}

// propertyTypeRef builds a type reference with nested LIST and NON_NULL. The nesting can exceed the ofType
// depth (7) of the introspection query.
func propertyTypeRef(t *rapid.T, label string, depth int) TypeRef {
	ref := TypeRef{Kind: propertyKind(t, label+"Kind", depth < 9)}
	if ref.Kind == TypeKindList || ref.Kind == TypeKindNonNull || rareDraw(t, label+"OddOf") {
		if depth < 9 && !rareDraw(t, label+"NoOf") {
			ofType := propertyTypeRef(t, label+"Of", depth+1)
			ref.OfType = &ofType
		}
		if rareDraw(t, label+"WrapperName") {
			ref.Name = propertyTypeName(t, label+"Name")
		}

		return ref
	}
	ref.Name = propertyTypeName(t, label+"Name")

	return ref
}

func propertyNamedTypeRefs(t *rapid.T, label string) []*TypeRef {
	var refs []*TypeRef
	for i := range rapid.IntRange(0, 2).Draw(t, label) {
		l := fmt.Sprintf("%s%d", label, i)
		if rareDraw(t, l+"Nil") {
			refs = append(refs, nil)
			continue
		}
		refs = append(refs, &TypeRef{Kind: propertyKind(t, l+"Kind", false), Name: propertyTypeName(t, l+"Name")})
	}

	return refs
}

func propertyInputValues(t *rapid.T, label string) []*InputValue {
	var values []*InputValue
	for i := range rapid.IntRange(0, 2).Draw(t, label) {
		l := fmt.Sprintf("%s%d", label, i)
		if rareDraw(t, l+"Nil") {
			values = append(values, nil)
			continue
		}
		value := &InputValue{
			Name: rapid.SampledFrom([]string{"id", "filter", "first"}).Draw(t, l+"Name"),
			Type: propertyTypeRef(t, l+"Type", 0),
		}
		if rapid.Bool().Draw(t, l+"HasDefault") {
			// Both values that can and cannot be read as GraphQL literals
			defaultValue := rapid.SampledFrom([]string{`"text"`, `1`, `[A, B]`, `{min: 1}`, `ACTIVE`, `null`, `{`, `"unterminated`, ``, `[1, {a: [2]}]`, `$var`, `"\u0000"`, `"a\"b"`}).Draw(t, l+"Default")
			value.DefaultValue = &defaultValue
		}
		if rapid.Bool().Draw(t, l+"Deprecated") {
			value.IsDeprecated = true
			if rapid.Bool().Draw(t, l+"HasReason") {
				reason := "old"
				value.DeprecationReason = &reason
			}
		}
		values = append(values, value)
	}

	return values
}

func propertyFullType(t *rapid.T, label, name string) *FullType {
	if rareDraw(t, label+"Nil") {
		return nil
	}
	typ := &FullType{Kind: propertyKind(t, label+"Kind", false), Name: &name}
	if rareDraw(t, label+"NoName") {
		typ.Name = nil
	}
	for i := range rapid.IntRange(0, 3).Draw(t, label+"Fields") {
		l := fmt.Sprintf("%sField%d", label, i)
		if rareDraw(t, l+"Nil") {
			typ.Fields = append(typ.Fields, nil)
			continue
		}
		typ.Fields = append(typ.Fields, &FieldValue{
			Name:         rapid.SampledFrom([]string{"id", "user", "name"}).Draw(t, l+"Name"),
			Type:         propertyTypeRef(t, l+"Type", 0),
			Args:         propertyInputValues(t, l+"Args"),
			IsDeprecated: rapid.Bool().Draw(t, l+"Deprecated"),
		})
	}
	typ.InputFields = propertyInputValues(t, label+"InputFields")
	typ.Interfaces = propertyNamedTypeRefs(t, label+"Interfaces")
	typ.PossibleTypes = propertyNamedTypeRefs(t, label+"PossibleTypes")
	for i := range rapid.IntRange(0, 2).Draw(t, label+"EnumValues") {
		l := fmt.Sprintf("%sEnumValue%d", label, i)
		if rareDraw(t, l+"Nil") {
			typ.EnumValues = append(typ.EnumValues, nil)
			continue
		}
		typ.EnumValues = append(typ.EnumValues, &EnumValue{Name: rapid.SampledFrom([]string{"ACTIVE", "", "true", "null"}).Draw(t, l+"Name")})
	}

	return typ
}

// propertyIntrospectionQuery builds an introspection response. Most follow the spec, and rarely they contain
// out-of-spec values.
func propertyIntrospectionQuery(t *rapid.T) Query {
	var query Query
	query.Schema.QueryType.Name = propertyTypeName(t, "queryType")
	if rapid.Bool().Draw(t, "hasMutationType") {
		query.Schema.MutationType = &struct {
			Name *string `json:"name"`
		}{Name: propertyTypeName(t, "mutationType")}
	}
	if rapid.Bool().Draw(t, "hasSubscriptionType") {
		query.Schema.SubscriptionType = &struct {
			Name *string `json:"name"`
		}{Name: propertyTypeName(t, "subscriptionType")}
	}
	for i, name := range propertyTypeNames {
		if rareDraw(t, fmt.Sprintf("skipType%d", i)) {
			continue
		}
		query.Schema.Types = append(query.Schema.Types, propertyFullType(t, fmt.Sprintf("type%d", i), name))
	}
	for i := range rapid.IntRange(0, 2).Draw(t, "directives") {
		l := fmt.Sprintf("directive%d", i)
		if rareDraw(t, l+"Nil") {
			query.Schema.Directives = append(query.Schema.Directives, nil)
			continue
		}
		query.Schema.Directives = append(query.Schema.Directives, &DirectiveType{
			Name:      rapid.SampledFrom([]string{"auth", "", "skip"}).Draw(t, l+"Name"),
			Locations: rapid.SliceOfN(rapid.SampledFrom([]string{"FIELD", "OBJECT", "FIELD_DEFINITION", "UNKNOWN", ""}), 0, 2).Draw(t, l+"Locations"),
			Args:      propertyInputValues(t, l+"Args"),
		})
	}

	return query
}

// TestValidateIntrospection_Property checks the Postcondition of validateIntrospection, "when it returns nil,
// the parser can build this response without panicking". Responses rejected by validation never reach the
// building step, so they are skipped. The building step returning errInvalidIntrospection is also treated as a
// gap in the validation.
func TestValidateIntrospection_Property(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		query := propertyIntrospectionQuery(t)
		if err := validateIntrospection(query); err != nil {
			t.Skip("a response rejected by validateIntrospection")
		}

		defer func() {
			if r := recover(); r != nil {
				data, _ := json.Marshal(query)
				t.Fatalf("panicked on a response that passed validateIntrospection: %v\nresponse: %s", r, data)
			}
		}()

		_, err := SchemaFromIntrospection("http://example.com/graphql", query)
		if errors.Is(err, errInvalidIntrospection) {
			t.Fatalf("building reported a response that passed validateIntrospection as invalid: %v", err)
		}
	})
}
