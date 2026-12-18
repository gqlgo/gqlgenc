package shared_fragment_in_union_members_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gqlgo/gqlgenc/clientv2"
	generated "github.com/gqlgo/gqlgenc/generator/testdata/shared_fragment_in_union_members/expected"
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

// TestDecode_fragmentsOfUnionMembersSharingAField verifies that two fragments on
// different members of a union that select the same field through the same fragment
// are decoded into one struct.
func TestDecode_fragmentsOfUnionMembersSharingAField(t *testing.T) {
	t.Parallel()

	client := newClient(t, `{"data":{"items":[
		{"meta":{"name":"The Go Programming Language"},"pages":380},
		{"meta":{"name":"Gophers"},"minutes":95}
	]}}`)

	res, err := client.ListItems(context.Background())
	require.NoError(t, err)

	want := []*generated.ListItems_Items{
		{Meta: &generated.MetaDetails{Name: "The Go Programming Language"}, Pages: 380},
		{Meta: &generated.MetaDetails{Name: "Gophers"}, Minutes: 95},
	}
	require.Equal(t, want, res.Items)

}
