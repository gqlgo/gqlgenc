# Specification
encoding/json is a library that does a minimal mapping for general-purpose JSON, while graphqljson is an adapter that understands the context of GraphQL responses (their structure, tags, and keeping unknown fields) and maps them into structs.
- Assumed structure
    The standard encoding/json handles "any JSON document" as is, but graphqljson is dedicated to GraphQL responses. It assumes that, starting from data, the fields specified in the query
    (including aliases) appear in a hierarchy.
- Field resolution
  encoding/json looks only at the json:"name" tag. In GraphQL, several fragments and anonymous embeddings (... on Type) can overlap on the same object, so graphqljson parses
  graphql:"alias:name" tags and anonymous embeddings and distributes values to several struct fields.
- Meaning of tags
  In encoding/json a tag has the simple meaning "JSON key name = destination", but graphqljson maps by considering together the GraphQL field name, the alias, the JSON tag (json:"name"),
  and auxiliary tags such as the newly added json:",unknown".
- GraphQL-specific constraints
  graphqljson builds in error handling and lookup logic that assume the constraints GraphQL defines, such as NonNull/Nullable and interfaces/fragments. The standard encoding/
  json has no such assumptions, so decoding a GraphQL response with it as is can miss needed fields or fail to tell fragments apart.

## Notes on encoding/json/jsontext

- Its role is stream processing at the "JSON syntax layer". It was added to the standard library in Go 1.27 and, separately from the existing encoding/json, handles only the exchange of tokens and values.
- The main types are Decoder / Encoder. Decoder.ReadToken and Decoder.ReadValue validate the token sequence while keeping the state transitions. Since the offset (InputOffset) is available, error messages
  can say "at byte N".
- Token.Kind() returns the normalized leading JSON character, such as '{' or '"', and a whole value is a Value (a wrapper of []byte). Value comes with formatting APIs such as Format/Canonicalize,
  and utilities such as AppendFormat.
- Options (actually jsonopts.Options) control how permissive the syntax is. AllowDuplicateNames, AllowInvalidUTF8, ReorderRawObjects, WithIndent and so on are parameters that can be passed to
  NewDecoder/NewEncoder at the IO level.
- Because it handles raw tokens and values, in this graphqljson implementation it became easy to scan the response with jsontext.NewDecoder, extract keys with ReadToken and raw bytes with ReadValue,
  and pass them as is to the recursive processing when assigning fields.

## Notes on encoding/json/v2

- This is the "JSON semantic layer". It was also added in Go 1.27 and provides functions compatible with the existing APIs, such as Marshal/Unmarshal, while its behavior is renewed from v1.
- The key point is Options. DefaultOptionsV2() gives safety-oriented defaults, and RejectUnknownMembers, MatchCaseInsensitiveNames, StringifyNumbers, FormatNilSliceAsNull and so on are
  combined to switch the semantics. They can be composed with jsontext.Options, so the syntax layer and the semantic layer can be customized separately.
- Besides Marshaler/Unmarshaler, IO-direct versions (MarshalTo, UnmarshalFrom) and function types (MarshalFunc, UnmarshalFunc) are provided, so handlers can be plugged in flexibly. The design registers
  per-type handlers with the WithMarshalers/WithUnmarshalers options.
- The struct tag specification is spelled out, and case:, omitzero, keys in single quotes and so on are organized in the official documentation. The default is case-sensitive field matching, and
  the side effects of turning on MatchCaseInsensitiveNames are also documented.
- As a counterpart to jsontext, MarshalEncode/UnmarshalDecode take jsontext.Encoder/Decoder directly, so they can be mixed with a handwritten decoder that makes full use of jsontext.Value,
  as in this implementation.

What this implementation makes use of

- Using jsontext.Decoder's ReadToken/ReadValue and InputOffset, it achieves GraphQL-specific redistribution of fields and errors with exact position information.
- Following json/v2, it respects json.Unmarshaler and encoding.TextUnmarshaler, and could adopt the approach of copying jsontext.Value as is for the raw bytes kept by json:",unknown".

Based on this understanding, graphqljson is structured to control raw data finely at the syntax layer (jsontext) and to delegate to the unmarshaling machinery of the semantic layer (json/v2) when
needed.


## Supported GraphQL JSON formats

- Simple fields
    - Assigning scalars (strings, numbers, etc.)
    - Alias resolution with the graphql tag, and mapping combined with the json tag
    - Keeping unknown nodes as raw bytes in jsontext.Value fields (such as json:",unknown")
- Arrays
    - Decoding scalar arrays / object arrays
    - null, empty arrays, resetting initial values (overwriting existing slices / pointer slices from zero)
- Pointers & null
    - Scalar pointers, struct pointers, pointer arrays
    - Turning JSON null into Go nil, and allocating automatically when not null
- Inline / explicit fragments
    - Reflecting several fragments in the same response with anonymous struct embedding + graphql:"... on Type"
    - Nested fragment hierarchies, and cases where several fragments share the same JSON field
- Unions / interfaces
    - Expressing union types with __typename and inline fragments
    - Filling the dedicated fields of each variant (e.g. ClosedEvent / ReopenedEvent)
- Keeping unknown fields / errors
    - Keeping the whole JSON in a json:",unknown" field (e.g. jsontext.Value or map)
    - When there is no fallback, adding an error saying "the struct has no matching field"
- Custom scalars / enums
    - Respecting UnmarshalGQL implementations (e.g. receiving an enum as a string and converting it)
    - Preferring types that implement encoding/json/encoding.TextUnmarshaler
- Nested selections
    - Arrays inside fragments (such as commits.nodes)
    - Deep nesting and compound root fields (search -> nodes -> ...)
