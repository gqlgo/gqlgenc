package clientv2

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vektah/gqlparser/v2/gqlerror"
)

type itemResponse struct {
	Item struct {
		Name string `graphql:"name"`
	} `graphql:"item"`
}

const itemResponseBody = `{"data":{"item":{"name":"gopher"}}}`

// gzipped compresses body with gzip.
func gzipped(t *testing.T, body string) []byte {
	t.Helper()

	var buffer bytes.Buffer

	writer := gzip.NewWriter(&buffer)
	_, err := writer.Write([]byte(body))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	return buffer.Bytes()
}

// acceptGzip asks for a gzip response itself. net/http then leaves the response
// compressed, so the client has to decompress it.
func acceptGzip(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any, next RequestInterceptorFunc) error {
	req.Header.Set("Accept-Encoding", "gzip")

	return next(ctx, req, gqlInfo, res)
}

// TestClientPost_gzipResponse verifies that a response with Content-Encoding: gzip is
// decompressed, and that a body that is not gzip is an error.
func TestClientPost_gzipResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		body    func(t *testing.T) []byte
		want    string
		wantErr string
	}{
		{
			name: "a gzip body is decompressed",
			body: func(t *testing.T) []byte {
				t.Helper()

				return gzipped(t, itemResponseBody)
			},
			want: "gopher",
		},
		{
			name: "a body that is not gzip is an error",
			body: func(*testing.T) []byte {
				return []byte(itemResponseBody)
			},
			wantErr: "gzip decode failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := tt.body(t)

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Encoding", "gzip")
				_, _ = w.Write(body)
			}))
			t.Cleanup(server.Close)

			var res itemResponse

			client := NewClient(server.Client(), server.URL, nil, acceptGzip)

			err := client.Post(context.Background(), "Item", "query Item { item { name } }", &res, nil)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			require.Equal(t, tt.want, res.Item.Name)
		})
	}
}

// TestClientPost_requestFailed verifies that an error of the HTTP client is returned,
// wrapped so that it can still be inspected.
func TestClientPost_requestFailed(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()

	var res itemResponse

	client := NewClient(http.DefaultClient, server.URL, nil)

	err := client.Post(context.Background(), "Item", "query Item { item { name } }", &res, nil)
	require.ErrorContains(t, err, "request failed")

	var errorResponse *ErrorResponse

	require.NotErrorAs(t, err, &errorResponse, "a request that got no response is not an ErrorResponse")
}

// TestClientPost_customDo verifies that CustomDo replaces the HTTP round trip: it gets
// the built request after the interceptors, and the HTTP client is not used.
func TestClientPost_customDo(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the HTTP client must not be used when CustomDo is set")
	}))
	t.Cleanup(server.Close)

	client := NewClient(server.Client(), server.URL, nil, func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any, next RequestInterceptorFunc) error {
		req.Header.Set("X-Interceptor", "ran")

		return next(ctx, req, gqlInfo, res)
	})

	var (
		gotOperationName string
		gotHeader        string
	)

	client.CustomDo = func(_ context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any) error {
		gotOperationName = gqlInfo.Request.OperationName
		gotHeader = req.Header.Get("X-Interceptor")

		response, ok := res.(*itemResponse)
		if !ok {
			return fmt.Errorf("unexpected response type %T", res)
		}

		response.Item.Name = "from CustomDo"

		return nil
	}

	var res itemResponse

	err := client.Post(context.Background(), "Item", "query Item { item { name } }", &res, nil)
	require.NoError(t, err)
	require.Equal(t, "Item", gotOperationName)
	require.Equal(t, "ran", gotHeader)
	require.Equal(t, "from CustomDo", res.Item.Name)
}

// TestNewClientWithUnsafeRequestInterceptor verifies that the client applies the options,
// and runs the interceptors of the client before those of the call.
func TestNewClientWithUnsafeRequestInterceptor(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(itemResponseBody))
	}))
	t.Cleanup(server.Close)

	var order []string

	record := func(name string) RequestInterceptor {
		return func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any, next RequestInterceptorFunc) error {
			order = append(order, name)

			return next(ctx, req, gqlInfo, res)
		}
	}

	options := &Options{ParseDataAlongWithErrors: true, EncodeNilSliceAsEmptyArray: true}
	client := NewClientWithUnsafeRequestInterceptor(server.Client(), server.URL, options, record("client 1"), record("client 2"))

	require.True(t, client.IsUnsafeRequestInterceptor)
	require.True(t, client.ParseDataWhenErrors)
	require.True(t, client.EncodeNilSliceAsEmptyArray)

	var res itemResponse

	err := client.Post(context.Background(), "Item", "query Item { item { name } }", &res, nil, record("call"))
	require.NoError(t, err)
	require.Equal(t, "gopher", res.Item.Name)
	require.Equal(t, []string{"client 1", "client 2", "call"}, order)

	withoutOptions := NewClientWithUnsafeRequestInterceptor(server.Client(), server.URL, nil)
	require.True(t, withoutOptions.IsUnsafeRequestInterceptor)
	require.False(t, withoutOptions.ParseDataWhenErrors)
	require.False(t, withoutOptions.EncodeNilSliceAsEmptyArray)
}

// TestErrorMessages verifies the messages of the error types a caller gets from Post.
func TestErrorMessages(t *testing.T) {
	t.Parallel()

	t.Run("ErrorResponse with a network error", func(t *testing.T) {
		t.Parallel()

		err := &ErrorResponse{NetworkError: &HTTPError{Code: 500, Message: "boom"}}

		require.JSONEq(t, `{"networkErrors":{"code":500,"message":"boom"},"graphqlErrors":null}`, err.Error())
	})

	t.Run("ErrorResponse with graphql errors", func(t *testing.T) {
		t.Parallel()

		err := &ErrorResponse{GqlErrors: &gqlerror.List{{Message: "not found"}}}

		require.JSONEq(t, `{"networkErrors":null,"graphqlErrors":[{"message":"not found"}]}`, err.Error())
	})

	t.Run("GqlErrorList joins the messages", func(t *testing.T) {
		t.Parallel()

		err := &GqlErrorList{Errors: gqlerror.List{{Message: "first"}, {Message: "second"}}}

		require.Equal(t, "input: first\ninput: second\n", err.Error())
	})
}
