package client

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"github.com/google/go-cmp/cmp"
	"pgregory.net/rapid"
)

// propertyRole is a string type imitating a generated Enum type.
type propertyRole string

// propertyProfile is a nested type imitating a generated object type.
type propertyProfile struct {
	Bio   *string           `json:"bio"`
	Tags  []string          `json:"tags"`
	Attrs map[string]string `json:"attrs"`
}

// propertyUser is a type imitating a generated response type. It has types that can be zero values, pointers,
// slices, maps, jsontext.Value, and nesting of itself.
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

// TestMergeJSONObject_Property checks the following two statements in the GoDoc of MergeJSONObject.
//   - "The output is not the server's response itself but JSON that decodes back to the same Go value"
//   - "The same input always gives the same JSON"
func TestMergeJSONObject_Property(t *testing.T) {
	t.Parallel()

	// jsontext.Value is compared by whether it is the same value ignoring member order and whitespace. An empty
	// value (the zero value) cannot be read as JSON, so it is compared by length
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
			t.Fatalf("the same input gave different JSON:\n%s\n%s", data, again)
		}

		var got propertyUser
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("cannot decode: %v\nJSON: %s", err, data)
		}
		if diff := cmp.Diff(user, &got, equateJSONValue); diff != "" {
			t.Fatalf("the decoded value differs from the original diff(-want +got): %s\nJSON: %s", diff, data)
		}
	})
}
