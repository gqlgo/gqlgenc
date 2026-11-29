package introspection

import (
	json "encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/vektah/gqlparser/v2"
)

// mockRemoteServer is a remote server that can return different responses to the capability query and the
// introspection query. It records the queries and headers it receives.
type mockRemoteServer struct {
	URL string

	mutex   sync.Mutex
	header  http.Header
	queries []string
}

// newMockRemoteServer starts a mockRemoteServer. The server is closed at the end of the test.
//
// It returns the content of responseFile for the introspection query. For the capability query it returns the
// content of capabilityResponseFile, or the content of responseFile if capabilityResponseFile is empty.
// If httpErrorStatus is not 0, it returns an error with that status for every query.
func newMockRemoteServer(t *testing.T, responseFile, capabilityResponseFile string, httpErrorStatus int) *mockRemoteServer {
	t.Helper()

	mock := &mockRemoteServer{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var request struct {
			OperationName string `json:"operationName"`
			Query         string `json:"query"`
		}
		if err := json.UnmarshalRead(req.Body, &request); err != nil {
			t.Errorf("failed to decode request: %v", err)

			return
		}

		mock.mutex.Lock()
		mock.header = req.Header.Clone()
		mock.queries = append(mock.queries, request.Query)
		mock.mutex.Unlock()

		if httpErrorStatus != 0 {
			w.WriteHeader(httpErrorStatus)
			if _, err := w.Write([]byte("Internal Server Error")); err != nil {
				t.Errorf("failed to write error response: %v", err)
			}

			return
		}

		file := responseFile
		if request.OperationName == "Capabilities" && capabilityResponseFile != "" {
			file = capabilityResponseFile
		}

		body, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("failed to read response file %s: %v", file, err)
		}
		if _, err := w.Write(body); err != nil {
			t.Errorf("failed to write response: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	mock.URL = server.URL

	return mock
}

// received returns the queries the server received (in the order received) and the headers of the last request.
func (m *mockRemoteServer) received() ([]string, http.Header) {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	return slices.Clone(m.queries), m.header.Clone()
}

func TestLoadRemoteSchema(t *testing.T) {
	t.Parallel()

	// withoutOptionalParts returns the queries the server receives when loading without the optional parts of introspection
	withoutOptionalParts := func() []string {
		return []string{CapabilityQueryDocument, Introspection}
	}

	type args struct {
		// responseFile is the response to the introspection query
		responseFile string
		// capabilityResponseFile is the response to the capability query. If empty, responseFile is returned
		capabilityResponseFile string
		httpErrorStatus        int
		authorization          string
	}

	type want struct {
		err           error
		authorization string
		// queries are the queries the server received (in the order received)
		queries []string
		// validQuery is a query valid against the fetched schema. If empty, it is not validated
		validQuery string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// A schema can be built from a valid introspection result. A server that returns no information on
			// the introspection types for the capability query is sent a query without the optional parts
			name: "succeeds with introspection",
			args: args{responseFile: "testdata/remote/response_ok.json"},
			want: want{err: nil, queries: withoutOptionalParts()},
		},
		{
			// An introspection result with interface implementations can also be built
			name: "succeeds with a schema containing interface implementations",
			args: args{responseFile: "testdata/remote/response_with_implements.json"},
			want: want{err: nil, queries: withoutOptionalParts()},
		},
		{
			// A Query type without fields is rejected by validation
			name: "a validation error for an invalid schema",
			args: args{responseFile: "testdata/remote/response_invalid_schema.json"},
			want: want{err: errors.New("OBJECT Query: must define one or more fields"), queries: withoutOptionalParts()},
		},
		{
			// When the introspection request returns an HTTP error. A failed capability query does not stop it;
			// the failure of the following introspection query is reported
			name: "the query fails on an HTTP error",
			args: args{httpErrorStatus: http.StatusInternalServerError},
			want: want{err: errors.New("introspection query failed"), queries: withoutOptionalParts()},
		},
		{
			// endpoint.headers are added to the request
			name: "headers are added to the request",
			args: args{responseFile: "testdata/remote/response_ok.json", authorization: "Bearer test-token"},
			want: want{authorization: "Bearer test-token", queries: withoutOptionalParts()},
		},
		{
			// A current server. A query that uses a deprecated argument (old of test) and input field (Filter.old)
			// and writes a repeatable directive (@tag) twice at the same location passes validation against the fetched schema
			name: "fetches deprecated arguments, input fields and repeatable directives from a server with all capabilities",
			args: args{
				responseFile:           "testdata/remote/response_deprecated_inputs.json",
				capabilityResponseFile: "testdata/remote/response_capabilities_all.json",
			},
			want: want{
				queries: []string{CapabilityQueryDocument, NewQuery(Capabilities{
					FieldArgumentDeprecation:     true,
					InputFieldDeprecation:        true,
					DirectiveArgumentDeprecation: true,
					InputValueDeprecation:        true,
					RepeatableDirective:          true,
				})},
				validQuery: `query Test { test(old: true) @tag(name: "a") @tag(name: "b") search(filter: {old: true}) }`,
			},
		},
		{
			// A server from before the optional parts. A query with unsupported parts would be rejected, so it is not sent
			name: "sends a query without the optional parts to a server without capabilities",
			args: args{
				responseFile:           "testdata/remote/response_ok.json",
				capabilityResponseFile: "testdata/remote/response_capabilities_none.json",
			},
			want: want{queries: withoutOptionalParts()},
		},
		{
			// A server that returns an error for the capability query. The failed query is not an error
			name: "sends a query without the optional parts to a server that rejects the capability query",
			args: args{
				responseFile:           "testdata/remote/response_ok.json",
				capabilityResponseFile: "testdata/remote/response_capabilities_rejected.json",
			},
			want: want{queries: withoutOptionalParts()},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mock := newMockRemoteServer(t, tt.args.responseFile, tt.args.capabilityResponseFile, tt.args.httpErrorStatus)

			var header http.Header
			if tt.args.authorization != "" {
				header = http.Header{"Authorization": []string{tt.args.authorization}}
			}

			schema, err := LoadRemoteSchema(t.Context(), mock.URL, header)

			gotQueries, gotHeader := mock.received()
			if diff := cmp.Diff(tt.want.queries, gotQueries); diff != "" {
				t.Errorf("queries diff(-want +got): %s", diff)
			}

			if tt.want.err != nil {
				if err == nil {
					t.Fatalf("error = nil, want error containing %q", tt.want.err.Error())
				}
				if !strings.Contains(err.Error(), tt.want.err.Error()) {
					t.Errorf("error = %q, want to contain %q", err.Error(), tt.want.err.Error())
				}

				return
			}
			if err != nil {
				t.Fatalf("error = %v, want nil", err)
			}
			if schema == nil {
				t.Fatal("schema = nil, want non-nil")
			}
			if tt.want.authorization != "" && gotHeader.Get("Authorization") != tt.want.authorization {
				t.Errorf("Authorization = %q, want %q", gotHeader.Get("Authorization"), tt.want.authorization)
			}
			if tt.want.validQuery != "" {
				_, errs := gqlparser.LoadQueryWithRules(schema, tt.want.validQuery, nil)
				if diff := cmp.Diff("", errs.Error()); diff != "" {
					t.Errorf("query validation errors diff(-want +got): %s", diff)
				}
			}
		})
	}
}
