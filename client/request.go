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
	contentTypeJSON = "application/json;charset=utf-8"
	// acceptGraphQLOverHTTP is the Accept value the GraphQL over HTTP specification recommends when the client does
	// not know whether the server supports application/graphql-response+json: it prefers that media type and accepts
	// plain JSON with a lower weight (https://http-spec.graphql.org/September2026/#sec-Accept).
	acceptGraphQLOverHTTP = "application/graphql-response+json, application/json;q=0.9"

	headerContentType = "Content-Type"
	headerAccept      = "Accept"
)

// acceptHeaderValues returns the Accept header values the client sends. It returns a new slice on every call, so
// storing it in an http.Header does not share mutable state.
func acceptHeaderValues() []string {
	return []string{acceptGraphQLOverHTTP}
}

// request represents an outgoing GraphQL request.
type request struct {
	Query         string `json:"query"`
	Variables     any    `json:"variables,omitempty"`
	OperationName string `json:"operationName,omitempty"`
}

// newPostRequest builds a GraphQL-over-HTTP POST request for op with vars. Taking the Operation keeps the
// operation name, the document and the variables type together, so they cannot be mixed up. marshalOpts are the
// json/v2 options from MarshalOptions.
func newPostRequest[Kind httpKind, Vars, Res any](ctx context.Context, endpoint string, op Operation[Kind, Vars, Res], vars Vars, marshalOpts ...json.Options) (*http.Request, error) {
	graphqlRequest := &request{
		Query:         op.Document,
		Variables:     vars,
		OperationName: op.Name,
	}

	uploads := &uploadCollector{}
	requestBody := &bytes.Buffer{}
	if err := json.MarshalWrite(requestBody, graphqlRequest, encodeOptions(uploads.marshalers(), marshalOpts...)); err != nil {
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

// newGetRequest builds a GraphQL-over-HTTP GET request for the query op, encoding the document, the operation
// name and vars into the URL query string. Only query operations are accepted, as with Get. A GET request has
// no body, so file uploads are not supported; use Post for operations with graphql.Upload variables. marshalOpts
// are the json/v2 options from MarshalOptions.
func newGetRequest[Vars, Res any](ctx context.Context, endpoint string, op Operation[Query, Vars, Res], vars Vars, marshalOpts ...json.Options) (*http.Request, error) {
	query, operationName := op.Document, op.Name

	// Find Uploads with the same marshalers as Post. Encoding as is would put an Upload with a nil File, or an
	// Upload wrapped in graphql.Omittable, into the URL as JSON without an error.
	uploads := &uploadCollector{}
	varsJSON, err := json.Marshal(vars, encodeOptions(uploads.marshalers(), marshalOpts...))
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
