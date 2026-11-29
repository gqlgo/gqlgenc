package introspection

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestCapabilityQueryDocument checks that the capability query is a valid query against the introspection
// schema. If it were not, current servers would also reject the query and the optional parts could not be used.
func TestCapabilityQueryDocument(t *testing.T) {
	t.Parallel()

	if diff := cmp.Diff("", introspectionQueryErrors(t, CapabilityQueryDocument)); diff != "" {
		t.Errorf("query validation errors diff(-want +got): %s", diff)
	}
}

func TestCapabilityQuery_Capabilities(t *testing.T) {
	t.Parallel()

	// includeDeprecated returns an argument list with only includeDeprecated
	includeDeprecated := func() []*CapabilityArgument {
		return []*CapabilityArgument{{Name: "includeDeprecated"}}
	}

	type fields struct {
		capabilityQuery CapabilityQuery
	}

	type want struct {
		capabilities Capabilities
	}

	tests := []struct {
		name   string
		fields fields
		want   want
	}{
		{
			// A response with no types is treated as supporting none of the optional parts
			name:   "an empty response has no capabilities",
			fields: fields{capabilityQuery: CapabilityQuery{}},
			want:   want{capabilities: Capabilities{}},
		},
		{
			// A server older than the October 2021 spec. It has only includeDeprecated on fields
			name: "a server from before the optional parts has no capabilities",
			fields: fields{capabilityQuery: CapabilityQuery{
				TypeType:       &CapabilityType{Fields: []*CapabilityField{{Name: "fields", Args: includeDeprecated()}, {Name: "inputFields"}}},
				FieldType:      &CapabilityType{Fields: []*CapabilityField{{Name: "args"}}},
				DirectiveType:  &CapabilityType{Fields: []*CapabilityField{{Name: "name"}, {Name: "args"}}},
				InputValueType: &CapabilityType{Fields: []*CapabilityField{{Name: "name"}, {Name: "defaultValue"}}},
			}},
			want: want{capabilities: Capabilities{}},
		},
		{
			name: "a current server has all capabilities",
			fields: fields{capabilityQuery: CapabilityQuery{
				TypeType:       &CapabilityType{Fields: []*CapabilityField{{Name: "inputFields", Args: includeDeprecated()}}},
				FieldType:      &CapabilityType{Fields: []*CapabilityField{{Name: "args", Args: includeDeprecated()}}},
				DirectiveType:  &CapabilityType{Fields: []*CapabilityField{{Name: "isRepeatable"}, {Name: "args", Args: includeDeprecated()}}},
				InputValueType: &CapabilityType{Fields: []*CapabilityField{{Name: "isDeprecated"}, {Name: "deprecationReason"}}},
			}},
			want: want{capabilities: Capabilities{
				FieldArgumentDeprecation:     true,
				InputFieldDeprecation:        true,
				DirectiveArgumentDeprecation: true,
				InputValueDeprecation:        true,
				RepeatableDirective:          true,
			}},
		},
		{
			// __Directive has isRepeatable, but its args do not take includeDeprecated.
			// __InputValue has only isDeprecated and no deprecationReason, so it is treated as unsupported
			name: "capabilities are decided part by part",
			fields: fields{capabilityQuery: CapabilityQuery{
				FieldType:      &CapabilityType{Fields: []*CapabilityField{{Name: "args", Args: includeDeprecated()}}},
				DirectiveType:  &CapabilityType{Fields: []*CapabilityField{{Name: "isRepeatable"}, {Name: "args"}}},
				InputValueType: &CapabilityType{Fields: []*CapabilityField{{Name: "isDeprecated"}}},
			}},
			want: want{capabilities: Capabilities{
				FieldArgumentDeprecation: true,
				RepeatableDirective:      true,
			}},
		},
		{
			name: "skips nil fields and arguments",
			fields: fields{capabilityQuery: CapabilityQuery{
				FieldType: &CapabilityType{Fields: []*CapabilityField{nil, {Name: "args", Args: []*CapabilityArgument{nil, {Name: "includeDeprecated"}}}}},
			}},
			want: want{capabilities: Capabilities{FieldArgumentDeprecation: true}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := tt.fields.capabilityQuery.Capabilities()

			if diff := cmp.Diff(tt.want.capabilities, got); diff != "" {
				t.Errorf("capabilities diff(-want +got): %s", diff)
			}
		})
	}
}
