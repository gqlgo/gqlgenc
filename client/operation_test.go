package client

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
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
func withHeader(h http.Header) HTTPOption {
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
		ID     string            `json:"id"`
		Size   *int              `json:"size"`
		Roles  []string          `json:"roles"`
		Filter map[string]string `json:"filter"`
	}

	getUser := Operation[Query, getUserVars, user]{
		Name:     "GetUser",
		Document: "query GetUser($id: ID!) { user(id: $id) { name } }",
	}

	nilAsNull := MarshalOptions(json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true))

	// rolesCount encodes a []string as its length, standing in for a marshaler the caller passes.
	rolesCount := MarshalOptions(json.WithMarshalers(json.MarshalToFunc(func(enc *jsontext.Encoder, roles []string) error {
		return enc.WriteToken(jsontext.Int(int64(len(roles))))
	})))

	type args struct {
		op            Operation[Query, getUserVars, user]
		vars          getUserVars
		respBody      string
		clientOptions []Option
		options       []Option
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
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null,"roles":[],"filter":{}},"operationName":"GetUser"}`,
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
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null,"roles":[],"filter":{}},"operationName":"GetUser"}`,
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
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null,"roles":[],"filter":{}},"operationName":"GetUser"}`,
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
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null,"roles":[],"filter":{}},"operationName":"GetUser"}`,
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
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null,"roles":[],"filter":{}},"operationName":"GetUser"}`,
				header: http.Header{
					"Content-Type": []string{"application/json;charset=utf-8"},
					"Accept":       []string{"application/graphql-response+json;charset=utf-8", "application/json;charset=utf-8"},
				},
				user: &user{Name: "John Doe"},
			},
		},
		{
			// MarshalOptions passed to NewClient apply to every call: nil slices and maps are sent as null, as v0 did
			name: "MarshalOptions passed to NewClient send nil slices and maps as null",
			args: args{
				op:            getUser,
				vars:          getUserVars{ID: "1"},
				respBody:      `{"data":{"name":"John Doe"}}`,
				clientOptions: []Option{nilAsNull},
			},
			want: want{
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null,"roles":null,"filter":null},"operationName":"GetUser"}`,
				user:        &user{Name: "John Doe"},
			},
		},
		{
			// MarshalOptions passed to a call apply on top of the client's, and a later option of the same kind wins
			name: "MarshalOptions passed to Post override those of the client",
			args: args{
				op:            getUser,
				vars:          getUserVars{ID: "1"},
				respBody:      `{"data":{"name":"John Doe"}}`,
				clientOptions: []Option{nilAsNull},
				options:       []Option{MarshalOptions(json.FormatNilSliceAsNull(false))},
			},
			want: want{
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null,"roles":[],"filter":null},"operationName":"GetUser"}`,
				user:        &user{Name: "John Doe"},
			},
		},
		{
			// Marshalers the caller passes with json.WithMarshalers are used for the types they handle
			name: "marshalers passed with MarshalOptions encode the variables",
			args: args{
				op:       getUser,
				vars:     getUserVars{ID: "1", Roles: []string{"admin", "editor"}},
				respBody: `{"data":{"name":"John Doe"}}`,
				options:  []Option{rolesCount},
			},
			want: want{
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null,"roles":2,"filter":{}},"operationName":"GetUser"}`,
				user:        &user{Name: "John Doe"},
			},
		},
		{
			// A nil Option and a nil HTTPOption are ignored instead of panicking
			name: "ignores a nil Option and a nil HTTPOption",
			args: args{
				op:            getUser,
				vars:          getUserVars{ID: "1"},
				respBody:      `{"data":{"name":"John Doe"}}`,
				clientOptions: []Option{nil, HTTPOption(nil)},
				options:       []Option{nil, HTTPOption(nil)},
			},
			want: want{
				requestBody: `{"query":"query GetUser($id: ID!) { user(id: $id) { name } }","variables":{"id":"1","size":null,"roles":[],"filter":{}},"operationName":"GetUser"}`,
				user:        &user{Name: "John Doe"},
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

			clientOptions := append([]Option{HTTPOption(clientopt.WithRoundTripper(func(http.RoundTripper) http.RoundTripper { return rt }))}, tt.args.clientOptions...)
			c := NewClient("https://example.com/graphql", clientOptions...)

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
		c := NewClient("https://example.com/graphql", HTTPOption(clientopt.WithRoundTripper(func(http.RoundTripper) http.RoundTripper { return rt })))

		if _, err := c.Post(t.Context(), op, vars{}); err == nil {
			t.Error("no error was returned for a transport error")
		}
	})
}
