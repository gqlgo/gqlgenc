package client

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"github.com/google/go-cmp/cmp"
	"pgregory.net/rapid"
)

// propertyRole は、生成した Enum 型を模した文字列型。
type propertyRole string

// propertyProfile は、生成したオブジェクトの型を模した、入れ子の型。
type propertyProfile struct {
	Bio   *string           `json:"bio"`
	Tags  []string          `json:"tags"`
	Attrs map[string]string `json:"attrs"`
}

// propertyUser は、生成したレスポンスの型を模した型。ゼロ値を取り得る型・ポインタ・スライス・
// map・jsontext.Value・自分自身の入れ子を持つ。
type propertyUser struct {
	Typename string           `json:"__typename"`
	ID       string           `json:"id"`
	Name     *string          `json:"name"`
	Age      int              `json:"age"`
	Score    float64          `json:"score"`
	Active   bool             `json:"active"`
	Role     propertyRole     `json:"role"`
	Profile  *propertyProfile `json:"profile"`
	Friends  []*propertyUser  `json:"friends"`
	Raw      jsontext.Value   `json:"raw"`
	Matrix   [][]int          `json:"matrix"`
}

func propertyUserGenerator(depth int) *rapid.Generator[*propertyUser] {
	return rapid.Custom(func(t *rapid.T) *propertyUser {
		user := &propertyUser{
			Typename: rapid.SampledFrom([]string{"", "User"}).Draw(t, "typename"),
			ID:       rapid.String().Draw(t, "id"),
			Name:     rapid.Ptr(rapid.String(), true).Draw(t, "name"),
			Age:      rapid.Int().Draw(t, "age"),
			Score:    rapid.Float64().Draw(t, "score"),
			Active:   rapid.Bool().Draw(t, "active"),
			Role:     propertyRole(rapid.SampledFrom([]string{"", "ADMIN"}).Draw(t, "role")),
			Matrix:   rapid.SliceOfN(rapid.SliceOfN(rapid.Int(), 0, 2), -1, 2).Draw(t, "matrix"),
		}
		if rapid.Bool().Draw(t, "hasProfile") {
			user.Profile = &propertyProfile{
				Bio:   rapid.Ptr(rapid.String(), true).Draw(t, "bio"),
				Tags:  rapid.SliceOfN(rapid.String(), -1, 3).Draw(t, "tags"),
				Attrs: rapid.MapOfN(rapid.String(), rapid.String(), -1, 3).Draw(t, "attrs"),
			}
		}
		if rapid.Bool().Draw(t, "hasRaw") {
			user.Raw = jsontext.Value(rapid.SampledFrom([]string{`null`, `1`, `"x"`, `{"b":1,"a":[2,{}]}`, `[]`, `{}`}).Draw(t, "raw"))
		}
		if depth < 2 {
			user.Friends = rapid.SliceOfN(rapid.OneOf(rapid.Just[*propertyUser](nil), propertyUserGenerator(depth+1)), -1, 2).Draw(t, "friends")
		}

		return user
	})
}

// TestMergeJSONObject_Property は、MergeJSONObject の GoDoc の次の 2 つを確かめる。
//   - 「出力はサーバーのレスポンスそのものではなく「復元すると同じ Go 値になる JSON」である」
//   - 「同じ入力からは毎回同じ JSON になる」
func TestMergeJSONObject_Property(t *testing.T) {
	t.Parallel()

	// jsontext.Value は、メンバーの並びと空白を除いて同じ値かで比べる。空の値 (ゼロ値) は JSON として
	// 読めないため、長さで比べる
	equateJSONValue := cmp.Comparer(func(x, y jsontext.Value) bool {
		if len(x) == 0 || len(y) == 0 {
			return len(x) == len(y)
		}
		x, y = x.Clone(), y.Clone()
		if err := x.Canonicalize(); err != nil {
			return false
		}
		if err := y.Canonicalize(); err != nil {
			return false
		}

		return bytes.Equal(x, y)
	})

	rapid.Check(t, func(t *rapid.T) {
		user := propertyUserGenerator(0).Draw(t, "user")

		mergedJSON := func() []byte {
			merged := map[string]jsontext.Value{}
			if err := MergeJSONObject(merged, user); err != nil {
				t.Fatalf("MergeJSONObject: %v", err)
			}
			data, err := json.Marshal(merged, json.Deterministic(true))
			if err != nil {
				t.Fatalf("failed to marshal merged members: %v", err)
			}

			return data
		}

		data := mergedJSON()
		if again := mergedJSON(); !bytes.Equal(data, again) {
			t.Fatalf("同じ入力から違う JSON になった:\n%s\n%s", data, again)
		}

		var got propertyUser
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("復元できない: %v\nJSON: %s", err, data)
		}
		if diff := cmp.Diff(user, &got, equateJSONValue); diff != "" {
			t.Fatalf("復元した値が元と違う diff(-want +got): %s\nJSON: %s", diff, data)
		}
	})
}
