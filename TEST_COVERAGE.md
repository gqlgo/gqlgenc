# run_test.go Test Coverage Analysis

## Test Structure

### 1. Code Generation Tests

#### Purpose
Verify that the generated Go code is built accurately from the GraphQL schema and query definitions and conforms to the specification

#### What Is Checked
- **Success cases**:
  - Client code is generated correctly from the GraphQL schema and queries
  - The generated code exactly matches the expected file contents (run_test.go:256-259)
  - Struct field types, tags, and embeddings are correct

- **Failure cases**:
  - Circular fragment references are correctly detected as errors (run_test.go:246-250)
  - The generated code is safe and does not cause compile errors

### 2. Integration Tests

#### Purpose
Verify that the generated client code communicates correctly with a real GraphQL server and that data serialization/deserialization works accurately

#### What Is Checked
- HTTP requests and responses are sent and received correctly (run_test.go:269-273)
- Data is encoded/decoded in JSON format
- GraphQL variables are correctly included in the request
- Response data is correctly mapped to the expected structs (run_test.go:284-286)

---

## Test Perspectives for GraphQL Query Features

### Data Type Tests

#### Purpose
Verify that GraphQL types map accurately to Go types and that null safety is preserved

#### Primitive Types

**What is checked**: Each primitive type maps to the appropriate Go type

| Type | Go Type | Test Case | Location | Checks |
|---|---|---|---|---|
| String | `string` | `Title: "Test Article"` | run_test.go:43 | Strings are sent and received correctly |
| ID | `string` | `ID: "article-1"` | run_test.go:42 | The ID type is handled as string |
| Float | `float64` | `Rating: 4.5` | run_test.go:53 | Floating-point precision is preserved |
| Boolean | `bool` | `Public: true` | run_test.go:72 | Boolean values are converted correctly |

#### List Types

**What is checked**: List non-nullability and nullability are represented correctly and map to the appropriate Go slice/pointer types

| List Kind | GraphQL Type Definition | Go Type | Test Case | Location | Checks |
|---|---|---|---|---|---|
| Required list | `[String!]!` | `[]string` | `Tags: []string{"tag1", "tag2", "tag3"}` | run_test.go:44 | Neither the list nor its elements are null |
| Optional list | `[String!]` | `*[]string` | `OptionalTags: &[]string{"optional1", "optional2"}` | run_test.go:45 | The list itself may be null |
| List with nullable elements | `[String]!` | `[]*string` | `NullableElementsList: []*string{ptr("element1"), nil, ptr("element2")}` | run_test.go:55-59 | Elements may be null |
| Fully nullable list | `[String]` | `*[]*string` | `FullyNullableList: &[]*string{ptr("nullable1"), nil}` | run_test.go:60-63 | Both the list and its elements may be null |
| Nested list | `[[String!]!]!` | `[][]string` | `Matrix: [][]string{{"a", "b", "c"}, {"d", "e", "f"}}` | run_test.go:129-132 | Two-dimensional arrays are handled correctly |

#### Enum Types

**What is checked**: Enum values are generated as type-safe Go constants and validation works

| Enum | Values | Test Case | Location | Checks |
|---|---|---|---|---|
| Status | ACTIVE, INACTIVE | `Statuses: []domain.Status{domain.StatusActive, domain.StatusInactive}` | run_test.go:64 | Enum values are handled as string constants and type checking works |

#### Custom Scalar Types

**What is checked**: Custom scalar types map to the appropriate Go types and serialization/deserialization works correctly

| Type | Go Type | Test Case | Location | Checks |
|---|---|---|---|
| JSON | `*string` | `Data: ptr('{"key":"value","number":123}')` | run_test.go:139 | The JSON string is kept as is |

#### Composite Types

**What is checked**: Union and Interface types are processed correctly, and type discrimination and field access are safe

| Type | GraphQL Definition | Test Case | Location | Checks |
|---|---|---|---|---|
| Union type | `Profile (PublicProfile \| PrivateProfile)` | A struct with the fields of both types | run_test.go:102-121, 184-192 | The fields of both types can be retrieved together, and values are set according to the actual type |
| Interface type | `Address (PublicAddress, PrivateAddress)` | A struct with the fields of both implementations | run_test.go:66-93, 173-183 | The interface's common fields and each implementation's own fields can be retrieved |

---

### Fragment Feature Tests

#### Purpose
Verify that fragments are reusable and type-safe, eliminating code duplication while preserving the structure of the GraphQL query

#### 1. Named Fragments

**What is checked**:
- Fields defined in a fragment are expanded correctly and embedded in the struct
- No conflict occurs when fragment fields overlap with other fields
- Fragment types are embedded correctly in the generated Go struct (`json:"-"` tag)

```graphql
fragment UserFragment1 on User { name, profile { ... } }
fragment UserFragment2 on User { name }
```
- **Location**: run_test.go:152-166
- **Generated struct**:
  ```go
  type UserOperation_User struct {
      UserFragment1 "json:\"-\""  // embedded fragment
      UserFragment2 "json:\"-\""
      Name string
  }
  ```

#### 2. Inline Fragments (Type Conditions)

**What is checked**:
- The type condition of an inline fragment is evaluated correctly
- Fields are retrieved only when the type condition matches
- Nested fragments (a named fragment used inside an inline fragment) are expanded correctly

```graphql
... on User { name, ...UserFragment2 }
```
- **Location**: run_test.go:144-151
- **Checks**: Both the inline fragment and the nested UserFragment2 work inside the User field

#### 3. Named Fragments with Type Conditions

**What is checked**:
- Fragments are defined correctly for each concrete type of a Union/Interface type
- Multiple type-conditioned fragments are applied to the same field
- The fields of each fragment are embedded in the struct
- Values are set in the fields of the appropriate fragment according to the actual data type

```graphql
fragment PublicProfileFields on PublicProfile { id, status }
fragment PrivateProfileFields on PrivateProfile { id, age }
fragment PublicAddressFields on PublicAddress { id, street, public }
fragment PrivateAddressFields on PrivateAddress { id, street, private }
```
- **Location**:
  - Profile (Union type): run_test.go:184-192
  - Address (Interface type): run_test.go:173-183
- **Generated struct**:
  ```go
  type UserOperation_User_Profile struct {
      PrivateProfileFields "json:\"-\""  // both fragments are embedded
      PublicProfileFields  "json:\"-\""
  }
  ```
- **Checks**: For a PrivateProfile, values are set in PrivateProfileFields; for a PublicProfile, values are set in PublicProfileFields

#### 4. Detecting Circular Fragment References

**What is checked**:
- Cycles where fragments reference other fragments are detected
- An error is returned during code generation
- No infinite loop or stack overflow occurs

```graphql
# A circular reference such as FragmentA → FragmentB → FragmentA
```
- **Location**: run_test.go:229-231
- **Checks**: `wantErr: true` detects the circular reference as an error

---

### Field Alias Tests

#### Purpose
Verify that the same field can be retrieved multiple times under different aliases and that each maps to an independent struct field

#### What Is Checked
| Alias Kind | GraphQL Query | Go Struct Field | Test Case | Location | Checks |
|---|---|---|---|---|---|
| Simple alias | `name2: name` | `Name2 string` | `Name2: "John Doe"` | run_test.go:169 | The same field can be retrieved under another name |
| Multiple aliases with different arguments | `smallPic: profilePic(size: 50)`<br>`largePic: profilePic(size: 500)`<br>`defaultPic: profilePic(size: $size)` | `SmallPic string`<br>`LargePic string`<br>`DefaultPic string` | `SmallPic: "https://example.com/pic_1_50.jpg"`<br>`LargePic: "https://example.com/pic_1_500.jpg"`<br>`DefaultPic: "https://example.com/pic_1_100.jpg"` | run_test.go:170-172 | Multiple values can be retrieved at once by passing different arguments to the same field |

**Why it matters**: Multiple aliases with different arguments are common in practical use cases, such as fetching several sizes of an image at once

---

### Variable Tests

#### Purpose
Verify that GraphQL variables are type-checked correctly, represented appropriately as Go function parameters, and serialized correctly in the request

#### What Is Checked
| Variable Kind | GraphQL Definition | Go Function Signature | Test Description | Location | Checks |
|---|---|---|---|---|---|
| Required variables | `$articleId: ID!`<br>`$metadataId: ID!` | `articleID string`<br>`metadataID string` | Values are passed as required parameters | run_test.go:280 | Required variables are generated as non-pointer types, and a value must always be passed |
| Variable with a default value | `$size: Int = 100` | `size *int` | 100 is passed explicitly to check the default value behavior | run_test.go:277, 280 | Even with a default value, the variable is generated as a pointer type, and either nil or a value can be passed |
| Optional variables | `$userId: ID`<br>`$userStatus: Status` | `userID *string`<br>`userStatus *domain.Status` | nil or a value is passed | run_test.go:278-280, 291 | Optional variables are generated as pointer types, and nil can be passed |

**Why it matters**: The variable type systems of GraphQL and Go correspond accurately, preserving compile-time type safety

---

### Field Argument Tests

#### Purpose
Verify that arguments passed to fields are processed correctly and included in the GraphQL request

#### 1. Multiple Arguments

**What is checked**:
- Multiple arguments can be specified at the same time
- Each argument is mapped correctly to a variable
- The order of the arguments is preserved

```graphql
user(id: $userId, status: $userStatus)
```
- **Location**: run_test.go:278-280
- **Checks**:
  - Both `userID` and `userStatus` are generated as function parameters
  - Both arguments are correctly included in the GraphQL request

#### 2. Schema-Level Default Values

**What is checked**:
- Default values defined in the schema are used by the resolver
- The default value is applied when nil is passed as the argument
- An explicitly passed value takes precedence

```graphql
# Schema definition
user(id: ID = "default-user-id", status: Status = ACTIVE): User!
```
- **Location**: run_test.go:288-301
- **Checks**:
  - When nil is passed as the argument, the resolver uses the default value
  - The GraphQL specification applies default values only when a variable is omitted, but this test verifies handling at the resolver level

**Note**: In GraphQL client generation, variables are generated as pointer types even when they have default values, so nil must be passed explicitly

---

## Test Perspectives for GraphQL Mutation Features

### Omittable Type Tests (Controlling Omission of Input Values)

#### Purpose
Verify that the three states of a GraphQL input field (null, undefined, value) are distinguished accurately and can be sent to the server

#### Meaning of the Three States in GraphQL
A GraphQL input field has the following three states, each with a different meaning:

1. **Explicit null**: The field is sent, but its value is null
   - Meaning: "Set this field to null" (clear the existing value)
   - JSON request: `{"name": null}`

2. **Omitted (undefined)**: The field itself is not sent
   - Meaning: "Do not change this field" (keep the existing value)
   - JSON request: `{}` (no name field)

3. **Actual value**: The field is set to a concrete value
   - Meaning: "Update this field to the given value"
   - JSON request: `{"name": "Sam Smith"}`

#### What Is Checked
| State | Go Implementation | JSON Request | Expected Server-Side Value | Location | Checks |
|---|---|---|---|---|---|
| Explicit null | `graphql.OmittableOf[*string](nil)` | `{"name": null}` | `"nil"` | run_test.go:305-316 | The field is sent as null |
| Omitted (undefined) | `graphql.Omittable[*string]{}` | `{}` (no name) | `"undefined"` | run_test.go:317-329 | The field is not included in the request |
| Actual value | `graphql.OmittableOf[*string](ptr("Sam Smith"))` | `{"name": "Sam Smith"}` | `"Sam Smith"` | run_test.go:330-342 | The field is set to the value |

**Why it matters**:
- Required for updating only some of the fields, as in a PATCH operation
- Without distinguishing null from omission, "clear the value" and "do not change" cannot be expressed
- Implements the behavior defined in the GraphQL specification accurately

**Implementation notes**:
- The `graphql.Omittable[T]` type distinguishes the three states with the `ValueOK()` method
- The server-side resolver checks the state with `ValueOK()`

---

### Nested Input Object Type Tests

#### Purpose
Verify that complex nested input objects are processed correctly and that the three states of the Omittable type also apply to nested objects

#### GraphQL Definition
```graphql
input UpdateUserInput {
  id: ID!
  name: String
  settings: UserSettingsInput  # nested Input Object
}

input UserSettingsInput {
  theme: String!
  notifications: Boolean!
}
```

#### What Is Checked
| Test Case | Go Implementation | JSON Request | Expected Value | Location | Checks |
|---|---|---|---|---|---|
| Set a value in the nested object | `Settings: graphql.OmittableOf[*domain.UserSettingsInput](&domain.UserSettingsInput{Theme: "dark", Notifications: true})` | `{"settings": {"theme": "dark", "notifications": true}}` | `Theme: "dark"`, `Notifications: true` | run_test.go:344-366 | Each field of the nested object is sent and retrieved correctly |
| Explicit nil for the nested object | `Settings: graphql.OmittableOf[*domain.UserSettingsInput](nil)` | `{"settings": null}` | `Settings: nil` | run_test.go:367-380 | The whole nested object can be sent as null |
| Omit the nested object | `Settings: graphql.Omittable[*domain.UserSettingsInput]{}` | `{}` (no settings) | `Settings: nil` | run_test.go:381-394 | The nested object can be omitted from the request |

**Why it matters**:
- In real applications, Input Objects are often nested several levels deep
- The three states of the Omittable type must work correctly at each nesting level
- An essential feature for partial updates of complex forms and similar cases

**Checks**:
- Serialization/deserialization of nested objects
- Correct behavior even at deep nesting levels
- The resolver can determine the state of a nested object

---

## Test Coverage

### ✅ Covered GraphQL Features

- [x] Primitive types (String, ID, Float, Boolean)
- [x] List types (required, optional, nullable, nested)
- [x] Enum types
- [x] Custom scalar types (JSON)
- [x] Union types
- [x] Interface types
- [x] Named fragments
- [x] Inline fragments
- [x] Fragments with type conditions
- [x] Detecting circular fragment references
- [x] Field aliases
- [x] Multiple aliases for the same field (different arguments)
- [x] Variables (required, optional, with default values)
- [x] Multiple field arguments
- [x] Schema-level default values
- [x] Mutations
- [x] Omittable type (distinguishing null, undefined, and value)
- [x] Nested Input Object types

### ⚠️ Features to Consider Adding

- [ ] Directives (@include, @skip, @deprecated)
- [ ] Subscriptions
- [ ] File uploads
- [ ] Batch requests
- [ ] Error handling (GraphQL error responses)
- [ ] Pagination (Connection type)
- [ ] Custom directives

---

## Test Quality Metrics

| Metric | Value |
|---|---|
| Number of test cases | 2 (basic test, circular fragments test) |
| Number of subtests (in basic test) | 9 (2 queries, 7 mutations) |
| Assertions on expected values | Comparison of whole structs (using cmp.Diff) |
| Verification of generated code | Exact comparison of file contents |
| E2E tests | Starts a GraphQL server and sends real requests |

---

## Summary

`run_test.go` comprehensively tests gqlgenc's client code generation and the main features of the GraphQL specification. It is particularly strong in the following areas:

1. **Comprehensive data type tests**: Broad coverage from primitive types to Union/Interface types
2. **Thorough verification of fragments**: Named, inline, type-conditioned, and circular reference detection
3. **Detailed tests of variables and arguments**: Default values, optional values, and multiple arguments
4. **Precise verification of the Omittable type**: Accurately distinguishes GraphQL's three states of null, undefined, and value
5. **E2E integration tests**: A complete test flow that includes communication with a real GraphQL server

This test suite ensures that the client code gqlgenc generates conforms to the GraphQL specification and supports all the features needed for practical application development.
