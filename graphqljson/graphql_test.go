package graphqljson_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"github.com/gqlgo/gqlgenc/graphqljson"
)

func TestUnmarshalGraphQL(t *testing.T) {
	t.Parallel()
	/*
		query {
			me {
				name
				height
			}
		}
	*/
	type query struct {
		Me struct {
			Name   string
			Height float64
		}
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"me": {
			"name": "Luke Skywalker",
			"height": 1.72
		}
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	var want query

	want.Me.Name = "Luke Skywalker"

	want.Me.Height = 1.72
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_graphqlTag(t *testing.T) {
	t.Parallel()

	type query struct {
		Foo string `graphql:"baz"`
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"baz": "bar"
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := query{
		Foo: "bar",
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_jsonTag(t *testing.T) {
	t.Parallel()

	type query struct {
		Foo string `json:"baz"`
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"foo": "bar"
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := query{
		Foo: "bar",
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_array(t *testing.T) {
	t.Parallel()

	type query struct {
		Foo []string
		Bar []string
		Baz []string
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"foo": [
			"bar",
			"baz"
		],
		"bar": [],
		"baz": null
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := query{
		Foo: []string{"bar", "baz"},
		Bar: []string{},
		Baz: []string(nil),
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

// When unmarshaling into an array, its initial value should be overwritten
// (rather than appended to).
func TestUnmarshalGraphQL_arrayReset(t *testing.T) {
	t.Parallel()

	got := []string{"initial"}

	err := graphqljson.UnmarshalData([]byte(`["bar", "baz"]`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"bar", "baz"}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_objectArray(t *testing.T) {
	t.Parallel()

	type query struct {
		Foo []struct {
			Name string
		}
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"foo": [
			{"name": "bar"},
			{"name": "baz"}
		]
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := query{
		Foo: []struct{ Name string }{
			{"bar"},
			{"baz"},
		},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_pointer(t *testing.T) {
	t.Parallel()

	type query struct {
		Foo *string
		Bar *string
	}

	var got query

	got.Bar = new(string) // Test that got.Bar gets set to nil.

	err := graphqljson.UnmarshalData([]byte(`{
		"foo": "foo",
		"bar": null
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	foo := "foo"

	want := query{
		Foo: &foo,
		Bar: nil,
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_objectPointerArray(t *testing.T) {
	t.Parallel()

	type query struct {
		Foo []*struct {
			Name string
		}
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"foo": [
			{"name": "bar"},
			null,
			{"name": "baz"}
		]
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := query{
		Foo: []*struct{ Name string }{
			{"bar"},
			nil,
			{"baz"},
		},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_pointerWithInlineFragment(t *testing.T) {
	t.Parallel()

	type actor struct {
		User struct {
			DatabaseID uint64
		} `graphql:"... on User"`
		Login string
	}

	type query struct {
		Author actor
		Editor *actor
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"author": {
			"databaseId": 1,
			"login": "test1"
		},
		"editor": {
			"databaseId": 2,
			"login": "test2"
		}
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	var want query

	want.Author = actor{
		User:  struct{ DatabaseID uint64 }{1},
		Login: "test1",
	}
	want.Editor = &actor{
		User:  struct{ DatabaseID uint64 }{2},
		Login: "test2",
	}

	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_unexportedField(t *testing.T) {
	t.Parallel()

	type query struct {
		foo string
	}

	err := graphqljson.UnmarshalData([]byte(`{"foo": "bar"}`), new(query))
	if err == nil {
		t.Fatal("got error: nil, want: non-nil")
	}

	got := err.Error()

	want := ": : struct field for \"foo\" doesn't exist in any of 1 places to unmarshal"
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_multipleValues(t *testing.T) {
	t.Parallel()

	type query struct {
		Foo string
	}

	err := graphqljson.UnmarshalData([]byte(`{"foo": "bar"}{"foo": "baz"}`), new(query))
	if err == nil {
		t.Fatal("got error: nil, want: non-nil")
	}

	if got, want := err.Error(), "invalid token '{' after top-level value"; got != want {
		t.Errorf("got error: %v, want: %v", got, want)
	}
}

func TestUnmarshalGraphQL_union(t *testing.T) {
	t.Parallel()
	/*
		{
			__typename
			... on ClosedEvent {
				createdAt
				actor {login}
			}
			... on ReopenedEvent {
				createdAt
				actor {login}
			}
		}
	*/
	type actor struct{ Login string }

	type reopenedEvent struct {
		Actor     actor
		CreatedAt time.Time
	}

	type issueTimelineItem struct {
		Typename    string `graphql:"__typename"`
		ClosedEvent struct {
			Actor     actor
			UpdatedAt time.Time
		} `graphql:"... on ClosedEvent"`
		ReopenedEvent reopenedEvent `graphql:"... on ReopenedEvent"`
	}

	var got issueTimelineItem

	err := graphqljson.UnmarshalData([]byte(`{
		"__typename": "ClosedEvent",
		"createdAt": "2017-06-29T04:12:01Z",
		"updatedAt": "2017-06-29T04:12:01Z",
		"actor": {
			"login": "shurcooL-test"
		}
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := issueTimelineItem{
		Typename: "ClosedEvent",
		ClosedEvent: struct {
			Actor     actor
			UpdatedAt time.Time
		}{
			Actor: actor{
				Login: "shurcooL-test",
			},
			UpdatedAt: time.Unix(1498709521, 0).UTC(),
		},
		ReopenedEvent: reopenedEvent{
			Actor: actor{
				Login: "shurcooL-test",
			},
			CreatedAt: time.Unix(1498709521, 0).UTC(),
		},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_union2(t *testing.T) {
	t.Parallel()

	type SubscriptionItemFragment struct {
		ID string
	}

	type PurchaseItemFragment struct {
		ID string
	}

	type OrderFragment struct {
		SubscriptionItemOrder struct {
			SubscriptionItem SubscriptionItemFragment
		} `graphql:"... on SubscriptionItemOrder"`
		PurchaseItemFragment struct {
			PurchaseItem PurchaseItemFragment
		} `graphql:"... on PurchaseItemOrder"`
	}

	type BuyDashItemPayload struct {
		Order OrderFragment
	}

	var got BuyDashItemPayload

	resp := `
	{
		"order": {
			"subscriptionItem": {
				"id": "subscriptionItemOrderID"
			}
		}
	}
`

	err := graphqljson.UnmarshalData([]byte(resp), &got)
	if err != nil {
		t.Fatalf("%+v", err)
	}

	want := BuyDashItemPayload{Order: OrderFragment{
		SubscriptionItemOrder: struct {
			SubscriptionItem SubscriptionItemFragment
		}{
			SubscriptionItem: SubscriptionItemFragment{ID: "subscriptionItemOrderID"},
		},
		PurchaseItemFragment: struct {
			PurchaseItem PurchaseItemFragment
		}{},
	}}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

// TestUnmarshalGraphQL_pointerInlineFragment verifies that pointer fields tagged
// as inline fragments are correctly initialized only when the JSON contains
// matching keys, leaving non-matching union variants as nil.
func TestUnmarshalGraphQL_pointerInlineFragment(t *testing.T) {
	t.Parallel()

	type RecurringPricing struct {
		Interval string
		Amount   string
	}

	type UsagePricing struct {
		Terms       string
		CappedValue string
	}

	type PricingDetails struct {
		AppRecurringPricing *RecurringPricing `graphql:"... on AppRecurringPricing"`
		AppUsagePricing     *UsagePricing     `graphql:"... on AppUsagePricing"`
	}

	type query struct {
		PricingDetails PricingDetails
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"pricingDetails": {
			"interval": "EVERY_30_DAYS",
			"amount": "29.00"
		}
	}`), &got)
	if err != nil {
		t.Fatalf("%+v", err)
	}

	want := query{
		PricingDetails: PricingDetails{
			AppRecurringPricing: &RecurringPricing{Interval: "EVERY_30_DAYS", Amount: "29.00"},
			AppUsagePricing:     nil,
		},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

// TestUnmarshalGraphQL_pointerInlineFragmentWithTypename verifies that when both
// union variant structs contain a __typename field, the __typename value in the
// JSON is used to initialize only the matching pointer, leaving the rest nil.
func TestUnmarshalGraphQL_pointerInlineFragmentWithTypename(t *testing.T) {
	t.Parallel()

	type RecurringPricing struct {
		Typename *string `graphql:"__typename"`
		Interval string
		Amount   string
	}

	type UsagePricing struct {
		Typename    *string `graphql:"__typename"`
		Terms       string
		CappedValue string
	}

	type PricingDetails struct {
		AppRecurringPricing *RecurringPricing `graphql:"... on AppRecurringPricing"`
		AppUsagePricing     *UsagePricing     `graphql:"... on AppUsagePricing"`
	}

	type query struct {
		PricingDetails PricingDetails
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"pricingDetails": {
			"__typename": "AppRecurringPricing",
			"interval": "EVERY_30_DAYS",
			"amount": "29.00"
		}
	}`), &got)
	if err != nil {
		t.Fatalf("%+v", err)
	}

	typeName := "AppRecurringPricing"

	want := query{
		PricingDetails: PricingDetails{
			AppRecurringPricing: &RecurringPricing{Typename: &typeName, Interval: "EVERY_30_DAYS", Amount: "29.00"},
			AppUsagePricing:     nil,
		},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

// Issue https://github.com/shurcooL/githubv4/issues/18.
func TestUnmarshalGraphQL_arrayInsideInlineFragment(t *testing.T) {
	t.Parallel()
	/*
		query {
			search(type: ISSUE, first: 1, query: "type:pr repo:owner/name") {
				nodes {
					... on PullRequest {
						commits(last: 1) {
							nodes {
								url
							}
						}
					}
				}
			}
		}
	*/
	type query struct {
		Search struct {
			Nodes []struct {
				PullRequest struct {
					Commits struct {
						Nodes []struct {
							URL string `graphql:"url"`
						}
					} `graphql:"commits(last: 1)"`
				} `graphql:"... on PullRequest"`
			}
		} `graphql:"search(type: ISSUE, first: 1, query: \"type:pr repo:owner/name\")"`
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"search": {
			"nodes": [
				{
					"commits": {
						"nodes": [
							{
								"url": "https://example.org/commit/49e1"
							}
						]
					}
				}
			]
		}
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	var want query

	want.Search.Nodes = make([]struct {
		PullRequest struct {
			Commits struct {
				Nodes []struct {
					URL string `graphql:"url"`
				}
			} `graphql:"commits(last: 1)"`
		} `graphql:"... on PullRequest"`
	}, 1)
	want.Search.Nodes[0].PullRequest.Commits.Nodes = make([]struct {
		URL string `graphql:"url"`
	}, 1)

	want.Search.Nodes[0].PullRequest.Commits.Nodes[0].URL = "https://example.org/commit/49e1"
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_jsonRawMessage(t *testing.T) {
	t.Parallel()

	type query struct {
		JSONBlob    json.RawMessage `json:"jsonBlob"`
		JSONArray   json.RawMessage `json:"jsonArray"`
		JSONNumber  json.RawMessage `json:"jsonNumber"`
		JSONString  json.RawMessage `json:"jsonString"`
		JSONOmmited json.RawMessage `json:"jsonOmmited"`
		Number      int             `json:"number"`
		String      string          `json:"string"`
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"jsonBlob": {
			"foo": "bar"
		},
		"jsonArray": [1, "two", 3],
		"jsonNumber": 2,
		"jsonString": "json string",
		"number": 1,
		"string": "normal string"
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := query{
		JSONBlob:    []byte(`{"foo":"bar"}`),
		JSONArray:   []byte(`[1,"two",3]`),
		JSONNumber:  []byte(`2`),
		JSONString:  []byte(`"json string"`),
		JSONOmmited: nil,
		Number:      1,
		String:      "normal string",
	}

	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_jsonRawMessageInFragment(t *testing.T) {
	t.Parallel()

	type Object struct {
		Properties struct {
			ID       string
			Metadata json.RawMessage
		} `graphql:"... on Properties"`
		Value string
	}

	type query struct {
		Object         Object
		OptionalObject *Object
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"object": {
			"id": "81beda46-02c1-4641-aa7b-09cc6634c783",
			"metadata": {
				"created": "2021-05-03T21:27:28+00:00"
			},
			"value": "object value 1"
		},
		"optionalObject": {
			"id": "6f8af214-f307-4d4d-89d3-965d8b79e3bf",
			"metadata": {
				"created": "2021-05-03T21:27:28+00:00",
				"deleted": "2021-05-04T21:27:28+00:00"
			},
			"value": "object value 2"
		}
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	var want query

	want.Object = Object{
		Properties: struct {
			ID       string
			Metadata json.RawMessage
		}{
			ID:       "81beda46-02c1-4641-aa7b-09cc6634c783",
			Metadata: []byte(`{"created":"2021-05-03T21:27:28+00:00"}`),
		},
		Value: "object value 1",
	}
	want.OptionalObject = &Object{
		Properties: struct {
			ID       string
			Metadata json.RawMessage
		}{
			ID:       "6f8af214-f307-4d4d-89d3-965d8b79e3bf",
			Metadata: []byte(`{"created":"2021-05-03T21:27:28+00:00","deleted":"2021-05-04T21:27:28+00:00"}`),
		},
		Value: "object value 2",
	}

	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGraphQL_map(t *testing.T) {
	t.Parallel()

	type query struct {
		Outputs map[string]any
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
			"outputs":{
                                 "vpc":"1",
                                 "worker_role_arn":"2"
        	}
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := query{
		map[string]any{
			"vpc":             "1",
			"worker_role_arn": "2",
		},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

type Number int64

const (
	NumberOne Number = 1
	NumberTwo Number = 2
)

func (n *Number) UnmarshalGQL(v any) error {
	str, ok := v.(string)
	if !ok {
		return fmt.Errorf("enums must be strings")
	}

	switch str {
	case "ONE":
		*n = NumberOne
	case "TWO":
		*n = NumberTwo
	default:
		return fmt.Errorf("Number not found Type: %d", n)
	}

	return nil
}

func TestUnmarshalGQL(t *testing.T) {
	t.Parallel()

	type query struct {
		Enum Number
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"enum": "ONE"
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := query{
		Enum: NumberOne,
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGQL_array(t *testing.T) {
	t.Parallel()

	type query struct {
		Enums []Number
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"enums": ["ONE", "TWO"]
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := query{
		Enums: []Number{NumberOne, NumberTwo},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGQL_pointer(t *testing.T) {
	t.Parallel()

	type query struct {
		Enum *Number
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"enum": "ONE"
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	v := NumberOne

	want := query{
		Enum: &v,
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGQL_pointerArray(t *testing.T) {
	t.Parallel()

	type query struct {
		Enums []*Number
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"enums": ["ONE", "TWO"]
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	one := NumberOne
	two := NumberTwo

	want := query{
		Enums: []*Number{&one, &two},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestUnmarshalGQL_pointerArrayReset(t *testing.T) {
	t.Parallel()

	got := []*Number{new(Number)}

	err := graphqljson.UnmarshalData([]byte(`["TWO"]`), &got)
	if err != nil {
		t.Fatal(err)
	}

	want := []*Number{new(Number)}

	*want[0] = NumberTwo
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

// TestUnmarshalGraphQL_nestedFragmentSpread_simple tests issue #291:
// A fragment definition that spreads another fragment with scalar fields only.
func TestUnmarshalGraphQL_nestedFragmentSpread_simple(t *testing.T) {
	t.Parallel()

	// Simulates generated code after fix: flat fields (merged from NameFrag)
	type PersonBasic struct {
		Name    string `json:"name" graphql:"name"`
		Address string `json:"address" graphql:"address"`
	}

	type query struct {
		Person PersonBasic
	}

	var got query
	err := graphqljson.UnmarshalData([]byte(`{
		"person": {
			"name": "Alice",
			"address": "123 Main St"
		}
	}`), &got)
	if err != nil {
		t.Fatalf("simple nested fragment spread: %v", err)
	}

	want := query{
		Person: PersonBasic{Name: "Alice", Address: "123 Main St"},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Errorf("mismatch:\n%s", diff)
	}
}

// TestUnmarshalGraphQL_nestedFragmentSpread_multipleWithOverlap tests issue #291:
// Multiple fragment spreads with overlapping fields, merged into flat struct.
func TestUnmarshalGraphQL_nestedFragmentSpread_multipleWithOverlap(t *testing.T) {
	t.Parallel()

	// FragA has {name}, FragB has {name, age}, merged into {address, age, name}
	type MergedFrag struct {
		Address string `json:"address" graphql:"address"`
		Age     int    `json:"age" graphql:"age"`
		Name    string `json:"name" graphql:"name"`
	}

	type query struct {
		Person MergedFrag
	}

	var got query
	err := graphqljson.UnmarshalData([]byte(`{
		"person": {
			"name": "Bob",
			"age": 30,
			"address": "456 Oak Ave"
		}
	}`), &got)
	if err != nil {
		t.Fatalf("multiple fragment spreads with overlap: %v", err)
	}

	want := query{
		Person: MergedFrag{Address: "456 Oak Ave", Age: 30, Name: "Bob"},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Errorf("mismatch:\n%s", diff)
	}
}

// TestUnmarshalGraphQL_nestedFragmentSpread_nestedObjectMerge tests issue #291:
// Fragment spreads where a nested object field gets merged with different types.
func TestUnmarshalGraphQL_nestedFragmentSpread_nestedObjectMerge(t *testing.T) {
	t.Parallel()

	// ProfileBioFrag selects profile{bio}, FullProfile adds profile{avatar}
	// After merge: profile has both bio and avatar
	type FullProfileProfile struct {
		Avatar string `json:"avatar" graphql:"avatar"`
		Bio    string `json:"bio" graphql:"bio"`
	}

	type FullProfile struct {
		Profile FullProfileProfile `json:"profile" graphql:"profile"`
	}

	type query struct {
		Person FullProfile
	}

	var got query
	err := graphqljson.UnmarshalData([]byte(`{
		"person": {
			"profile": {
				"bio": "Developer",
				"avatar": "https://example.com/avatar.png"
			}
		}
	}`), &got)
	if err != nil {
		t.Fatalf("nested object merge: %v", err)
	}

	want := query{
		Person: FullProfile{
			Profile: FullProfileProfile{
				Avatar: "https://example.com/avatar.png",
				Bio:    "Developer",
			},
		},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Errorf("mismatch:\n%s", diff)
	}
}

// TestUnmarshalGraphQL_nestedFragmentSpread_multiLevel tests issue #291:
// Three levels of nesting: FragA -> FragB -> FragC, all flattened.
func TestUnmarshalGraphQL_nestedFragmentSpread_multiLevel(t *testing.T) {
	t.Parallel()

	// FragC{name} -> FragB{name,address} -> FragA{name,address,age}
	type FragA struct {
		Address string `json:"address" graphql:"address"`
		Age     int    `json:"age" graphql:"age"`
		Name    string `json:"name" graphql:"name"`
	}

	type query struct {
		Person FragA
	}

	var got query
	err := graphqljson.UnmarshalData([]byte(`{
		"person": {
			"name": "Charlie",
			"address": "789 Pine Rd",
			"age": 25
		}
	}`), &got)
	if err != nil {
		t.Fatalf("multi-level nested fragment: %v", err)
	}

	want := query{
		Person: FragA{Address: "789 Pine Rd", Age: 25, Name: "Charlie"},
	}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Errorf("mismatch:\n%s", diff)
	}
}

func TestUnmarshalData_trailingInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		data    string
		wantErr string
	}{
		{
			name:    "trailing token",
			data:    `{"name": "Luke"} 2`,
			wantErr: "invalid token '2' after top-level value",
		},
		{
			name:    "trailing malformed input",
			data:    `{"name": "Luke"} }`,
			wantErr: "invalid character '}'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got struct{ Name string }

			err := graphqljson.UnmarshalData([]byte(tt.data), &got)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

// TestUnmarshalGraphQL_typenameNull verifies that a null __typename does not
// desynchronize the token stream: the following fields must still be decoded.
func TestUnmarshalGraphQL_typenameNull(t *testing.T) {
	t.Parallel()

	type query struct {
		Node struct {
			Typename *string `graphql:"__typename"`
			Name     string  `graphql:"name"`
			ID       string  `graphql:"id"`
		} `graphql:"node"`
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"node": {
			"__typename": null,
			"name": "Luke Skywalker",
			"id": "1"
		}
	}`), &got)
	if err != nil {
		t.Fatal(err)
	}

	var want query

	want.Node.Name = "Luke Skywalker"
	want.Node.ID = "1"

	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

// The structs below are shaped like the inline fragments gqlgenc generates for
//
//	interface Node { id: ID! }
//	type Image implements Node { id: ID! filename: String! }
//	type Video implements Node { id: ID! filename: String! duration: Int! }
//
// Each inline fragment carries the object types that satisfy its type condition.
type imageFragment struct {
	Filename string `json:"filename" graphql:"filename"`
}

type videoFragment struct {
	Filename string `json:"filename" graphql:"filename"`
	Duration int    `json:"duration" graphql:"duration"`
}

type nodeFragment struct {
	ID string `json:"id" graphql:"id"`
}

// TestUnmarshalGraphQL_possibleTypesValueFragments verifies that __typename selects the
// value-typed inline fragments to fill, wherever it appears in the object.
func TestUnmarshalGraphQL_possibleTypesValueFragments(t *testing.T) {
	t.Parallel()

	type file struct {
		Typename *string       `json:"__typename" graphql:"__typename"`
		Image    imageFragment `graphql:"... on Image" gqlgenc:"possibleTypes=Image"`
		Video    videoFragment `graphql:"... on Video" gqlgenc:"possibleTypes=Video"`
	}

	tests := []struct {
		name string
		data string
		want file
	}{
		{
			name: "__typename first",
			data: `{"__typename": "Image", "filename": "a.png"}`,
			want: file{Typename: new("Image"), Image: imageFragment{Filename: "a.png"}},
		},
		{
			name: "__typename last",
			data: `{"filename": "a.png", "__typename": "Image"}`,
			want: file{Typename: new("Image"), Image: imageFragment{Filename: "a.png"}},
		},
		{
			name: "no __typename fills every fragment with the field",
			data: `{"filename": "a.png"}`,
			want: file{Image: imageFragment{Filename: "a.png"}, Video: videoFragment{Filename: "a.png"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got file

			err := graphqljson.UnmarshalData([]byte(tt.data), &got)
			require.NoError(t, err)

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

// TestUnmarshalGraphQL_possibleTypesPointerFragments verifies that __typename selects the
// pointer inline fragments to allocate, wherever it appears in the object.
func TestUnmarshalGraphQL_possibleTypesPointerFragments(t *testing.T) {
	t.Parallel()

	type file struct {
		Typename *string        `json:"__typename" graphql:"__typename"`
		Image    *imageFragment `graphql:"... on Image" gqlgenc:"possibleTypes=Image"`
		Video    *videoFragment `graphql:"... on Video" gqlgenc:"possibleTypes=Video"`
	}

	tests := []struct {
		name string
		data string
		want file
	}{
		{
			name: "__typename first",
			data: `{"__typename": "Video", "filename": "b.mp4", "duration": 3}`,
			want: file{Typename: new("Video"), Video: &videoFragment{Filename: "b.mp4", Duration: 3}},
		},
		{
			name: "__typename last",
			data: `{"filename": "b.mp4", "duration": 3, "__typename": "Video"}`,
			want: file{Typename: new("Video"), Video: &videoFragment{Filename: "b.mp4", Duration: 3}},
		},
		{
			name: "no __typename allocates every fragment with the field",
			data: `{"filename": "b.mp4"}`,
			want: file{Image: &imageFragment{Filename: "b.mp4"}, Video: &videoFragment{Filename: "b.mp4"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got file

			err := graphqljson.UnmarshalData([]byte(tt.data), &got)
			require.NoError(t, err)

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

// TestUnmarshalGraphQL_possibleTypesInterfaceCondition verifies that an inline fragment on an
// interface is filled for every object type that implements it.
func TestUnmarshalGraphQL_possibleTypesInterfaceCondition(t *testing.T) {
	t.Parallel()

	type file struct {
		Typename *string        `json:"__typename" graphql:"__typename"`
		Node     *nodeFragment  `graphql:"... on Node" gqlgenc:"possibleTypes=Image,Video"`
		Image    *imageFragment `graphql:"... on Image" gqlgenc:"possibleTypes=Image"`
	}

	tests := []struct {
		name string
		data string
		want file
	}{
		{
			name: "implementing type with its own fragment",
			data: `{"__typename": "Image", "id": "1", "filename": "a.png"}`,
			want: file{Typename: new("Image"), Node: &nodeFragment{ID: "1"}, Image: &imageFragment{Filename: "a.png"}},
		},
		{
			name: "implementing type without its own fragment",
			data: `{"__typename": "Video", "id": "2"}`,
			want: file{Typename: new("Video"), Node: &nodeFragment{ID: "2"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got file

			err := graphqljson.UnmarshalData([]byte(tt.data), &got)
			require.NoError(t, err)

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

// TestUnmarshalGraphQL_possibleTypesUnknownTypename verifies that fields only an inline
// fragment ruled out by __typename has are skipped rather than rejected. This happens when the
// server knows an implementation of an interface that the client schema does not.
func TestUnmarshalGraphQL_possibleTypesUnknownTypename(t *testing.T) {
	t.Parallel()

	type owner struct {
		Name string `json:"name" graphql:"name"`
	}

	type ownedNodeFragment struct {
		ID    string `json:"id" graphql:"id"`
		Owner owner  `json:"owner" graphql:"owner"`
	}

	type file struct {
		Typename *string            `json:"__typename" graphql:"__typename"`
		Node     *ownedNodeFragment `graphql:"... on Node" gqlgenc:"possibleTypes=Image,Video"`
	}

	var got file

	err := graphqljson.UnmarshalData([]byte(`{
		"__typename": "Audio",
		"id": "3",
		"owner": {"name": "Luke"}
	}`), &got)
	require.NoError(t, err)

	want := file{Typename: new("Audio")}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}

// TestUnmarshalGraphQL_possibleTypesList verifies that each element of a list is matched
// against its own __typename.
func TestUnmarshalGraphQL_possibleTypesList(t *testing.T) {
	t.Parallel()

	type file struct {
		Typename *string       `json:"__typename" graphql:"__typename"`
		Image    imageFragment `graphql:"... on Image" gqlgenc:"possibleTypes=Image"`
		Video    videoFragment `graphql:"... on Video" gqlgenc:"possibleTypes=Video"`
	}

	type query struct {
		Files []file `json:"files" graphql:"files"`
	}

	var got query

	err := graphqljson.UnmarshalData([]byte(`{
		"files": [
			{"__typename": "Image", "filename": "a.png"},
			{"filename": "b.mp4", "duration": 3, "__typename": "Video"}
		]
	}`), &got)
	require.NoError(t, err)

	want := query{Files: []file{
		{Typename: new("Image"), Image: imageFragment{Filename: "a.png"}},
		{Typename: new("Video"), Video: videoFragment{Filename: "b.mp4", Duration: 3}},
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}

// TestUnmarshalData_pointerToSlice verifies that a JSON array is decoded into a pointer to
// a slice, as encoding/json does.
func TestUnmarshalData_pointerToSlice(t *testing.T) {
	t.Parallel()

	type item struct {
		Name string `graphql:"name"`
	}

	type query struct {
		Tags   *[]string   `graphql:"tags"`
		Items  *[]item     `graphql:"items"`
		Matrix []*[]string `graphql:"matrix"`
	}

	tests := []struct {
		name    string
		data    string
		initial query
		want    query
	}{
		{
			name: "an array is stored behind a new pointer",
			data: `{"tags":["a","b"],"items":[{"name":"x"}]}`,
			want: query{Tags: &[]string{"a", "b"}, Items: &[]item{{Name: "x"}}},
		},
		{
			name: "an empty array is an empty slice, not a nil pointer",
			data: `{"tags":[],"items":[]}`,
			want: query{Tags: &[]string{}, Items: &[]item{}},
		},
		{
			name: "null is a nil pointer",
			data: `{"tags":null,"items":null}`,
			want: query{},
		},
		{
			name:    "null resets a pointer that was set",
			data:    `{"tags":null}`,
			initial: query{Tags: &[]string{"old"}},
			want:    query{},
		},
		{
			name:    "an array replaces the slice a pointer already has",
			data:    `{"tags":["new"]}`,
			initial: query{Tags: &[]string{"old", "older"}},
			want:    query{Tags: &[]string{"new"}},
		},
		{
			name: "every element of a list gets a pointer of its own",
			data: `{"matrix":[["a"],[],null,["b","c"]]}`,
			want: query{Matrix: []*[]string{{"a"}, {}, nil, {"b", "c"}}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := tt.initial

			err := graphqljson.UnmarshalData(json.RawMessage(tt.data), &got)
			require.NoError(t, err)

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

// TestUnmarshalData_arrayIntoPointerToStruct verifies that a JSON array is still rejected
// by a pointer to anything but a slice, and that the pointer is not allocated.
func TestUnmarshalData_arrayIntoPointerToStruct(t *testing.T) {
	t.Parallel()

	type item struct {
		Name string `graphql:"name"`
	}

	var got struct {
		Item *item `graphql:"item"`
	}

	err := graphqljson.UnmarshalData(json.RawMessage(`{"item":[{"name":"x"}]}`), &got)
	require.Error(t, err)
	require.Nil(t, got.Item)
}

// wholeValueScalar is a custom scalar that records what UnmarshalGQL received.
type wholeValueScalar struct {
	Received any
}

// UnmarshalGQL implements graphql.Unmarshaler.
//
// Arguments:
//   - v: the decoded JSON value
//
// Returns:
//   - error: non-nil if v is an object with the key "reject"
//
// Preconditions:
//   - none
//
// Postconditions:
//   - s.Received is v unless an error is returned
func (s *wholeValueScalar) UnmarshalGQL(v any) error {
	if object, ok := v.(map[string]any); ok {
		if _, rejected := object["reject"]; rejected {
			return fmt.Errorf("rejected %v", v)
		}
	}

	s.Received = v

	return nil
}

// TestUnmarshalData_wholeValues verifies that an object or an array is read as
// one value wherever the Go type takes a whole value: as a field, behind a
// pointer, and as an element of a list.
func TestUnmarshalData_wholeValues(t *testing.T) {
	t.Parallel()

	type query struct {
		Raw            json.RawMessage    `graphql:"raw"`
		RawPointer     *json.RawMessage   `graphql:"rawPointer"`
		RawList        []json.RawMessage  `graphql:"rawList"`
		Map            map[string]any     `graphql:"map"`
		MapPointer     *map[string]any    `graphql:"mapPointer"`
		MapList        []map[string]any   `graphql:"mapList"`
		StringMap      map[string]string  `graphql:"stringMap"`
		Any            any                `graphql:"any"`
		AnyList        []any              `graphql:"anyList"`
		Scalar         wholeValueScalar   `graphql:"scalar"`
		ScalarPointer  *wholeValueScalar  `graphql:"scalarPointer"`
		ScalarList     []wholeValueScalar `graphql:"scalarList"`
		NextFieldAfter string             `graphql:"nextFieldAfter"`
	}

	rawMessage := func(text string) *json.RawMessage {
		raw := json.RawMessage(text)

		return &raw
	}

	tests := []struct {
		name    string
		data    string
		initial query
		want    query
	}{
		{
			name: "a raw message behind a pointer",
			data: `{"rawPointer":{"k":1},"nextFieldAfter":"x"}`,
			want: query{RawPointer: rawMessage(`{"k":1}`), NextFieldAfter: "x"},
		},
		{
			name:    "a null for a raw message behind a pointer is a nil pointer",
			data:    `{"rawPointer":null}`,
			initial: query{RawPointer: rawMessage(`1`)},
			want:    query{},
		},
		{
			name: "a null for a raw message keeps the text null",
			data: `{"raw":null}`,
			want: query{Raw: json.RawMessage(`null`)},
		},
		{
			name: "a list of raw messages",
			data: `{"rawList":[{"k":1},[2],3,"s",null],"nextFieldAfter":"x"}`,
			want: query{
				RawList: []json.RawMessage{
					json.RawMessage(`{"k":1}`), json.RawMessage(`[2]`), json.RawMessage(`3`), json.RawMessage(`"s"`), json.RawMessage(`null`),
				},
				NextFieldAfter: "x",
			},
		},
		{
			name: "a map behind a pointer",
			data: `{"mapPointer":{"k":"v"},"nextFieldAfter":"x"}`,
			want: query{MapPointer: &map[string]any{"k": "v"}, NextFieldAfter: "x"},
		},
		{
			name:    "a null for a map behind a pointer is a nil pointer",
			data:    `{"mapPointer":null}`,
			initial: query{MapPointer: &map[string]any{"old": true}},
			want:    query{},
		},
		{
			name: "a list of maps",
			data: `{"mapList":[{"k":"v"},{},null],"nextFieldAfter":"x"}`,
			want: query{MapList: []map[string]any{{"k": "v"}, {}, nil}, NextFieldAfter: "x"},
		},
		{
			name: "a map of another element type",
			data: `{"stringMap":{"k":"v"}}`,
			want: query{StringMap: map[string]string{"k": "v"}},
		},
		{
			name: "an object for any",
			data: `{"any":{"k":{"nested":[1,"s"]}},"nextFieldAfter":"x"}`,
			want: query{Any: map[string]any{"k": map[string]any{"nested": []any{float64(1), "s"}}}, NextFieldAfter: "x"},
		},
		{
			name: "an empty object for any",
			data: `{"any":{}}`,
			want: query{Any: map[string]any{}},
		},
		{
			name: "an array for any",
			data: `{"any":[1,{"k":"v"}],"nextFieldAfter":"x"}`,
			want: query{Any: []any{float64(1), map[string]any{"k": "v"}}, NextFieldAfter: "x"},
		},
		{
			name: "an empty array for any",
			data: `{"any":[]}`,
			want: query{Any: []any{}},
		},
		{
			name: "a scalar for any",
			data: `{"any":1}`,
			want: query{Any: float64(1)},
		},
		{
			name:    "a null for any",
			data:    `{"any":null}`,
			initial: query{Any: "old"},
			want:    query{},
		},
		{
			name: "a list of any",
			data: `{"anyList":[1,{"k":"v"},[2],null],"nextFieldAfter":"x"}`,
			want: query{AnyList: []any{float64(1), map[string]any{"k": "v"}, []any{float64(2)}, nil}, NextFieldAfter: "x"},
		},
		{
			name: "an object for a type with UnmarshalGQL",
			data: `{"scalar":{"k":1},"nextFieldAfter":"x"}`,
			want: query{Scalar: wholeValueScalar{Received: map[string]any{"k": json.Number("1")}}, NextFieldAfter: "x"},
		},
		{
			name: "an empty object for a type with UnmarshalGQL",
			data: `{"scalar":{}}`,
			want: query{Scalar: wholeValueScalar{Received: map[string]any{}}},
		},
		{
			name: "an array for a type with UnmarshalGQL",
			data: `{"scalar":[1,"s"],"nextFieldAfter":"x"}`,
			want: query{Scalar: wholeValueScalar{Received: []any{json.Number("1"), "s"}}, NextFieldAfter: "x"},
		},
		{
			name: "a scalar for a type with UnmarshalGQL",
			data: `{"scalar":1}`,
			want: query{Scalar: wholeValueScalar{Received: json.Number("1")}},
		},
		{
			name: "an object for a type with UnmarshalGQL behind a pointer",
			data: `{"scalarPointer":{"k":"v"},"nextFieldAfter":"x"}`,
			want: query{ScalarPointer: &wholeValueScalar{Received: map[string]any{"k": "v"}}, NextFieldAfter: "x"},
		},
		{
			name:    "a null for a type with UnmarshalGQL behind a pointer is a nil pointer",
			data:    `{"scalarPointer":null}`,
			initial: query{ScalarPointer: &wholeValueScalar{Received: "old"}},
			want:    query{},
		},
		{
			name: "a list of a type with UnmarshalGQL",
			data: `{"scalarList":[{"k":"v"},[1],"s"],"nextFieldAfter":"x"}`,
			want: query{
				ScalarList: []wholeValueScalar{
					{Received: map[string]any{"k": "v"}}, {Received: []any{json.Number("1")}}, {Received: "s"},
				},
				NextFieldAfter: "x",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := tt.initial

			err := graphqljson.UnmarshalData(json.RawMessage(tt.data), &got)
			require.NoError(t, err)

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

// TestUnmarshalData_wholeValueInFragment verifies that a whole value is stored
// in every fragment that has the field.
func TestUnmarshalData_wholeValueInFragment(t *testing.T) {
	t.Parallel()

	type metadataFragment struct {
		Metadata any `graphql:"metadata"`
	}

	var got struct {
		metadataFragment `graphql:"... on Node"`

		Metadata []map[string]any `graphql:"metadata"`
	}

	err := graphqljson.UnmarshalData(json.RawMessage(`{"metadata":[{"k":"v"}]}`), &got)
	require.NoError(t, err)
	require.Equal(t, []map[string]any{{"k": "v"}}, got.Metadata)
	require.Equal(t, []any{map[string]any{"k": "v"}}, got.metadataFragment.Metadata)
}

// TestUnmarshalData_wholeValueErrors verifies the errors of a value read whole.
func TestUnmarshalData_wholeValueErrors(t *testing.T) {
	t.Parallel()

	type query struct {
		Map     map[string]any   `graphql:"map"`
		MapList []map[string]any `graphql:"mapList"`
		Any     any              `graphql:"any"`
		Scalar  wholeValueScalar `graphql:"scalar"`
	}

	tests := []struct {
		name string
		data string
	}{
		{name: "an array for a map", data: `{"map":[1]}`},
		{name: "a scalar for a map", data: `{"map":1}`},
		{name: "a scalar for an element of a list of maps", data: `{"mapList":[1]}`},
		{name: "an object that ends early", data: `{"any":{"k":`},
		{name: "an array that ends early", data: `{"mapList":[{"k":1}`},
		{name: "an array without a comma", data: `{"mapList":[{} {}]}`},
		{name: "an object UnmarshalGQL rejects", data: `{"scalar":{"reject":true}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got query

			err := graphqljson.UnmarshalData(json.RawMessage(tt.data), &got)
			require.Error(t, err)
		})
	}
}

// TestUnmarshalData_containerOfAnotherKind verifies that an object or an array
// is rejected by a Go value that cannot hold it, also when it is empty, and
// that the Go value keeps what it held.
func TestUnmarshalData_containerOfAnotherKind(t *testing.T) {
	t.Parallel()

	type item struct {
		Name string `graphql:"name"`
	}

	type query struct {
		String        string   `graphql:"string"`
		StringPointer *string  `graphql:"stringPointer"`
		Int           int      `graphql:"int"`
		Item          item     `graphql:"item"`
		ItemPointer   *item    `graphql:"itemPointer"`
		Strings       []string `graphql:"strings"`
		Items         []item   `graphql:"items"`
	}

	tests := []struct {
		name      string
		data      string
		wantError string
	}{
		{name: "an empty object for a string", data: `{"string":{}}`, wantError: "cannot unmarshal object into Go value of type string"},
		{name: "an object for a string", data: `{"string":{"name":"x"}}`, wantError: "cannot unmarshal object into Go value of type string"},
		{name: "an empty object for a pointer to a string", data: `{"stringPointer":{}}`, wantError: "cannot unmarshal object into Go value of type *string"},
		{name: "an empty object for an int", data: `{"int":{}}`, wantError: "cannot unmarshal object into Go value of type int"},
		{name: "an empty object for a slice", data: `{"strings":{}}`, wantError: "cannot unmarshal object into Go value of type []string"},
		{name: "an empty object for an element of a slice of strings", data: `{"strings":[{}]}`, wantError: "cannot unmarshal object into Go value of type string"},
		{name: "an empty array for a string", data: `{"string":[]}`, wantError: "cannot unmarshal array into Go value of type string"},
		{name: "an array for a string", data: `{"string":["x"]}`, wantError: "cannot unmarshal array into Go value of type string"},
		{name: "an empty array for a pointer to a string", data: `{"stringPointer":[]}`, wantError: "cannot unmarshal array into Go value of type *string"},
		{name: "an empty array for a struct", data: `{"item":[]}`, wantError: "cannot unmarshal array into Go value of type graphqljson_test.item"},
		{name: "an empty array for a pointer to a struct", data: `{"itemPointer":[]}`, wantError: "cannot unmarshal array into Go value of type *graphqljson_test.item"},
		{name: "an empty array for an element of a slice of strings", data: `{"strings":[[]]}`, wantError: "cannot unmarshal array into Go value of type string"},
		{name: "an empty array for an element of a slice of structs", data: `{"items":[[]]}`, wantError: "cannot unmarshal array into Go value of type graphqljson_test.item"},
		{name: "an empty array at the top level", data: `[]`, wantError: "cannot unmarshal array into Go value of type graphqljson_test.query"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			old := "old"
			got := query{String: "old", StringPointer: &old, Int: 1, Strings: []string{"old"}}

			err := graphqljson.UnmarshalData(json.RawMessage(tt.data), &got)
			require.ErrorContains(t, err, tt.wantError)

			require.Equal(t, "old", got.String)
			require.Equal(t, &old, got.StringPointer)
			require.Equal(t, 1, got.Int)
			require.Nil(t, got.ItemPointer)
		})
	}
}

// TestUnmarshalData_malformedInput verifies that input that is not complete, valid JSON
// is an error instead of a partly filled value returned as a success.
func TestUnmarshalData_malformedInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		data    string
		wantErr string
	}{
		{name: "empty input", data: ``, wantErr: "unexpected end of JSON input"},
		{name: "an object that is not closed", data: `{"name": "Luke"`, wantErr: "unexpected end of JSON input"},
		{name: "a key without a value", data: `{"name":`, wantErr: "unexpected end of JSON input"},
		{name: "an array that is not closed", data: `{"tags": ["a"`, wantErr: "unexpected end of JSON input"},
		{name: "a nested object that is not closed", data: `{"friend": {"name": "Leia"`, wantErr: "unexpected end of JSON input"},
		{name: "a string that is not closed", data: `{"name": "Lu`, wantErr: "unexpected EOF"},
		{name: "a value that is not JSON", data: `{"name": Luke}`, wantErr: "invalid character 'L'"},
		{name: "a key that is not a string", data: `{1: "Luke"}`, wantErr: "object member name must be a string"},
		{name: "a missing comma", data: `{"name": "Luke" "tags": []}`, wantErr: "invalid character '\"'"},
		{name: "input that is not JSON at all", data: `<html>`, wantErr: "invalid character '<'"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got struct {
				Name   string   `graphql:"name"`
				Tags   []string `graphql:"tags"`
				Friend struct {
					Name string `graphql:"name"`
				} `graphql:"friend"`
			}

			err := graphqljson.UnmarshalData([]byte(tt.data), &got)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

// TestUnmarshalData_nonPointer verifies that a destination that is not a pointer is an
// error instead of a panic.
func TestUnmarshalData_nonPointer(t *testing.T) {
	t.Parallel()

	var got struct {
		Name string `graphql:"name"`
	}

	err := graphqljson.UnmarshalData([]byte(`{"name": "Luke"}`), got)
	require.ErrorContains(t, err, "cannot decode into non-pointer")
}
