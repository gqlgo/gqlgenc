package introspection

import (
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// TestNewQuery_Property checks the Postcondition of NewQuery, "each optional field and argument is in the
// query only when its capability is true. NewQuery(Capabilities{}) equals Introspection.", over every
// combination of capabilities. It also checks that each combined query passes validation against the
// introspection schema.
func TestNewQuery_Property(tt *testing.T) {
	tt.Parallel()

	rapid.Check(tt, func(t *rapid.T) {
		capabilities := Capabilities{
			FieldArgumentDeprecation:     rapid.Bool().Draw(t, "fieldArgumentDeprecation"),
			InputFieldDeprecation:        rapid.Bool().Draw(t, "inputFieldDeprecation"),
			DirectiveArgumentDeprecation: rapid.Bool().Draw(t, "directiveArgumentDeprecation"),
			InputValueDeprecation:        rapid.Bool().Draw(t, "inputValueDeprecation"),
			RepeatableDirective:          rapid.Bool().Draw(t, "repeatableDirective"),
		}

		got := NewQuery(capabilities)

		if capabilities == (Capabilities{}) && got != Introspection {
			t.Fatalf("NewQuery(Capabilities{}) differs from Introspection")
		}
		if capabilities.RepeatableDirective != strings.Contains(got, "isRepeatable") {
			t.Fatalf("presence of isRepeatable does not match the capability: %+v", capabilities)
		}
		// includeDeprecated on fields and enumValues is always included, so compare the increase over Introspection
		wantIncludeDeprecated := strings.Count(Introspection, includeDeprecatedArgument)
		for _, supported := range []bool{capabilities.FieldArgumentDeprecation, capabilities.InputFieldDeprecation, capabilities.DirectiveArgumentDeprecation} {
			if supported {
				wantIncludeDeprecated++
			}
		}
		if n := strings.Count(got, includeDeprecatedArgument); n != wantIncludeDeprecated {
			t.Fatalf("number of includeDeprecated = %d, want %d from the capabilities: %+v", n, wantIncludeDeprecated, capabilities)
		}
		if errs := introspectionQueryErrors(tt, got); errs != "" {
			t.Fatalf("does not pass validation against the introspection schema: %s (%+v)", errs, capabilities)
		}
	})
}
