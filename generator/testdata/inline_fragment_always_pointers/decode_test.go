package inline_fragment_always_pointers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gqlgo/gqlgenc/clientv2"
	generated "github.com/gqlgo/gqlgenc/generator/testdata/inline_fragment_always_pointers/expected"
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

// TestDecode_onlyTheMatchingInlineFragmentIsAllocated verifies that the inline fragment
// that does not match __typename stays nil, also when it selects a field of the response.
func TestDecode_onlyTheMatchingInlineFragmentIsAllocated(t *testing.T) {
	t.Parallel()

	client := newClient(t, `{"data":{"search":{"__typename":"Video","id":"video-1","duration":90}}}`)

	res, err := client.Search(context.Background(), "gopher")
	require.NoError(t, err)

	want := generated.Search_Search{
		Typename: new("Video"),
		Video:    &generated.Search_Search_Video{ID: "video-1", Duration: 90},
	}
	require.Equal(t, want, res.Search)
	require.Nil(t, res.Search.Article)
}
