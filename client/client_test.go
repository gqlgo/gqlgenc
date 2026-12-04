package client

import (
	"bytes"
	"compress/gzip"
	json "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Yamashou/gqlgenc/v3/internal/cmputil"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

func TestClient_unmarshalResponse(t *testing.T) {
	type testUser struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	type fields struct {
		client   *http.Client
		endpoint string
	}

	type args struct {
		out      any
		respBody []byte
	}

	type want struct {
		data any
		err  error
	}

	tests := []struct {
		name   string
		fields fields
		want   want
		args   args
	}{
		{
			name: "Successful response",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte(`{"data":{"user":{"id":"1","name":"John Doe"}}}`),
				out: &struct {
					User testUser `json:"user"`
				}{},
			},
			want: want{
				data: &struct {
					User testUser `json:"user"`
				}{
					User: testUser{
						ID:   "1",
						Name: "John Doe",
					},
				},
				err: nil,
			},
		},
		{
			name: "Response with errors",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte(`{"errors":[{"message":"Field not found","path":["user"]}],"data":null}`),
				out:      &map[string]any{},
			},
			want: want{
				data: &map[string]any{},
				err:  gqlerror.List{{Message: "Field not found", Path: ast.Path{ast.PathName("user")}}},
			},
		},
		{
			name: "Invalid response",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte(`{"data":invalid_json}`),
				out:      &map[string]any{},
			},
			want: want{
				data: &map[string]any{},
				err:  errors.New(`failed to decode response data: jsontext: invalid character 'i' at start of value within "/data" after offset 8`),
			},
		},
		{
			name: "Empty response",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte(``),
				out:      &map[string]any{},
			},
			want: want{
				data: &map[string]any{},
				err:  errors.New(`failed to decode response: EOF`),
			},
		},
		{
			name: "Invalid response data",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte(`{"data":"invalid data format"}`),
				out:      &map[string]any{},
			},
			want: want{
				data: &map[string]any{},
				// json/v2 randomizes the wording of its error messages ("cannot" / "unable to") per process, so
				// the error is compared by the kind of the JSON value and the Go type, not by its message
				err: &json.SemanticError{JSONKind: '"', GoType: reflect.TypeFor[map[string]any]()},
			},
		},
		{
			// Even if data does not match the type of out, the GraphQL errors sent with it are not hidden by the decode error
			name: "returns errors first even if data does not match the type",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte(`{"data":"invalid data format","errors":[{"message":"boom"}]}`),
				out:      &map[string]any{},
			},
			want: want{
				data: &map[string]any{},
				err:  gqlerror.List{{Message: "boom"}},
			},
		},
		{
			name: "Errors only response without data",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte(`{"errors":[{"message":"Request error"}]}`),
				out:      &map[string]any{},
			},
			want: want{
				data: &map[string]any{},
				err:  gqlerror.List{{Message: "Request error"}},
			},
		},
		{
			name: "Empty object response",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte(`{}`),
				out:      &map[string]any{},
			},
			want: want{
				data: &map[string]any{},
				err:  errors.New(`failed to decode response: no data or errors member`),
			},
		},
		{
			// Trailing spaces and newlines are not part of the JSON value, so the response is treated as valid
			name: "succeeds when only spaces and newlines follow the top-level object",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte("{\"data\":{\"user\":{\"id\":\"1\",\"name\":\"John Doe\"}}} \n"),
				out: &struct {
					User testUser `json:"user"`
				}{},
			},
			want: want{
				data: &struct {
					User testUser `json:"user"`
				}{
					User: testUser{
						ID:   "1",
						Name: "John Doe",
					},
				},
				err: nil,
			},
		},
		{
			// A body with one extra closing brace is broken. It does not succeed by taking only the first object, and data is not decoded
			name: "returns an error when non-JSON input follows the top-level object",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte(`{"data":{"user":{"id":"1","name":"John Doe"}}}}`),
				out:      &map[string]any{},
			},
			want: want{
				data: &map[string]any{},
				err:  errors.New(`failed to decode response: invalid input after top-level value: jsontext: invalid character '}' at start of value after offset 46`),
			},
		},
		{
			// For a body of two concatenated responses, there is no way to decide which to use, so it is an error
			name: "returns an error when another JSON value follows the top-level object",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				respBody: []byte(`{"data":{"user":{"id":"1","name":"John Doe"}}}{"data":null}`),
				out:      &map[string]any{},
			},
			want: want{
				data: &map[string]any{},
				err:  errors.New(`failed to decode response: unexpected token after top-level value`),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := unmarshalResponse(tt.args.respBody, tt.args.out)

			// Error validation - compare error messages only
			if (err == nil) != (tt.want.err == nil) {
				t.Errorf("unmarshalResponse() error:\nwant: %v\n got: %v", tt.want.err, err)
			} else if err != nil && tt.want.err != nil {
				wantSemanticErr, wantIsSemanticErr := errors.AsType[*json.SemanticError](tt.want.err)
				gqlErrs, gotIsGqlErrs := errors.AsType[gqlerror.List](err)
				wantGqlErrs, wantIsGqlErrs := errors.AsType[gqlerror.List](tt.want.err)

				switch {
				case wantIsSemanticErr:
					// json/v2 randomizes the wording of its error messages, so compare the fields instead
					gotSemanticErr, ok := errors.AsType[*json.SemanticError](err)
					if !ok {
						t.Errorf("unmarshalResponse() error type:\nwant: *json.SemanticError\n got: %v", err)
					} else if gotSemanticErr.JSONKind != wantSemanticErr.JSONKind || gotSemanticErr.GoType != wantSemanticErr.GoType {
						t.Errorf("unmarshalResponse() semantic error:\nwant: JSON kind %v into %v\n got: JSON kind %v into %v",
							wantSemanticErr.JSONKind, wantSemanticErr.GoType, gotSemanticErr.JSONKind, gotSemanticErr.GoType)
					}
				case gotIsGqlErrs && wantIsGqlErrs:
					// Compare GraphQL errors
					if !cmp.Equal(gqlErrs, wantGqlErrs) {
						t.Errorf("unmarshalResponse() GraphQL error:\nwant: %v\n got: %v", tt.want.err, err)
					}
				case tt.want.err.Error() != err.Error():
					t.Errorf("unmarshalResponse() error message:\nwant: %v\n got: %v", tt.want.err.Error(), err.Error())
				}
			}

			// Data comparison
			if !cmp.Equal(tt.want.data, tt.args.out, cmpopts.EquateEmpty()) {
				t.Errorf("unmarshalResponse() data:\nwant: %v\n got: %v", tt.want.data, tt.args.out)
			}
		})
	}
}

func TestDecodeResponse(t *testing.T) {
	type testUser struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	type fields struct {
		client   *http.Client
		endpoint string
	}

	type args struct {
		resp *http.Response
		out  any
	}

	type want struct {
		out any
		err error
	}

	tests := []struct {
		want   want
		args   args
		fields fields
		name   string
	}{
		{
			name: "Successful response",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"data":{"user":{"id":"1","name":"John Doe"}}}`))),
					Header:     http.Header{},
				},
				out: &struct {
					User testUser `json:"user"`
				}{},
			},
			want: want{
				out: &struct {
					User testUser `json:"user"`
				}{
					User: testUser{
						ID:   "1",
						Name: "John Doe",
					},
				},
				err: nil,
			},
		},
		{
			name: "Gzipped response",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: gzipResponse(`{"data":{"user":{"id":"2","name":"Jane Doe"}}}`),
				out: &struct {
					User testUser `json:"user"`
				}{},
			},
			want: want{
				out: &struct {
					User testUser `json:"user"`
				}{
					User: testUser{
						ID:   "2",
						Name: "Jane Doe",
					},
				},
				err: nil,
			},
		},
		{
			name: "HTTP error status",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: &http.Response{
					StatusCode: http.StatusInternalServerError,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"message":"Internal Server Error"}`))),
					Header:     http.Header{},
				},
				out: &map[string]any{},
			},
			want: want{
				out: &map[string]any{},
				err: &ErrorResponse{
					NetworkError: &HTTPError{
						Code:    http.StatusInternalServerError,
						Message: `Response body {"message":"Internal Server Error"}`,
					},
				},
			},
		},
		{
			name: "GraphQL error in successful HTTP response",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"errors":[{"message":"Field not found","path":["user"]}],"data":null}`))),
					Header:     http.Header{},
				},
				out: &map[string]any{},
			},
			want: want{
				out: &map[string]any{},
				err: &ErrorResponse{
					GqlErrors: &gqlerror.List{{Message: "Field not found", Path: ast.Path{ast.PathName("user")}}},
				},
			},
		},
		{
			name: "Invalid JSON in successful HTTP response",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"data":invalid_json}`))),
					Header:     http.Header{},
				},
				out: &map[string]any{},
			},
			want: want{
				out: &map[string]any{},
				err: errors.New(`http status is OK but failed to decode response data: jsontext: invalid character 'i' at start of value within "/data" after offset 8`),
			},
		},
		{
			// An "errors" member that lists no error is not an error: the data is decoded
			// and the response is a success (gqlgo/gqlgenc#373).
			name: "Null errors in successful HTTP response",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"data":{"user":{"id":"1","name":"John Doe"}},"errors":null}`))),
					Header:     http.Header{},
				},
				out: &struct {
					User testUser `json:"user"`
				}{},
			},
			want: want{
				out: &struct {
					User testUser `json:"user"`
				}{
					User: testUser{
						ID:   "1",
						Name: "John Doe",
					},
				},
				err: nil,
			},
		},
		{
			name: "Empty errors in successful HTTP response",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"data":{"user":{"id":"1","name":"John Doe"}},"errors":[]}`))),
					Header:     http.Header{},
				},
				out: &struct {
					User testUser `json:"user"`
				}{},
			},
			want: want{
				out: &struct {
					User testUser `json:"user"`
				}{
					User: testUser{
						ID:   "1",
						Name: "John Doe",
					},
				},
				err: nil,
			},
		},
		{
			// With an HTTP error status, an "errors" member that lists no error leaves only
			// the network error, and the data is still decoded into out.
			name: "Null errors in HTTP error status",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: &http.Response{
					StatusCode: http.StatusInternalServerError,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"data":{"user":{"id":"1","name":"John Doe"}},"errors":null}`))),
					Header:     http.Header{},
				},
				out: &struct {
					User testUser `json:"user"`
				}{},
			},
			want: want{
				out: &struct {
					User testUser `json:"user"`
				}{
					User: testUser{
						ID:   "1",
						Name: "John Doe",
					},
				},
				err: &ErrorResponse{
					NetworkError: &HTTPError{
						Code:    http.StatusInternalServerError,
						Message: `Response body {"data":{"user":{"id":"1","name":"John Doe"}},"errors":null}`,
					},
				},
			},
		},
		{
			name: "Empty errors in HTTP error status",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: &http.Response{
					StatusCode: http.StatusInternalServerError,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"data":{"user":{"id":"1","name":"John Doe"}},"errors":[]}`))),
					Header:     http.Header{},
				},
				out: &struct {
					User testUser `json:"user"`
				}{},
			},
			want: want{
				out: &struct {
					User testUser `json:"user"`
				}{
					User: testUser{
						ID:   "1",
						Name: "John Doe",
					},
				},
				err: &ErrorResponse{
					NetworkError: &HTTPError{
						Code:    http.StatusInternalServerError,
						Message: `Response body {"data":{"user":{"id":"1","name":"John Doe"}},"errors":[]}`,
					},
				},
			},
		},
		{
			// Empty errors must not hide a data member that cannot be decoded.
			name: "Empty errors with data that cannot be decoded",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"data":"notAnObject","errors":[]}`))),
					Header:     http.Header{},
				},
				out: &struct {
					User testUser `json:"user"`
				}{},
			},
			want: want{
				out: &struct {
					User testUser `json:"user"`
				}{},
				// json/v2 randomizes the wording of its error messages ("cannot" / "unable to") per process, so
				// the error is compared by the kind of the JSON value and the Go type, not by its message
				err: &json.SemanticError{
					JSONKind: '"',
					GoType: reflect.TypeFor[struct {
						User testUser `json:"user"`
					}](),
				},
			},
		},
		{
			// Empty errors without data is the same as a response with neither member.
			name: "Empty errors without data",
			fields: fields{
				client:   &http.Client{},
				endpoint: "https://example.com/graphql",
			},
			args: args{
				resp: &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"errors":[]}`))),
					Header:     http.Header{},
				},
				out: &map[string]any{},
			},
			want: want{
				out: &map[string]any{},
				err: errors.New(`http status is OK but failed to decode response: no data or errors member`),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := decodeResponse(tt.args.resp, tt.args.out)

			// Error validation
			if (err == nil) != (tt.want.err == nil) {
				// Failure if only one is nil
				t.Errorf("decodeResponse() error:\nwant: %v\n got: %v", tt.want.err, err)
			} else if err != nil {
				// For error responses, check error type
				wantSemanticErr, wantIsSemanticErr := errors.AsType[*json.SemanticError](tt.want.err)
				gotErrResp, gotIsErrResp := errors.AsType[*ErrorResponse](err)
				wantErrResp, wantIsErrResp := errors.AsType[*ErrorResponse](tt.want.err)

				// Check if errors are json.SemanticError or ErrorResponse type
				switch {
				case wantIsSemanticErr:
					gotSemanticErr, ok := errors.AsType[*json.SemanticError](err)
					if !ok {
						t.Errorf("decodeResponse() error type:\nwant: *json.SemanticError\n got: %v", err)
					} else if gotSemanticErr.JSONKind != wantSemanticErr.JSONKind || gotSemanticErr.GoType != wantSemanticErr.GoType {
						t.Errorf("decodeResponse() semantic error:\nwant: JSON kind %v into %v\n got: JSON kind %v into %v",
							wantSemanticErr.JSONKind, wantSemanticErr.GoType, gotSemanticErr.JSONKind, gotSemanticErr.GoType)
					}
				case gotIsErrResp && wantIsErrResp:
					// Check network error
					if (gotErrResp.NetworkError == nil) != (wantErrResp.NetworkError == nil) {
						t.Errorf("decodeResponse() network error existence mismatch:\nwant: %v\n got: %v",
							wantErrResp.NetworkError != nil, gotErrResp.NetworkError != nil)
					} else if gotErrResp.NetworkError != nil && wantErrResp.NetworkError != nil {
						// Compare network error attributes
						if gotErrResp.NetworkError.Code != wantErrResp.NetworkError.Code ||
							gotErrResp.NetworkError.Message != wantErrResp.NetworkError.Message {
							t.Errorf("decodeResponse() network error mismatch:\nwant: %v\n got: %v",
								wantErrResp.NetworkError, gotErrResp.NetworkError)
						}
					}

					// Check GraphQL errors
					if (gotErrResp.GqlErrors == nil) != (wantErrResp.GqlErrors == nil) {
						t.Errorf("decodeResponse() GraphQL error existence mismatch:\nwant: %v\n got: %v",
							wantErrResp.GqlErrors != nil, gotErrResp.GqlErrors != nil)
					} else if gotErrResp.GqlErrors != nil && wantErrResp.GqlErrors != nil {
						// Compare GraphQL error messages
						if len(*gotErrResp.GqlErrors) != len(*wantErrResp.GqlErrors) {
							t.Errorf("decodeResponse() GraphQL error count mismatch:\nwant: %v\n got: %v",
								len(*wantErrResp.GqlErrors), len(*gotErrResp.GqlErrors))
						}
					}
				case !cmputil.EqualErrorMessage(tt.want.err, err):
					t.Errorf("decodeResponse() error message:\nwant: %v\n got: %v", tt.want.err, err)
				}
			}

			// Data comparison. out is compared for error cases too, because a response
			// can carry data together with an error (an HTTP error status, for example).
			if !cmp.Equal(tt.want.out, tt.args.out, cmpopts.EquateEmpty()) {
				t.Errorf("decodeResponse() output:\nwant: %v\n got: %v", tt.want.out, tt.args.out)
			}
		})
	}
}

// Helper function to create a gzipped HTTP response.
func gzipResponse(jsonBody string) *http.Response {
	var buf bytes.Buffer
	gzWriter := gzip.NewWriter(&buf)
	_, _ = gzWriter.Write([]byte(jsonBody))
	gzWriter.Close()

	header := http.Header{}
	header.Set("Content-Encoding", "gzip")

	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(&buf),
		Header:     header,
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestTruncateForMessage(t *testing.T) {
	t.Parallel()

	type args struct {
		s string
	}

	type want struct {
		message string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// A body within the limit is returned as is
			name: "returns a body within the limit as is",
			args: args{
				s: "short body",
			},
			want: want{
				message: "short body",
			},
		},
		{
			// An ASCII body over the limit is truncated at the limit, with a note of the total length
			name: "truncates an ASCII body over the limit and adds a note",
			args: args{
				s: strings.Repeat("a", maxErrorBodyLen+10),
			},
			want: want{
				message: strings.Repeat("a", maxErrorBodyLen) + "… (1034 bytes total, truncated; full body in HTTPError.Body)",
			},
		},
		{
			// When the cut falls in the middle of a multibyte character, move back to the previous rune boundary
			// (€ is 3 bytes in UTF-8)
			name: "cuts at the previous rune boundary when the cut falls inside a multibyte character",
			args: args{
				s: strings.Repeat("a", maxErrorBodyLen-2) + "€€",
			},
			want: want{
				message: strings.Repeat("a", maxErrorBodyLen-2) + "… (1028 bytes total, truncated; full body in HTTPError.Body)",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := truncateForMessage(tt.args.s)

			if diff := cmp.Diff(tt.want.message, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}

func TestSettings_with(t *testing.T) {
	t.Parallel()

	// Distinct json/v2 options, so that the order of the options can be checked
	optA, optB, optC := json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true), json.OmitZeroStructFields(true)
	optD, optE := json.Deterministic(true), json.StringifyNumbers(true)

	type fields struct {
		clientOptions []Option
	}

	type args struct {
		// calls are the options of each call, applied one after another to the same client settings
		calls [][]Option
	}

	type want struct {
		calls  [][]json.Options
		client []json.Options
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			// Three appends leave spare capacity in the client's slice (cap 4, len 3). A call must not write into
			// it, or one call's option would show up in another call
			name: "a call adds its MarshalOptions after the client's without changing the client's or another call's",
			fields: fields{
				clientOptions: []Option{MarshalOptions(optA), MarshalOptions(optB), MarshalOptions(optC)},
			},
			args: args{
				calls: [][]Option{{MarshalOptions(optD)}, {MarshalOptions(optE)}},
			},
			want: want{
				calls:  [][]json.Options{{optA, optB, optC, optD}, {optA, optB, optC, optE}},
				client: []json.Options{optA, optB, optC},
			},
		},
		{
			// A call without options keeps the client's MarshalOptions
			name: "a call without options keeps the client's MarshalOptions",
			fields: fields{
				clientOptions: []Option{MarshalOptions(optA, optB)},
			},
			args: args{
				calls: [][]Option{nil},
			},
			want: want{
				calls:  [][]json.Options{{optA, optB}},
				client: []json.Options{optA, optB},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := newSettings(tt.fields.clientOptions)

			calls := make([]settings, 0, len(tt.args.calls))
			for _, options := range tt.args.calls {
				calls = append(calls, client.with(options))
			}

			got := make([][]json.Options, 0, len(calls))
			for _, call := range calls {
				got = append(got, call.marshalOptions)
			}
			if diff := cmp.Diff(tt.want.calls, got); diff != "" {
				t.Errorf("calls diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.client, client.marshalOptions); diff != "" {
				t.Errorf("client diff(-want +got): %s", diff)
			}
		})
	}
}
