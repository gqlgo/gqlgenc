package client

import (
	"bytes"
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// errUploadInGetRequest means the variables of a GET request contain a graphql.Upload.
// A GET request has no body and cannot send files.
var errUploadInGetRequest = errors.New("variables contain graphql.Upload, which a GET request cannot send; use Post")

const (
	contentTypeJSON       = "application/json;charset=utf-8"
	acceptGraphQLResponse = "application/graphql-response+json;charset=utf-8"

	headerContentType = "Content-Type"
	headerAccept      = "Accept"
)

// acceptHeaderValues returns the media types the client accepts. It prefers the GraphQL-over-HTTP media type
// (application/graphql-response+json) and falls back to plain JSON. It returns a new slice on every call, so
// storing it in an http.Header does not share mutable state.
func acceptHeaderValues() []string {
	return []string{acceptGraphQLResponse, contentTypeJSON}
}

// request represents an outgoing GraphQL request.
type request struct {
	Query         string `json:"query"`
	Variables     any    `json:"variables,omitempty"`
	OperationName string `json:"operationName,omitempty"`
}

func newPostRequest(ctx context.Context, endpoint, operationName, query string, variables any) (*http.Request, error) {
	graphqlRequest := &request{
		Query:         query,
		Variables:     variables,
		OperationName: operationName,
	}

	uploads := &uploadCollector{}
	requestBody := &bytes.Buffer{}
	if err := json.MarshalWrite(requestBody, graphqlRequest, json.WithMarshalers(uploads.marshalers())); err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}

	// Send as multipart/form-data when the variables contain a graphql.Upload.
	if len(uploads.files) > 0 {
		return newMultipartRequest(ctx, endpoint, requestBody.Bytes(), uploads)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, requestBody)
	if err != nil {
		return nil, fmt.Errorf("create request struct failed: %w", err)
	}

	req.Header = http.Header{
		headerContentType: []string{contentTypeJSON},
		headerAccept:      acceptHeaderValues(),
	}

	return req, nil
}

// newGetRequest builds a GraphQL-over-HTTP GET request, encoding query,
// operationName and variables into the URL query string. A GET request has no
// body, so file uploads are not supported; use Post for operations with
// graphql.Upload variables.
func newGetRequest(ctx context.Context, endpoint, operationName, query string, variables any) (*http.Request, error) {
	// Find Uploads with the same marshalers as Post. Encoding as is would put an Upload with a nil File, or an
	// Upload wrapped in graphql.Omittable, into the URL as JSON without an error.
	uploads := &uploadCollector{}
	varsJSON, err := json.Marshal(variables, json.WithMarshalers(uploads.marshalers()))
	if err != nil {
		return nil, fmt.Errorf("encode variables: %w", err)
	}
	if len(uploads.files) > 0 {
		return nil, fmt.Errorf("%w (at %s)", errUploadInGetRequest, strings.Join(uploads.paths, ", "))
	}

	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse endpoint: %w", err)
	}

	q := u.Query()
	q.Set("query", query)
	if operationName != "" {
		q.Set("operationName", operationName)
	}
	if len(varsJSON) > 0 && string(varsJSON) != "null" {
		q.Set("variables", string(varsJSON))
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create request struct failed: %w", err)
	}

	req.Header = http.Header{
		headerAccept: acceptHeaderValues(),
	}

	return req, nil
}
