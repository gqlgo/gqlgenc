package inline_fragment_possible_types_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gqlgo/gqlgenc/clientv2"
	generated "github.com/gqlgo/gqlgenc/generator/testdata/inline_fragment_possible_types/expected"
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

// TestDecode_inlineFragmentsOnInterfaces verifies that an inline fragment on an interface
// is filled for every object type that implements it, and for no other.
func TestDecode_inlineFragmentsOnInterfaces(t *testing.T) {
	t.Parallel()

	client := newClient(t, `{"data":{"files":[
		{"__typename":"Image","id":"image-1","filename":"a.png"},
		{"__typename":"Video","id":"video-1","filename":"b.mp4"},
		{"__typename":"Document","id":"document-1","title":"Spec"}
	]}}`)

	res, err := client.Files(context.Background())
	require.NoError(t, err)

	want := []*generated.Files_Files{
		{
			Typename: new("Image"),
			Node:     generated.Files_Files_Node{ID: "image-1"},
			Media:    generated.Files_Files_Media{Filename: "a.png"},
		},
		{
			Typename: new("Video"),
			Node:     generated.Files_Files_Node{ID: "video-1"},
			Media:    generated.Files_Files_Media{Filename: "b.mp4"},
		},
		{
			Typename: new("Document"),
			Node:     generated.Files_Files_Node{ID: "document-1"},
			Document: generated.Files_Files_Document{Title: "Spec"},
		},
	}
	require.Equal(t, want, res.Files)
}

// TestDecode_nestedInlineFragments verifies an inline fragment on a union that contains
// an inline fragment on one of its members.
func TestDecode_nestedInlineFragments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		response string
		want     *generated.GetNode_Node
	}{
		{
			name:     "the inner type matches",
			response: `{"data":{"node":{"__typename":"Image","width":640}}}`,
			want: &generated.GetNode_Node{
				Typename: new("Image"),
				File:     generated.GetNode_Node_File{Image: generated.GetNode_Node_File_Image{Width: 640}},
			},
		},
		{
			name:     "only the outer type matches",
			response: `{"data":{"node":{"__typename":"Video"}}}`,
			want:     &generated.GetNode_Node{Typename: new("Video")},
		},
		{
			name:     "null",
			response: `{"data":{"node":null}}`,
			want:     nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := newClient(t, tt.response)

			res, err := client.GetNode(context.Background(), "node-1")
			require.NoError(t, err)
			require.Equal(t, tt.want, res.Node)
		})
	}
}
