package client

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"github.com/google/go-cmp/cmp"

	"github.com/Yamashou/gqlgenc/v3/internal/clientopt"
)

// fakeGraphQLWSServer is a minimal graphql-transport-ws server for tests.
// It accepts a connection, expects connection_init, replies connection_ack,
// then on subscribe streams the given next payloads followed by complete.
type fakeGraphQLWSServer struct {
	nextPayloads         []string
	errorPayload         string
	pingBeforeAck        bool
	closeWithoutComplete bool
}

func (s fakeGraphQLWSServer) handler(t *testing.T) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			Subprotocols: []string{graphqlTransportWSSubprotocol},
		})
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		defer conn.CloseNow() //nolint:errcheck // best effort

		ctx := r.Context()

		init, err := readWSMessage(ctx, conn)
		if err != nil || init.Type != wsConnectionInit {
			t.Errorf("expected connection_init, got %q (err: %v)", init.Type, err)
			return
		}

		// Send a ping before connection_ack, and check that the client answers with pong.
		if s.pingBeforeAck {
			if err := writeWSMessage(ctx, conn, wsMessage{Type: wsPing}); err != nil {
				t.Errorf("write ping: %v", err)
				return
			}
			pong, err := readWSMessage(ctx, conn)
			if err != nil || pong.Type != wsPong {
				t.Errorf("expected pong, got %q (err: %v)", pong.Type, err)
				return
			}
		}

		if err := writeWSMessage(ctx, conn, wsMessage{Type: wsConnectionAck}); err != nil {
			t.Errorf("write ack: %v", err)
			return
		}

		sub, err := readWSMessage(ctx, conn)
		if err != nil || sub.Type != wsSubscribe {
			t.Errorf("expected subscribe, got %q (err: %v)", sub.Type, err)
			return
		}

		for _, payload := range s.nextPayloads {
			msg := wsMessage{Type: wsNext, ID: sub.ID, Payload: jsontext.Value(payload)}
			if err := writeWSMessage(ctx, conn, msg); err != nil {
				return
			}
		}

		if s.errorPayload != "" {
			msg := wsMessage{Type: wsError, ID: sub.ID, Payload: jsontext.Value(s.errorPayload)}
			_ = writeWSMessage(ctx, conn, msg)
			return
		}

		// Imitate a server that closes the WebSocket normally (1000) without sending complete.
		if s.closeWithoutComplete {
			_ = conn.Close(websocket.StatusNormalClosure, "")
			return
		}

		_ = writeWSMessage(ctx, conn, wsMessage{Type: wsComplete, ID: sub.ID})
	}
}

func TestSubscriptionClient_Subscribe(t *testing.T) {
	t.Parallel()

	type result struct {
		Value int `json:"value"`
	}

	type vars struct {
		N int `json:"n"`
	}

	type fields struct {
		server fakeGraphQLWSServer
	}

	type want struct {
		values  []int
		wantErr bool
	}

	tests := []struct {
		name   string
		fields fields
		want   want
	}{
		{
			// Receives next messages in order and finishes on complete
			name: "receives next messages in order and finishes on complete",
			fields: fields{
				server: fakeGraphQLWSServer{
					nextPayloads: []string{
						`{"data":{"value":1}}`,
						`{"data":{"value":2}}`,
					},
				},
			},
			want: want{
				values: []int{1, 2},
			},
		},
		{
			// Receiving an error message results in an error
			name: "an error message results in an error",
			fields: fields{
				server: fakeGraphQLWSServer{
					nextPayloads: []string{`{"data":{"value":1}}`},
					errorPayload: `[{"message":"boom"}]`,
				},
			},
			want: want{
				values:  []int{1},
				wantErr: true,
			},
		},
		{
			// A normal close (1000) without complete is treated as completion
			name: "a normal close without complete is treated as completion",
			fields: fields{
				server: fakeGraphQLWSServer{
					nextPayloads: []string{
						`{"data":{"value":1}}`,
						`{"data":{"value":2}}`,
					},
					closeWithoutComplete: true,
				},
			},
			want: want{
				values: []int{1, 2},
			},
		},
		{
			// Even if a ping arrives before ack during the handshake, it answers with pong and continues
			name: "answers a ping during the handshake and continues",
			fields: fields{
				server: fakeGraphQLWSServer{
					nextPayloads:  []string{`{"data":{"value":1}}`},
					pingBeforeAck: true,
				},
			},
			want: want{
				values: []int{1},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				httpServer := httptest.NewTestServer(t, tt.fields.server.handler(t))
				// Client() starts the in-memory server and sets httpServer.URL, so call it before reading the URL
				httpClient := httpServer.Client()

				c := NewSubscriptionClient(httpServer.URL, clientopt.WithRoundTripper(func(http.RoundTripper) http.RoundTripper { return httpClient.Transport }))

				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()

				var values []int
				var gotErr bool
				for res, err := range c.Subscribe(ctx, Operation[Subscription, vars, result]{Name: "Sub", Document: "subscription Sub { value }"}, vars{N: 1}) {
					if err != nil {
						gotErr = true
						break
					}
					values = append(values, res.Value)
				}

				if diff := cmp.Diff(tt.want.values, values); diff != "" {
					t.Errorf("values diff(-want +got): %s", diff)
				}
				if gotErr != tt.want.wantErr {
					t.Errorf("gotErr = %v, want %v", gotErr, tt.want.wantErr)
				}
			})
		})
	}
}
