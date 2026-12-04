package client

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
)

// headerTransport is a http.RoundTripper that sets a header on every request.
type headerTransport struct {
	base  http.RoundTripper
	key   string
	value string
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// A RoundTripper must not modify the request it is given, so set the header
	// on a clone.
	clone := req.Clone(req.Context())
	clone.Header.Set(t.key, t.value)

	resp, err := t.base.RoundTrip(clone)
	if err != nil {
		return nil, fmt.Errorf("round trip with header %s: %w", t.key, err)
	}

	return resp, nil
}

// withRequestHeader returns an HTTPOption that sends the header with every request.
func withRequestHeader(key, value string) HTTPOption {
	return func(httpClient *http.Client) *http.Client {
		base := httpClient.Transport
		if base == nil {
			base = http.DefaultTransport
		}

		// Return a copy, so that a shared http.Client such as http.DefaultClient
		// is never modified.
		cl := *httpClient
		cl.Transport = headerTransport{base: base, key: key, value: value}

		return &cl
	}
}

// gqlgenc ships no HTTPOptions: an HTTPOption is a function you write that
// returns the http.Client to use. This example writes an HTTPOption that adds a
// request header, and passes it to NewClient (for every call) and to Post (for
// one call).
func ExampleHTTPOption() {
	// A stand-in for a GraphQL server. It prints the headers it receives.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Printf("Authorization=%q Accept-Language=%q\n", r.Header.Get("Authorization"), r.Header.Get("Accept-Language"))

		_, _ = io.WriteString(w, `{"data":{"viewer":{"name":"Alice"}}}`)
	}))
	defer server.Close()

	// gqlgenc generates these declarations from the GraphQL document.
	type GetViewer struct {
		Viewer struct {
			Name string `json:"name"`
		} `json:"viewer"`
	}
	getViewer := Operation[Query, struct{}, GetViewer]{
		Name:     "GetViewer",
		Document: "query GetViewer { viewer { name } }",
	}

	ctx := context.Background()

	// An Option passed to NewClient applies to every call of the client.
	c := NewClient(server.URL, withRequestHeader("Authorization", "Bearer token"))

	if _, err := c.Post(ctx, getViewer, struct{}{}); err != nil {
		fmt.Println("error:", err)
		return
	}

	// An Option passed to Post, Get or Subscribe applies to that call only, on
	// top of the Options of the client.
	if _, err := c.Post(ctx, getViewer, struct{}{}, withRequestHeader("Accept-Language", "ja")); err != nil {
		fmt.Println("error:", err)
		return
	}

	// Output:
	// Authorization="Bearer token" Accept-Language=""
	// Authorization="Bearer token" Accept-Language="ja"
}

// json/v2 sends a nil slice as [] and a nil map as {}. This example passes
// MarshalOptions to NewClient so that they are sent as null, as encoding/json
// did, and overrides that for one call.
func ExampleMarshalOptions() {
	// A stand-in for a GraphQL server. It prints the variables it receives.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables jsontext.Value `json:"variables"`
		}
		if err := json.UnmarshalRead(r.Body, &body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		fmt.Printf("variables=%s\n", body.Variables)

		_, _ = io.WriteString(w, `{"data":{"deleteTags":true}}`)
	}))
	defer server.Close()

	// gqlgenc generates these declarations from the GraphQL document.
	type DeleteTagsVars struct {
		IDs []string `json:"ids"`
	}
	type DeleteTags struct {
		DeleteTags bool `json:"deleteTags"`
	}
	deleteTags := Operation[Mutation, DeleteTagsVars, DeleteTags]{
		Name:     "DeleteTags",
		Document: "mutation DeleteTags($ids: [ID!]) { deleteTags(ids: $ids) }",
	}

	ctx := context.Background()

	// Send nil slices and maps as null in every call of the client.
	nilAsNull := MarshalOptions(json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true))
	c := NewClient(server.URL, nilAsNull)

	if _, err := c.Post(ctx, deleteTags, DeleteTagsVars{}); err != nil {
		fmt.Println("error:", err)
		return
	}

	// MarshalOptions passed to a call apply on top of the client's, and a later
	// option of the same kind wins.
	if _, err := c.Post(ctx, deleteTags, DeleteTagsVars{}, MarshalOptions(json.FormatNilSliceAsNull(false))); err != nil {
		fmt.Println("error:", err)
		return
	}

	// Output:
	// variables={"ids":null}
	// variables={"ids":[]}
}
