package client

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/coder/websocket"

	"github.com/99designs/gqlgen/graphql"
)

// The examples in this file are the reference for using the client package.
// go test runs them and compares what they print with the Output comments.
//
// Each example declares an Operation value and its Vars and Res types by hand.
// In a real project gqlgenc generates them from the GraphQL documents.

// newExampleSubscriptionServer starts a graphql-transport-ws server standing in
// for a GraphQL server. It acknowledges the connection, sends each payload as a
// "next" message and then completes the subscription.
func newExampleSubscriptionServer(payloads ...string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			Subprotocols: []string{graphqlTransportWSSubprotocol},
		})
		if err != nil {
			return
		}
		defer conn.CloseNow() //nolint:errcheck // best effort close when the handler returns

		ctx := r.Context()

		// connection_init
		if _, err := readWSMessage(ctx, conn); err != nil {
			return
		}
		if err := writeWSMessage(ctx, conn, wsMessage{Type: wsConnectionAck}); err != nil {
			return
		}

		subscribe, err := readWSMessage(ctx, conn)
		if err != nil {
			return
		}
		for _, payload := range payloads {
			next := wsMessage{Type: wsNext, ID: subscribe.ID, Payload: jsontext.Value(payload)}
			if err := writeWSMessage(ctx, conn, next); err != nil {
				return
			}
		}
		if err := writeWSMessage(ctx, conn, wsMessage{Type: wsComplete, ID: subscribe.ID}); err != nil {
			return
		}

		// Wait until the client closes the connection, so that closing this side
		// does not discard messages the client has not read yet.
		_, _ = readWSMessage(ctx, conn)
	}))
}

// Post sends a query or mutation as an HTTP POST request. The variables are a
// typed struct, and the "data" member of the response is decoded into the
// response type.
func ExampleClient_Post() {
	// A stand-in for a GraphQL server. It prints the request body it receives.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fmt.Println("request:", string(body))

		_, _ = io.WriteString(w, `{"data":{"user":{"id":"1","name":"Alice"}}}`)
	}))
	defer server.Close()

	// gqlgenc generates these declarations from the GraphQL document.
	type GetUserVars struct {
		ID string `json:"id"`
	}
	type GetUser struct {
		User struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"user"`
	}
	getUser := Operation[Query, GetUserVars, GetUser]{
		Name:     "GetUser",
		Document: "query GetUser($id: ID!) { user(id: $id) { id name } }",
	}

	c := NewClient(server.URL)

	res, err := c.Post(context.Background(), getUser, GetUserVars{ID: "1"})
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	fmt.Println("user:", res.User.ID, res.User.Name)

	// Output:
	// request: {"query":"query GetUser($id: ID!) { user(id: $id) { id name } }","variables":{"id":"1"},"operationName":"GetUser"}
	// user: 1 Alice
}

// Variables containing graphql.Upload are sent as a multipart/form-data request
// following the GraphQL multipart request spec. No extra call is needed: Post
// finds the uploads while it encodes the variables.
func ExampleClient_Post_upload() {
	// A stand-in for a GraphQL server. It prints the parts of the request.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Println("operations:", r.FormValue("operations"))
		fmt.Println("map:", r.FormValue("map"))

		file, header, err := r.FormFile("0")
		if err != nil {
			fmt.Println("error:", err)
			return
		}
		defer file.Close()

		content, _ := io.ReadAll(file)
		fmt.Printf("file 0: %s (%s) %q\n", header.Filename, header.Header.Get("Content-Type"), content)

		_, _ = io.WriteString(w, `{"data":{"uploadAvatar":true}}`)
	}))
	defer server.Close()

	// gqlgenc generates these declarations from the GraphQL document.
	type UploadAvatarVars struct {
		File graphql.Upload `json:"file"`
	}
	type UploadAvatar struct {
		UploadAvatar bool `json:"uploadAvatar"`
	}
	uploadAvatar := Operation[Mutation, UploadAvatarVars, UploadAvatar]{
		Name:     "UploadAvatar",
		Document: "mutation UploadAvatar($file: Upload!) { uploadAvatar(file: $file) }",
	}

	c := NewClient(server.URL)

	res, err := c.Post(context.Background(), uploadAvatar, UploadAvatarVars{
		File: graphql.Upload{
			File:        strings.NewReader("avatar image"),
			Filename:    "avatar.png",
			Size:        int64(len("avatar image")),
			ContentType: "image/png",
		},
	})
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	fmt.Println("uploaded:", res.UploadAvatar)

	// Output:
	// operations: {"query":"mutation UploadAvatar($file: Upload!) { uploadAvatar(file: $file) }","variables":{"file":null},"operationName":"UploadAvatar"}
	// map: {"0":["variables.file"]}
	// file 0: avatar.png (image/png) "avatar image"
	// uploaded: true
}

// Get sends a query as an HTTP GET request with the variables encoded into the
// URL. It accepts only query operations: passing a mutation does not compile.
func ExampleClient_Get() {
	// A stand-in for a GraphQL server. It prints the URL query it receives.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		fmt.Println("method:", r.Method)
		fmt.Println("operationName:", query.Get("operationName"))
		fmt.Println("variables:", query.Get("variables"))

		_, _ = io.WriteString(w, `{"data":{"user":{"name":"Alice"}}}`)
	}))
	defer server.Close()

	// gqlgenc generates these declarations from the GraphQL document.
	type GetUserVars struct {
		ID string `json:"id"`
	}
	type GetUser struct {
		User struct {
			Name string `json:"name"`
		} `json:"user"`
	}
	getUser := Operation[Query, GetUserVars, GetUser]{
		Name:     "GetUser",
		Document: "query GetUser($id: ID!) { user(id: $id) { name } }",
	}

	c := NewClient(server.URL)

	res, err := c.Get(context.Background(), getUser, GetUserVars{ID: "1"})
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	fmt.Println("user:", res.User.Name)

	// Output:
	// method: GET
	// operationName: GetUser
	// variables: {"id":"1"}
	// user: Alice
}

// When the server returns GraphQL errors, the error is an *ErrorResponse whose
// GqlErrors holds them. The result still holds the data the server returned
// along with the errors.
func ExampleErrorResponse() {
	// A stand-in for a GraphQL server. It resolves viewer and fails on user.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"viewer":{"name":"Alice"},"user":null},"errors":[{"message":"user not found","path":["user"]}]}`)
	}))
	defer server.Close()

	// gqlgenc generates these declarations from the GraphQL document.
	type GetUserVars struct {
		ID string `json:"id"`
	}
	type GetUser struct {
		Viewer struct {
			Name string `json:"name"`
		} `json:"viewer"`
		User *struct {
			Name string `json:"name"`
		} `json:"user"`
	}
	getUser := Operation[Query, GetUserVars, GetUser]{
		Name:     "GetUser",
		Document: "query GetUser($id: ID!) { viewer { name } user(id: $id) { name } }",
	}

	c := NewClient(server.URL)

	res, err := c.Post(context.Background(), getUser, GetUserVars{ID: "unknown"})
	if errResponse, ok := errors.AsType[*ErrorResponse](err); ok && errResponse.GqlErrors != nil {
		for _, gqlErr := range *errResponse.GqlErrors {
			fmt.Println("graphql error:", gqlErr.Message, gqlErr.Path)
		}
	}

	// The partial data is available even though err is not nil.
	fmt.Println("viewer:", res.Viewer.Name)
	fmt.Println("user is nil:", res.User == nil)

	// Output:
	// graphql error: user not found user
	// viewer: Alice
	// user is nil: true
}

// When the status code of the response is not 2xx, the error holds an
// *HTTPError with the status code and the response body.
func ExampleHTTPError() {
	// A stand-in for a GraphQL server that is not available.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "service unavailable")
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

	c := NewClient(server.URL)

	_, err := c.Post(context.Background(), getViewer, struct{}{})
	if httpErr, ok := errors.AsType[*HTTPError](err); ok {
		fmt.Println("status:", httpErr.Code)
		fmt.Println("body:", httpErr.Body)
	}

	// Output:
	// status: 503
	// body: service unavailable
}

// Subscribe opens a WebSocket connection and returns an iterator. The range
// loop receives one result per message until the server completes the
// subscription.
func ExampleSubscriptionClient_Subscribe() {
	// A stand-in for a GraphQL server. It sends two messages and completes.
	server := newExampleSubscriptionServer(
		`{"data":{"messageAdded":{"text":"hello"}}}`,
		`{"data":{"messageAdded":{"text":"world"}}}`,
	)
	defer server.Close()

	// gqlgenc generates these declarations from the GraphQL document.
	type MessageAddedVars struct {
		Room string `json:"room"`
	}
	type MessageAdded struct {
		MessageAdded struct {
			Text string `json:"text"`
		} `json:"messageAdded"`
	}
	messageAdded := Operation[Subscription, MessageAddedVars, MessageAdded]{
		Name:     "MessageAdded",
		Document: "subscription MessageAdded($room: String!) { messageAdded(room: $room) { text } }",
	}

	// The endpoint of a subscription is a WebSocket URL (ws:// or wss://).
	c := NewSubscriptionClient("ws" + strings.TrimPrefix(server.URL, "http"))

	for res, err := range c.Subscribe(context.Background(), messageAdded, MessageAddedVars{Room: "general"}) {
		if err != nil {
			fmt.Println("error:", err)
			return
		}
		fmt.Println("message:", res.MessageAdded.Text)
	}

	// Output:
	// message: hello
	// message: world
}

// MergeJSONObject adds the members of a value to a JSON object. The
// MarshalJSONTo method gqlgenc generates for a response type with fragment
// spreads calls it to write the fields of the fragments into the same object
// as the other fields.
func ExampleMergeJSONObject() {
	// The type of a fragment spread: fragment UserName on User { name }
	type UserName struct {
		Name string `json:"name"`
	}

	// The members of the object that have been encoded so far.
	members := map[string]jsontext.Value{"id": jsontext.Value(`"1"`)}

	if err := MergeJSONObject(members, UserName{Name: "Alice"}); err != nil {
		fmt.Println("error:", err)
		return
	}

	out, err := json.Marshal(members, json.Deterministic(true))
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	fmt.Println(string(out))

	// Output:
	// {"id":"1","name":"Alice"}
}
