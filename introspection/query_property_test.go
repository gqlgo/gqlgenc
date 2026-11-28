package introspection

import (
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// TestNewQuery_Property は、NewQuery の事後条件「任意のフィールドと引数は、対応する capability が
// true のときだけクエリに含まれる。NewQuery(Capabilities{}) は Introspection と等しい。」を、
// capability のすべての組み合わせで確かめる。組み合わせたクエリが introspection のスキーマで
// 検証を通ることも確かめる。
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
			t.Fatalf("NewQuery(Capabilities{}) が Introspection と違う")
		}
		if capabilities.RepeatableDirective != strings.Contains(got, "isRepeatable") {
			t.Fatalf("isRepeatable の有無が capability と違う: %+v", capabilities)
		}
		// fields と enumValues の includeDeprecated は常に含むため、Introspection からの増分で比べる
		wantIncludeDeprecated := strings.Count(Introspection, includeDeprecatedArgument)
		for _, supported := range []bool{capabilities.FieldArgumentDeprecation, capabilities.InputFieldDeprecation, capabilities.DirectiveArgumentDeprecation} {
			if supported {
				wantIncludeDeprecated++
			}
		}
		if n := strings.Count(got, includeDeprecatedArgument); n != wantIncludeDeprecated {
			t.Fatalf("includeDeprecated の数 = %d, capability から %d: %+v", n, wantIncludeDeprecated, capabilities)
		}
		if errs := introspectionQueryErrors(tt, got); errs != "" {
			t.Fatalf("introspection のスキーマで検証を通らない: %s (%+v)", errs, capabilities)
		}
	})
}
