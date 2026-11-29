package client

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/99designs/gqlgen/graphql"
)

func TestNewPostRequest(t *testing.T) {
	tests := []struct {
		name          string
		endpoint      string
		operationName string
		query         string
		variables     map[string]any
		wantErr       bool
	}{
		{
			name:          "Basic request",
			endpoint:      "http://example.com/graphql",
			operationName: "TestQuery",
			query:         "query TestQuery { test }",
			variables:     nil,
			wantErr:       false,
		},
		{
			name:          "Request with variables",
			endpoint:      "http://example.com/graphql",
			operationName: "TestQuery",
			query:         "query TestQuery($id: ID!) { test(id: $id) }",
			variables:     map[string]any{"id": "123"},
			wantErr:       false,
		},
		{
			name:          "Complex request with variables",
			endpoint:      "http://example.com/graphql",
			operationName: "TestMutation",
			query:         "mutation TestMutation($input: UserInput!) { createUser(input: $input) { id name } }",
			variables: map[string]any{
				"input": map[string]any{
					"name":  "Test User",
					"email": "test@example.com",
				},
			},
			wantErr: false,
		},
		{
			name:          "Invalid endpoint",
			endpoint:      "://invalid-url",
			operationName: "TestQuery",
			query:         "query TestQuery { test }",
			variables:     nil,
			wantErr:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			// The operation kind does not change the request, so every case uses Query
			op := Operation[Query, map[string]any, struct{}]{Name: tt.operationName, Document: tt.query}
			req, err := newPostRequest(ctx, tt.endpoint, op, tt.variables)

			if tt.wantErr {
				if err == nil {
					t.Errorf("Expected error but got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}
			if req == nil {
				t.Fatal("Expected non-nil request")
			}

			// Check the request
			if req.Method != http.MethodPost {
				t.Errorf("Expected method %s, but got %s", http.MethodPost, req.Method)
			}
			if req.URL.String() != tt.endpoint {
				t.Errorf("Expected URL %s, but got %s", tt.endpoint, req.URL.String())
			}

			// Check the headers
			if contentType := req.Header.Get("Content-Type"); contentType != "application/json;charset=utf-8" {
				t.Errorf("Expected Content-Type %s, but got %s", "application/json;charset=utf-8", contentType)
			}
			acceptValues := req.Header.Values("Accept")
			if !slices.Contains(acceptValues, "application/graphql-response+json;charset=utf-8") {
				t.Errorf("Accept header should contain application/graphql-response+json;charset=utf-8")
			}
			if !slices.Contains(acceptValues, "application/json;charset=utf-8") {
				t.Errorf("Accept header should contain application/json;charset=utf-8")
			}

			// Check the request body
			body, err := io.ReadAll(req.Body)
			if err != nil {
				t.Fatalf("Failed to read request body: %v", err)
			}

			var requestBody request
			err = json.Unmarshal(body, &requestBody)
			if err != nil {
				t.Fatalf("Failed to unmarshal request body: %v", err)
			}

			if requestBody.Query != tt.query {
				t.Errorf("Expected query %s, but got %s", tt.query, requestBody.Query)
			}
			if requestBody.OperationName != tt.operationName {
				t.Errorf("Expected operationName %s, but got %s", tt.operationName, requestBody.OperationName)
			}

			if tt.variables == nil {
				if requestBody.Variables != nil {
					t.Errorf("Expected nil variables, but got %v", requestBody.Variables)
				}
			} else {
				// Check the variables (exact match with the expected value)
				actualVariables, ok := requestBody.Variables.(map[string]any)
				if !ok {
					t.Fatalf("variables should be a map, but got %T", requestBody.Variables)
				}
				if diff := cmp.Diff(tt.variables, actualVariables); diff != "" {
					t.Errorf("variables diff(-want +got): %s", diff)
				}
			}
		})
	}
}

func TestNewGetRequest(t *testing.T) {
	t.Parallel()

	type args struct {
		operationName  string
		query          string
		variables      any
		marshalOptions []json.Options
	}

	type want struct {
		query         string
		operationName string
		variables     string
		hasVariables  bool
		err           error
	}

	// listVars has a nil slice and a nil map, and a nil slice inside an Omittable
	type listVars struct {
		IDs    []string                    `json:"ids"`
		Filter map[string]string           `json:"filter"`
		Tags   graphql.Omittable[[]string] `json:"tags,omitzero"`
	}

	// fileVars has a value that a caller's marshaler encodes, and an Upload
	type fileVars struct {
		IDs  []string        `json:"ids"`
		File *graphql.Upload `json:"file"`
	}

	// idsCount encodes a []string as its length, standing in for a marshaler the caller passes
	idsCount := json.WithMarshalers(json.MarshalToFunc(func(enc *jsontext.Encoder, ids []string) error {
		return enc.WriteToken(jsontext.Int(int64(len(ids))))
	}))

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// query and variables (a JSON string) go into the URL query
			name: "query and variables go into the URL",
			args: args{
				operationName: "GetUser",
				query:         "query GetUser($id: ID!) { user(id: $id) { name } }",
				variables:     map[string]any{"id": "1"},
			},
			want: want{
				query:         "query GetUser($id: ID!) { user(id: $id) { name } }",
				operationName: "GetUser",
				variables:     `{"id":"1"}`,
				hasVariables:  true,
			},
		},
		{
			// When variables is nil, no variables parameter is added
			name: "adds no variables parameter when variables is nil",
			args: args{
				operationName: "Ping",
				query:         "query Ping { ping }",
				variables:     nil,
			},
			want: want{
				query:         "query Ping { ping }",
				operationName: "Ping",
				hasVariables:  false,
			},
		},
		{
			// A GET request has no body and cannot send files, so variables containing an Upload are an error
			name: "variables containing an Upload are an error",
			args: args{
				operationName: "GetFile",
				query:         "query GetFile($file: Upload!) { file(file: $file) }",
				variables:     map[string]any{"file": graphql.Upload{File: strings.NewReader("content"), Filename: "a.txt"}},
			},
			want: want{
				err: errUploadInGetRequest,
			},
		},
		{
			// An Upload wrapped in graphql.Omittable is an error too. Encoded as is, it would go into the URL as JSON
			name: "variables containing an Upload wrapped in Omittable are an error",
			args: args{
				operationName: "GetFile",
				query:         "query GetFile($file: Upload) { file(file: $file) }",
				variables: struct {
					File graphql.Omittable[*graphql.Upload] `json:"file,omitzero"`
				}{File: graphql.OmittableOf(&graphql.Upload{File: strings.NewReader("content"), Filename: "a.txt"})},
			},
			want: want{
				err: errUploadInGetRequest,
			},
		},
		{
			// An Upload whose File is nil is an error too. Encoded as is, it would go into the URL as null
			name: "variables containing an Upload with a nil File are an error",
			args: args{
				operationName: "GetFile",
				query:         "query GetFile($file: Upload!) { file(file: $file) }",
				variables:     map[string]any{"file": graphql.Upload{}},
			},
			want: want{
				err: errUploadWithoutFile,
			},
		},
		{
			// An Omittable wrapping a value other than an Upload encodes the inner value
			name: "a value wrapped in Omittable goes into the URL",
			args: args{
				operationName: "GetUser",
				query:         "query GetUser($id: ID) { user(id: $id) { name } }",
				variables: struct {
					ID   graphql.Omittable[*string] `json:"id,omitzero"`
					Name graphql.Omittable[*string] `json:"name,omitzero"`
				}{ID: graphql.OmittableOf(new("1"))},
			},
			want: want{
				query:         "query GetUser($id: ID) { user(id: $id) { name } }",
				operationName: "GetUser",
				variables:     `{"id":"1"}`,
				hasVariables:  true,
			},
		},
		{
			// Without MarshalOptions the json/v2 defaults apply: a nil slice is [] and a nil map is {}
			name: "sends a nil slice as [] and a nil map as {} by default",
			args: args{
				operationName: "ListUsers",
				query:         "query ListUsers($ids: [ID!], $filter: Filter, $tags: [String!]) { users(ids: $ids) { name } }",
				variables:     listVars{Tags: graphql.OmittableOf([]string(nil))},
			},
			want: want{
				query:         "query ListUsers($ids: [ID!], $filter: Filter, $tags: [String!]) { users(ids: $ids) { name } }",
				operationName: "ListUsers",
				variables:     `{"ids":[],"filter":{},"tags":[]}`,
				hasVariables:  true,
			},
		},
		{
			// MarshalOptions reach the value inside an Omittable too
			name: "sends nil slices and maps as null with MarshalOptions, inside an Omittable too",
			args: args{
				operationName:  "ListUsers",
				query:          "query ListUsers($ids: [ID!], $filter: Filter, $tags: [String!]) { users(ids: $ids) { name } }",
				variables:      listVars{Tags: graphql.OmittableOf([]string(nil))},
				marshalOptions: []json.Options{json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true)},
			},
			want: want{
				query:         "query ListUsers($ids: [ID!], $filter: Filter, $tags: [String!]) { users(ids: $ids) { name } }",
				operationName: "ListUsers",
				variables:     `{"ids":null,"filter":null,"tags":null}`,
				hasVariables:  true,
			},
		},
		{
			// A caller's marshaler is used for the types it handles
			name: "encodes the variables with a marshaler passed with MarshalOptions",
			args: args{
				operationName:  "ListUsers",
				query:          "query ListUsers($ids: [ID!]) { users(ids: $ids) { name } }",
				variables:      fileVars{IDs: []string{"1", "2"}},
				marshalOptions: []json.Options{idsCount},
			},
			want: want{
				query:         "query ListUsers($ids: [ID!]) { users(ids: $ids) { name } }",
				operationName: "ListUsers",
				variables:     `{"ids":2,"file":null}`,
				hasVariables:  true,
			},
		},
		{
			// A caller's marshaler does not replace gqlgenc's, so an Upload is still found and is an error
			name: "variables containing an Upload are an error even with a marshaler passed with MarshalOptions",
			args: args{
				operationName:  "GetFile",
				query:          "query GetFile($ids: [ID!], $file: Upload) { file(file: $file) }",
				variables:      fileVars{IDs: []string{"1"}, File: &graphql.Upload{File: strings.NewReader("content"), Filename: "a.txt"}},
				marshalOptions: []json.Options{idsCount},
			},
			want: want{
				err: errUploadInGetRequest,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Vars is any so that the cases can use variables of different types
			op := Operation[Query, any, struct{}]{Name: tt.args.operationName, Document: tt.args.query}
			req, err := newGetRequest(t.Context(), "http://example.com/graphql", op, tt.args.variables, tt.args.marshalOptions...)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}
			if tt.want.err != nil {
				return
			}

			if req.Method != http.MethodGet {
				t.Errorf("method = %q, want GET", req.Method)
			}
			if req.Body != nil {
				t.Errorf("GET request should have no body")
			}

			q := req.URL.Query()
			if got := q.Get("query"); got != tt.want.query {
				t.Errorf("query param = %q, want %q", got, tt.want.query)
			}
			if got := q.Get("operationName"); got != tt.want.operationName {
				t.Errorf("operationName param = %q, want %q", got, tt.want.operationName)
			}
			if _, ok := q["variables"]; ok != tt.want.hasVariables {
				t.Errorf("variables presence = %v, want %v", ok, tt.want.hasVariables)
			}
			if tt.want.hasVariables {
				if got := q.Get("variables"); got != tt.want.variables {
					t.Errorf("variables param = %q, want %q", got, tt.want.variables)
				}
			}
		})
	}
}
