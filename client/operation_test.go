package client

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Yamashou/gqlgenc/v3/internal/clientopt"
)

// withHeader adds static headers to a request via a RoundTripper, used to
// exercise per-call WithRoundTripper.
func withHeader(h http.Header) Option {
	return clientopt.WithRoundTripper(func(base http.RoundTripper) http.RoundTripper {
		return roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			ctx := req.Context()
			clone := req.Clone(ctx)
			for key, values := range h {
				clone.Header[http.CanonicalHeaderKey(key)] = values
			}

			resp, err := base.RoundTrip(clone)
			if err != nil {
				return nil, fmt.Errorf("with header: %w", err)
			}

			return resp, nil
		})
	})
}

func TestPost(t *testing.T) {
	t.Parallel()

	type user struct {
		Name string `json:"name"`
	}

	type getUserVars struct {
		ID   string `json:"id"`
		Size *int   `json:"size"`
	}

	type args struct {
		op       Operation[Query, getUserVars, user]
		vars     getUserVars
		respBody string
		options  []Option
	}

	type want struct {
		requestBody string
		header      http.Header
		user        *user
		err         error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Typed variables are encoded as the variables member, and the response data is decoded
			name: "runs an operation with typed variables",
			args: args{
				op: Operation[Query, getUserVars, user]{
					Name:     "GetUser",
					Document: "query GetUser($id: ID!) { user(id: $id) { name } }",
				},
				vars:     getUserVars{ID: "1"},
				respBody: `{"data":{"name":"John Doe"}}`,
			},
			want: want{
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null},"operationName":"GetUser"}`,
				user:        &user{Name: "John Doe"},
			},
		},
		{
			// A GraphQL error response is an error, but the partial data returned with it is also decoded
			name: "returns the error and the partial data on a GraphQL error",
			args: args{
				op: Operation[Query, getUserVars, user]{
					Name:     "GetUser",
					Document: "query GetUser($id: ID!) { user(id: $id) { name } }",
				},
				vars:     getUserVars{ID: "1"},
				respBody: `{"data":{"name":"Partial"},"errors":[{"message":"not found"}]}`,
			},
			want: want{
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null},"operationName":"GetUser"}`,
				user:        &user{Name: "Partial"},
				err:         cmpopts.AnyError,
			},
		},
		{
			// Per-call headers (WithRoundTripper) are added to that request
			name: "headers set with WithRoundTripper are added to the request",
			args: args{
				op: Operation[Query, getUserVars, user]{
					Name:     "GetUser",
					Document: "query GetUser($id: ID!) { user(id: $id) { name } }",
				},
				vars:     getUserVars{ID: "1"},
				respBody: `{"data":{"name":"John Doe"}}`,
				options: []Option{
					withHeader(http.Header{
						"Authorization": []string{"Bearer token"},
						"x-request-id":  []string{"req-1"},
					}),
				},
			},
			want: want{
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null},"operationName":"GetUser"}`,
				header: http.Header{
					"Content-Type":  []string{"application/json;charset=utf-8"},
					"Accept":        []string{"application/graphql-response+json;charset=utf-8", "application/json;charset=utf-8"},
					"Authorization": []string{"Bearer token"},
					"X-Request-Id":  []string{"req-1"},
				},
				user: &user{Name: "John Doe"},
			},
		},
		{
			// Giving the same key overrides a default header key by key
			name: "WithRoundTripper can override the default Content-Type per key",
			args: args{
				op: Operation[Query, getUserVars, user]{
					Name:     "GetUser",
					Document: "query GetUser($id: ID!) { user(id: $id) { name } }",
				},
				vars:     getUserVars{ID: "1"},
				respBody: `{"data":{"name":"John Doe"}}`,
				options: []Option{
					withHeader(http.Header{
						"Content-Type": []string{"application/json"},
					}),
				},
			},
			want: want{
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null},"operationName":"GetUser"}`,
				header: http.Header{
					"Content-Type": []string{"application/json"},
					"Accept":       []string{"application/graphql-response+json;charset=utf-8", "application/json;charset=utf-8"},
				},
				user: &user{Name: "John Doe"},
			},
		},
		{
			// Without options only the default headers are sent
			name: "only the default headers are sent when no headers are set",
			args: args{
				op: Operation[Query, getUserVars, user]{
					Name:     "GetUser",
					Document: "query GetUser($id: ID!) { user(id: $id) { name } }",
				},
				vars:     getUserVars{ID: "1"},
				respBody: `{"data":{"name":"John Doe"}}`,
			},
			want: want{
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null},"operationName":"GetUser"}`,
				header: http.Header{
					"Content-Type": []string{"application/json;charset=utf-8"},
					"Accept":       []string{"application/graphql-response+json;charset=utf-8", "application/json;charset=utf-8"},
				},
				user: &user{Name: "John Doe"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var gotRequestBody []byte
			var gotHeader http.Header
			rt := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				gotHeader = req.Header
				var err error
				gotRequestBody, err = io.ReadAll(req.Body)
				if err != nil {
					return nil, fmt.Errorf("read request body: %w", err)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader([]byte(tt.args.respBody))),
					Header:     http.Header{},
				}, nil
			})

			c := NewClient("https://example.com/graphql", clientopt.WithRoundTripper(func(http.RoundTripper) http.RoundTripper { return rt }))

			got, err := c.Post(t.Context(), tt.args.op, tt.args.vars, tt.args.options...)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.requestBody, string(gotRequestBody)); diff != "" {
				t.Errorf("request body diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.user, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}

			if tt.want.header != nil {
				if diff := cmp.Diff(tt.want.header, gotHeader); diff != "" {
					t.Errorf("header diff(-want +got): %s", diff)
				}
			}
		})
	}
}

func TestPost_Errors(t *testing.T) {
	t.Parallel()

	type vars struct{}
	type res struct{}

	op := Operation[Query, vars, res]{
		Name:     "Q",
		Document: "query Q { x }",
	}

	t.Run("an error when building the request fails", func(t *testing.T) {
		t.Parallel()

		// http.NewRequestWithContext rejects an invalid endpoint, so NewRequest fails
		c := NewClient("://invalid-url")

		if _, err := c.Post(t.Context(), op, vars{}); err == nil {
			t.Error("no error was returned for an invalid endpoint")
		}
	})

	t.Run("an error when the HTTP request fails", func(t *testing.T) {
		t.Parallel()

		rt := roundTripperFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("boom")
		})
		c := NewClient("https://example.com/graphql", clientopt.WithRoundTripper(func(http.RoundTripper) http.RoundTripper { return rt }))

		if _, err := c.Post(t.Context(), op, vars{}); err == nil {
			t.Error("no error was returned for a transport error")
		}
	})
}
