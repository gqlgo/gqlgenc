package introspection

import (
	"errors"
	"fmt"
)

// errInvalidIntrospection means the introspection response deviates from the GraphQL specification and a schema
// cannot be built from it.
var errInvalidIntrospection = errors.New("invalid introspection response")

// validateIntrospection rejects, before the schema is built, responses from which building cannot proceed.
// It checks for null elements in the type list, types without names, kinds that are not named type kinds,
// queryType / mutationType / subscriptionType and type references pointing to types not in the type list, null
// fields and arguments, and so on. Building from such a response as is would panic on a nil pointer dereference
// or an unknown type kind.
//
// Relationships between types (such as whether an interface is implemented) are checked after building by
// validator.ValidateSchemaDocument, so they are not checked here.
//
// Postcondition: when it returns nil, the parser can build this response without panicking (except for
// errIntrospectionTypeTooDeep when type nesting exceeds the depth of the introspection query).
func validateIntrospection(query Query) error {
	typeMap := make(map[string]*FullType, len(query.Schema.Types))
	for i, typ := range query.Schema.Types {
		if typ == nil {
			return fmt.Errorf("%w: types[%d] is null", errInvalidIntrospection, i)
		}
		if typ.Name == nil {
			return fmt.Errorf("%w: types[%d] has no name", errInvalidIntrospection, i)
		}
		switch typ.Kind {
		case TypeKindScalar, TypeKindObject, TypeKindInterface, TypeKindUnion, TypeKindEnum, TypeKindInputObject:
		case TypeKindList, TypeKindNonNull:
			return fmt.Errorf("%w: type %q has kind %s, which is not a named type kind", errInvalidIntrospection, *typ.Name, typ.Kind)
		default:
			return fmt.Errorf("%w: type %q has unknown kind %q", errInvalidIntrospection, *typ.Name, typ.Kind)
		}
		typeMap[*typ.Name] = typ
	}

	if err := validateOperationTypes(query, typeMap); err != nil {
		return err
	}

	for _, typ := range query.Schema.Types {
		if err := validateType(typ, typeMap); err != nil {
			return err
		}
	}

	for i, directive := range query.Schema.Directives {
		if directive == nil {
			return fmt.Errorf("%w: directives[%d] is null", errInvalidIntrospection, i)
		}
		if err := validateInputValues(directive.Args, typeMap, "argument of directive @"+directive.Name); err != nil {
			return err
		}
	}

	return nil
}

// validateOperationTypes checks that queryType, mutationType, and subscriptionType point to types in the type
// list. A response without a queryType name becomes, as before, a schema without a Query operation type.
func validateOperationTypes(query Query, typeMap map[string]*FullType) error {
	if name := query.Schema.QueryType.Name; name != nil {
		if err := validateOperationType("queryType", name, typeMap); err != nil {
			return err
		}
	}
	if mutationType := query.Schema.MutationType; mutationType != nil {
		if err := validateOperationType("mutationType", mutationType.Name, typeMap); err != nil {
			return err
		}
	}
	if subscriptionType := query.Schema.SubscriptionType; subscriptionType != nil {
		if err := validateOperationType("subscriptionType", subscriptionType.Name, typeMap); err != nil {
			return err
		}
	}

	return nil
}

// validateOperationType checks that the operation type operation (queryType, etc.) has a name and points to a
// type in the type list.
func validateOperationType(operation string, name *string, typeMap map[string]*FullType) error {
	if name == nil {
		return fmt.Errorf("%w: %s has no name", errInvalidIntrospection, operation)
	}
	if _, ok := typeMap[*name]; !ok {
		return fmt.Errorf("%w: %s %q is not in types", errInvalidIntrospection, operation, *name)
	}

	return nil
}

// validateType checks that the type's fields, arguments, input fields, interfaces, enum values, and union member
// types have no null elements, and that the types of fields and arguments point to types in the type list.
func validateType(typ *FullType, typeMap map[string]*FullType) error {
	name := *typ.Name

	for i, field := range typ.Fields {
		if field == nil {
			return fmt.Errorf("%w: fields[%d] of type %q is null", errInvalidIntrospection, i, name)
		}
		owner := fmt.Sprintf("field %s.%s", name, field.Name)
		if err := validateTypeRef(field.Type, typeMap, owner); err != nil {
			return err
		}
		if err := validateInputValues(field.Args, typeMap, "argument of "+owner); err != nil {
			return err
		}
	}

	if err := validateInputValues(typ.InputFields, typeMap, "input field of type "+name); err != nil {
		return err
	}

	for i, intf := range typ.Interfaces {
		if intf == nil {
			return fmt.Errorf("%w: interfaces[%d] of type %q is null", errInvalidIntrospection, i, name)
		}
	}

	for i, enumValue := range typ.EnumValues {
		if enumValue == nil {
			return fmt.Errorf("%w: enumValues[%d] of type %q is null", errInvalidIntrospection, i, name)
		}
	}

	for i, possibleType := range typ.PossibleTypes {
		if possibleType == nil || possibleType.Name == nil {
			return fmt.Errorf("%w: possibleTypes[%d] of type %q has no name", errInvalidIntrospection, i, name)
		}
	}

	return nil
}

// validateInputValues checks that a list of arguments or input fields has no null elements and that each type
// points to a type in the type list. owner describes the element owning the list, for use in errors.
func validateInputValues(inputValues []*InputValue, typeMap map[string]*FullType, owner string) error {
	for i, inputValue := range inputValues {
		if inputValue == nil {
			return fmt.Errorf("%w: %s at index %d is null", errInvalidIntrospection, owner, i)
		}
		if err := validateTypeRef(inputValue.Type, typeMap, owner+" "+inputValue.Name); err != nil {
			return err
		}
	}

	return nil
}

// validateTypeRef checks that the named type obtained by unwrapping LIST and NON_NULL from a type reference has a
// name and is in the type list. A reference whose ofType ends partway is left to errIntrospectionTypeTooDeep
// during building.
func validateTypeRef(ref TypeRef, typeMap map[string]*FullType, owner string) error {
	for ref.Kind == TypeKindList || ref.Kind == TypeKindNonNull {
		if ref.OfType == nil {
			return nil
		}
		ref = *ref.OfType
	}

	if ref.Name == nil {
		return fmt.Errorf("%w: the type of %s has no name", errInvalidIntrospection, owner)
	}
	if _, ok := typeMap[*ref.Name]; !ok {
		return fmt.Errorf("%w: the type %q of %s is not in types", errInvalidIntrospection, *ref.Name, owner)
	}

	return nil
}
