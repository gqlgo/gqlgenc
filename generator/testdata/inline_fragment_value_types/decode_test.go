package inline_fragment_value_types_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gqlgo/gqlgenc/clientv2"
	generated "github.com/gqlgo/gqlgenc/generator/testdata/inline_fragment_value_types/expected"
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

// TestDecode_onlyTheMatchingInlineFragmentIsFilled verifies that a field both inline
// fragments select is stored only in the one that matches __typename.
func TestDecode_onlyTheMatchingInlineFragmentIsFilled(t *testing.T) {
	t.Parallel()

	client := newClient(t, `{"data":{"search":{"__typename":"Video","id":"video-1","duration":90}}}`)

	res, err := client.Search(context.Background(), "gopher")
	require.NoError(t, err)

	want := generated.Search_Search{
		Typename: new("Video"),
		Video:    generated.Search_Search_Video{ID: "video-1", Duration: 90},
	}
	require.Equal(t, want, res.Search)
}
