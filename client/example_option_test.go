package client

import (
	"context"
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

// withRequestHeader returns an Option that sends the header with every request.
func withRequestHeader(key, value string) Option {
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

// gqlgenc ships no Options: an Option is a function you write that returns the
// http.Client to use. This example writes an Option that adds a request header,
// and passes it to NewClient (for every call) and to Post (for one call).
func ExampleOption() {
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
