package gosrc

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/99designs/gqlgen/codegen/templates"
)

// TestToGo_Property は、ToGo の GoDoc「結果は gqlgen の templates.ToGo と同じになる (同じ規則を
// 写したもの)」を、GraphQL の名前全体で確かめる。model は gqlgen の modelgen が生成するため、同じ
// GraphQL の名前から gqlgenc と modelgen が別の Go の名前を作らないことを担保する。
func TestToGo_Property(t *testing.T) {
	t.Parallel()

	// 頭字語・区切り・数字の並びはランダムな文字列ではなかなか引かないため、語を並べた名前も混ぜる
	words := []string{"id", "ID", "Id", "url", "URL", "URLs", "Url", "user", "User", "USER", "_", "__", "2", "10", "HTTP", "Https", "uuid", "a", "B"}
	name := rapid.OneOf(
		rapid.StringMatching(`[_A-Za-z][_0-9A-Za-z]{0,12}`),
		rapid.Custom(func(t *rapid.T) string {
			return strings.Join(rapid.SliceOfN(rapid.SampledFrom(words), 1, 6).Draw(t, "words"), "")
		}),
	)

	rapid.Check(t, func(t *rapid.T) {
		name := name.Draw(t, "name")

		if got, want := ToGo(name), templates.ToGo(name); got != want {
			t.Fatalf("ToGo(%q) = %q, gqlgen の templates.ToGo は %q", name, got, want)
		}
	})
}
