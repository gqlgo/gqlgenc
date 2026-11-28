package introspection

import (
	"context"

	"github.com/Yamashou/gqlgenc/v3/client"
)

// CapabilityQueryDocument asks which introspection fields and arguments the server has. Servers built before the
// October 2021 edition of the GraphQL specification lack some of them and reject queries that use them, so the
// introspection query uses only what is reported here.
const CapabilityQueryDocument = `query Capabilities {
      typeType: __type(name: "__Type") {
        ...CapabilityType
      }
      fieldType: __type(name: "__Field") {
        ...CapabilityType
      }
      directiveType: __type(name: "__Directive") {
        ...CapabilityType
      }
      inputValueType: __type(name: "__InputValue") {
        ...CapabilityType
      }
    }

    fragment CapabilityType on __Type {
      fields {
        name
        args {
          name
        }
      }
    }`

// includeDeprecatedArgumentName is the name of the argument that asks the server to also return deprecated members.
const includeDeprecatedArgumentName = "includeDeprecated"

// Capabilities represents which optional parts of introspection the server supports.
// The zero value represents a server that supports none of them.
type Capabilities struct {
	// FieldArgumentDeprecation means __Field.args takes includeDeprecated.
	FieldArgumentDeprecation bool
	// InputFieldDeprecation means __Type.inputFields takes includeDeprecated.
	InputFieldDeprecation bool
	// DirectiveArgumentDeprecation means __Directive.args takes includeDeprecated.
	DirectiveArgumentDeprecation bool
	// InputValueDeprecation means __InputValue has isDeprecated and deprecationReason.
	InputValueDeprecation bool
	// RepeatableDirective means __Directive has isRepeatable.
	RepeatableDirective bool
}

// CapabilityQuery is the response to CapabilityQueryDocument.
type CapabilityQuery struct {
	TypeType       *CapabilityType `json:"typeType"`
	FieldType      *CapabilityType `json:"fieldType"`
	DirectiveType  *CapabilityType `json:"directiveType"`
	InputValueType *CapabilityType `json:"inputValueType"`
}

// CapabilityType is the list of fields of one introspection type.
type CapabilityType struct {
	Fields []*CapabilityField `json:"fields"`
}

// CapabilityField is a field of an introspection type and the names of its arguments.
type CapabilityField struct {
	Name string                `json:"name"`
	Args []*CapabilityArgument `json:"args"`
}

// CapabilityArgument is an argument of a field of an introspection type.
type CapabilityArgument struct {
	Name string `json:"name"`
}

// Capabilities derives from the response which parts the server supports.
//
// Precondition: none. nil types and nil fields in the response are treated as not declared.
// Postcondition: InputValueDeprecation is true only when the server declares both isDeprecated and
// deprecationReason on __InputValue.
func (q CapabilityQuery) Capabilities() Capabilities {
	return Capabilities{
		FieldArgumentDeprecation:     q.FieldType.hasArgument("args", includeDeprecatedArgumentName),
		InputFieldDeprecation:        q.TypeType.hasArgument("inputFields", includeDeprecatedArgumentName),
		DirectiveArgumentDeprecation: q.DirectiveType.hasArgument("args", includeDeprecatedArgumentName),
		InputValueDeprecation:        q.InputValueType.field("isDeprecated") != nil && q.InputValueType.field("deprecationReason") != nil,
		RepeatableDirective:          q.DirectiveType.field("isRepeatable") != nil,
	}
}

// field looks up a field of the introspection type by name. It returns nil when t is nil or when the type does not
// declare the field.
func (t *CapabilityType) field(fieldName string) *CapabilityField {
	if t == nil {
		return nil
	}

	for _, capabilityField := range t.Fields {
		if capabilityField != nil && capabilityField.Name == fieldName {
			return capabilityField
		}
	}

	return nil
}

// hasArgument reports whether the introspection type declares the field fieldName and that field takes the
// argument argumentName. t may be nil.
func (t *CapabilityType) hasArgument(fieldName, argumentName string) bool {
	capabilityField := t.field(fieldName)
	if capabilityField == nil {
		return false
	}

	for _, capabilityArgument := range capabilityField.Args {
		if capabilityArgument != nil && capabilityArgument.Name == argumentName {
			return true
		}
	}

	return false
}

// capabilityOperation is the typed operation of the capability query. It takes no variables.
var capabilityOperation = client.Operation[client.Query, struct{}, CapabilityQuery]{
	Name:     "Capabilities",
	Document: CapabilityQueryDocument,
}

// remoteCapabilities asks the server which optional parts of introspection it supports.
//
// Precondition: gqlClient is not nil.
// Postcondition: when the query fails (an old server rejected it, communication failed, etc.), it returns the zero
// value without reporting an error. The following introspection query then uses no optional parts, and if the
// failure persists, that query reports the error.
func remoteCapabilities(ctx context.Context, gqlClient *client.Client) Capabilities {
	capabilityQuery, err := gqlClient.Post(ctx, capabilityOperation, struct{}{})
	if err != nil {
		return Capabilities{}
	}

	return capabilityQuery.Capabilities()
}
