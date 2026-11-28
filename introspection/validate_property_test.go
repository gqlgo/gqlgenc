package introspection

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"testing"

	"pgregory.net/rapid"
)

// propertyTypeNames は、生成する応答の型の名前の候補。型の一覧はこの名前のほとんどを持つため、
// 型の参照の多くは一覧にある型を指す。
var propertyTypeNames = []string{"Query", "Mutation", "User", "Node", "Role", "UserFilter", "String", "ID", "Boolean", "Int"}

var propertyNamedKinds = []TypeKind{TypeKindScalar, TypeKindObject, TypeKindInterface, TypeKindUnion, TypeKindEnum, TypeKindInputObject}

var propertyAllKinds = []TypeKind{TypeKindScalar, TypeKindObject, TypeKindInterface, TypeKindUnion, TypeKindEnum, TypeKindInputObject, TypeKindList, TypeKindNonNull, "UNKNOWN", ""}

// rareDraw は、仕様から外れた値 (null の要素・名前の無い型・未知の kind など) を混ぜるかを引く。
// rapid は端の値 (0) を優先して引き、縮めるときも 0 へ寄せるため、中ほどの値を「混ぜる」にする。
// こうすると、縮めた反例は仕様に沿った値に寄る。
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

// propertyTypeRef は、LIST・NON_NULL を入れ子にした型の参照を作る。入れ子は introspection クエリの
// ofType の深さ (7) を超えることがある。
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
			// GraphQL のリテラルとして読める値と、読めない値の両方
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

// propertyIntrospectionQuery は、introspection の応答を作る。多くは仕様に沿った応答で、まれに
// 仕様から外れた値を含む。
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

// TestValidateIntrospection_Property は、validateIntrospection の事後条件「nil を返したとき、parser は
// この応答を panic せずに組み立てられる」を確かめる。検証が拒んだ応答は組み立てに届かないため、試行から
// 外す。組み立てが errInvalidIntrospection を返すことも、検証の漏れとして扱う。
func TestValidateIntrospection_Property(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		query := propertyIntrospectionQuery(t)
		if err := validateIntrospection(query); err != nil {
			t.Skip("validateIntrospection が拒む応答")
		}

		defer func() {
			if r := recover(); r != nil {
				data, _ := json.Marshal(query)
				t.Fatalf("validateIntrospection を通った応答で panic した: %v\n応答: %s", r, data)
			}
		}()

		_, err := SchemaFromIntrospection("http://example.com/graphql", query)
		if errors.Is(err, errInvalidIntrospection) {
			t.Fatalf("validateIntrospection を通った応答を、組み立てが invalid とした: %v", err)
		}
	})
}
