package inline_fragment_duplicate_fields_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gqlgo/gqlgenc/clientv2"
	generated "github.com/gqlgo/gqlgenc/generator/testdata/inline_fragment_duplicate_fields/expected"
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

// TestDecode_inlineFragmentFieldsMergedWithSpread verifies that the fields an inline
// fragment selects directly and through a fragment spread are decoded into one struct.
func TestDecode_inlineFragmentFieldsMergedWithSpread(t *testing.T) {
	t.Parallel()

	client := newClient(t, `{"data":{"search":[
		{"__typename":"Article","id":"article-1","title":"Go","author":{"name":"Alice","bio":"gopher"}},
		{"__typename":"Video","duration":90}
	]}}`)

	res, err := client.Search(context.Background(), "gopher")
	require.NoError(t, err)

	want := []*generated.Search_Search{
		{
			Typename: new("Article"),
			Article: generated.Search_Search_Article{
				ID:     "article-1",
				Title:  "Go",
				Author: &generated.Search_Search_Article_Author{Bio: new("gopher"), Name: "Alice"},
			},
		},
		{
			Typename: new("Video"),
			Video:    generated.Search_Search_Video{Duration: 90},
		},
	}
	require.Equal(t, want, res.Search)
}
