package introspection

// includeDeprecatedArgument is the argument that asks the server to also return deprecated members.
const includeDeprecatedArgument = "(" + includeDeprecatedArgumentName + ": true)"

// NewQuery builds the introspection query sent to a server with the given capabilities.
// The operation name is Query.
//
// Precondition: the server supports every part that is true in capabilities.
// If an unsupported part is used, the server rejects the query.
// Postcondition: each optional field and argument is included in the query only when the corresponding
// capability is true. NewQuery(Capabilities{}) equals Introspection.
func NewQuery(capabilities Capabilities) string {
	return `query Query {
      __schema {
        queryType { name }
        mutationType { name }
        subscriptionType { name }
        types {
          ...FullType
        }
        directives {
          name
          description` + optional(capabilities.RepeatableDirective, `
          isRepeatable`) + `
          locations
          args` + optional(capabilities.DirectiveArgumentDeprecation, includeDeprecatedArgument) + ` {
            ...InputValue
          }
        }
      }
    }

    fragment FullType on __Type {
      kind
      name
      description
      fields(includeDeprecated: true) {
        name
        description
        args` + optional(capabilities.FieldArgumentDeprecation, includeDeprecatedArgument) + ` {
          ...InputValue
        }
        type {
          ...TypeRef
        }
        isDeprecated
        deprecationReason
      }
      inputFields` + optional(capabilities.InputFieldDeprecation, includeDeprecatedArgument) + ` {
        ...InputValue
      }
      interfaces {
        ...TypeRef
      }
      enumValues(includeDeprecated: true) {
        name
        description
        isDeprecated
        deprecationReason
      }
      possibleTypes {
        ...TypeRef
      }
    }

    fragment InputValue on __InputValue {
      name
      description
      type { ...TypeRef }
      defaultValue` + optional(capabilities.InputValueDeprecation, `
      isDeprecated
      deprecationReason`) + `
    }

    fragment TypeRef on __Type {
      kind
      name
      ofType {
        kind
        name
        ofType {
          kind
          name
          ofType {
            kind
            name
            ofType {
              kind
              name
              ofType {
                kind
                name
                ofType {
                  kind
                  name
                  ofType {
                    kind
                    name
                  }
                }
              }
            }
          }
        }
      }
    }`
}

// optional returns text only when the server supports that part. Otherwise it returns "".
func optional(supported bool, text string) string {
	if supported {
		return text
	}

	return ""
}
