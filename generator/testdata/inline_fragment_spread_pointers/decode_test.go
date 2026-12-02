package inline_fragment_spread_pointers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gqlgo/gqlgenc/clientv2"
	generated "github.com/gqlgo/gqlgenc/generator/testdata/inline_fragment_spread_pointers/expected"
)

// newClient returns a generated client whose server always answers with response.
func newClient(t *testing.T, response string) *generated.Client {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte(response))
		require.NoError(t, err)
	}))
	t.Cleanup(server.Close)

	return generated.NewClient(http.DefaultClient, server.URL, &clientv2.Options{})
}

// TestDecode_inlineFragmentsWithSpreads verifies an inline fragment that only spreads a
// fragment, and one that mixes its own fields with a spread, for each element of a list.
func TestDecode_inlineFragmentsWithSpreads(t *testing.T) {
	t.Parallel()

	client := newClient(t, `{"data":{"search":[
		{"__typename":"Article","id":"article-1","title":"Go"},
		{"__typename":"Video","id":"video-1","duration":90}
	]}}`)

	res, err := client.Search(context.Background(), "gopher")
	require.NoError(t, err)

	want := []*generated.Search_Search{
		{Typename: new("Article"), Article: &generated.ArticleFields{ID: "article-1", Title: "Go"}},
		{Typename: new("Video"), Video: &generated.Search_Search_Video{ID: "video-1", Duration: 90}},
	}
	require.Equal(t, want, res.Search)
}

// TestDecode_aliasedFieldsWithDifferentSelections verifies that two aliases of one field
// are decoded into their own types.
func TestDecode_aliasedFieldsWithDifferentSelections(t *testing.T) {
	t.Parallel()

	client := newClient(t, `{"data":{
		"a":{"__typename":"Article","id":"article-1","title":"Go"},
		"b":{"__typename":"Video","id":"video-1","duration":90}
	}}`)

	res, err := client.GetNodes(context.Background())
	require.NoError(t, err)

	wantA := &generated.GetNodes_A{
		Typename: new("Article"),
		ID:       "article-1",
		Article:  &generated.GetNodes_A_Article{Title: "Go"},
	}
	wantB := &generated.GetNodes_B{
		Typename: new("Video"),
		ID:       "video-1",
		Video:    &generated.VideoFields{Duration: 90},
	}
	require.Equal(t, wantA, res.A)
	require.Equal(t, wantB, res.B)
}

// TestDecode_fieldSelectedDirectlyAndThroughSpread verifies that a field selected both
// directly and through a fragment spread is merged into one struct.
func TestDecode_fieldSelectedDirectlyAndThroughSpread(t *testing.T) {
	t.Parallel()

	client := newClient(t, `{"data":{"user":{"id":"user-1","profile":{"bio":"gopher","name":"Alice"}}}}`)

	res, err := client.GetUser(context.Background())
	require.NoError(t, err)

	want := &generated.GetUser_User{
		ID:      "user-1",
		Profile: &generated.GetUser_User_Profile{Bio: new("gopher"), Name: "Alice"},
	}
	require.Equal(t, want, res.User)
}
