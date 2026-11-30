package clientv2

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

const (
	qqlSingleErr            = `{"errors":[{"path":["query GetUser","viewer","repositories","nsodes"],"extensions":{"code":"undefinedField","typeName":"RepositoryConnection","fieldName":"nsodes"},"locations":[{"line":6,"column":4}],"message":"Field 'nsodes' doesn't exist on type 'RepositoryConnection'"}]}`
	gqlMultipleErr          = `{"errors":[{"path":["query GetUser","viewer","repositories","nsodes"],"extensions":{"code":"undefinedField","typeName":"RepositoryConnection","fieldName":"nsodes"},"locations":[{"line":6,"column":4}],"message":"Field 'nsodes' doesn't exist on type 'RepositoryConnection'"},{"path":["query GetUser"],"extensions":{"code":"variableNotUsed","variableName":"languageFirst"},"locations":[{"line":1,"column":1}],"message":"Variable $languageFirst is declared by GetUser but not used"},{"path":["fragment LanguageFragment"],"extensions":{"code":"useAndDefineFragment","fragmentName":"LanguageFragment"},"locations":[{"line":18,"column":1}],"message":"Fragment LanguageFragment was defined, but not used"}]}`
	gqlDataAndErr           = `{"data": {"something": "some data"},"errors":[{"path":["query GetUser","viewer","repositories","nsodes"],"extensions":{"code":"undefinedField","typeName":"RepositoryConnection","fieldName":"nsodes"},"locations":[{"line":6,"column":4}],"message":"Field 'nsodes' doesn't exist on type 'RepositoryConnection'"}]}`
	invalidJSON             = "invalid"
	validData               = `{"data":{"something": "some data"}}`
	withBadDataFormat       = `{"data": "notAndObject"}`
	withBadDataFormatAndErr = `{"data": "notAndObject","errors":[{"message":"boom"}]}`
	withBadErrorsFormat     = `{"errors": "bad"}`
)

type fakeRes struct {
	Something string `json:"something"`
}

func TestUnmarshal(t *testing.T) {
	t.Parallel()
	t.Run("single error", func(t *testing.T) {
		t.Parallel()

		var path ast.Path

		_ = json.Unmarshal([]byte(`["query GetUser","viewer","repositories","nsodes"]`), &path)
		r := &fakeRes{}
		c := &Client{}
		err := c.unmarshal([]byte(qqlSingleErr), r)
		expectedErr := &GqlErrorList{
			Errors: gqlerror.List{{
				Message: "Field 'nsodes' doesn't exist on type 'RepositoryConnection'",
				Path:    path,
				Locations: []gqlerror.Location{{
					Line:   6,
					Column: 4,
				}},
				Extensions: map[string]any{
					"code":      "undefinedField",
					"typeName":  "RepositoryConnection",
					"fieldName": "nsodes",
				},
			}},
		}
		require.Equal(t, err, expectedErr)
	})

	t.Run("multiple errors", func(t *testing.T) {
		t.Parallel()

		var path1 ast.Path

		_ = json.Unmarshal([]byte(`["query GetUser","viewer","repositories","nsodes"]`), &path1)

		var path2 ast.Path

		_ = json.Unmarshal([]byte(`["query GetUser"]`), &path2)

		var path3 ast.Path

		_ = json.Unmarshal([]byte(`["fragment LanguageFragment"]`), &path3)
		r := &fakeRes{}
		c := &Client{}
		err := c.unmarshal([]byte(gqlMultipleErr), r)
		expectedErr := &GqlErrorList{
			Errors: gqlerror.List{
				{
					Message: "Field 'nsodes' doesn't exist on type 'RepositoryConnection'",
					Path:    path1,
					Locations: []gqlerror.Location{{
						Line:   6,
						Column: 4,
					}},
					Extensions: map[string]any{
						"code":      "undefinedField",
						"typeName":  "RepositoryConnection",
						"fieldName": "nsodes",
					},
				},
				{
					Message: "Variable $languageFirst is declared by GetUser but not used",
					Path:    path2,
					Locations: []gqlerror.Location{{
						Line:   1,
						Column: 1,
					}},
					Extensions: map[string]any{
						"code":         "variableNotUsed",
						"variableName": "languageFirst",
					},
				},
				{
					Message: "Fragment LanguageFragment was defined, but not used",
					Path:    path3,
					Locations: []gqlerror.Location{{
						Line:   18,
						Column: 1,
					}},
					Extensions: map[string]any{
						"code":         "useAndDefineFragment",
						"fragmentName": "LanguageFragment",
					},
				},
			},
		}
		require.Equal(t, err, expectedErr)
	})

	t.Run("data and error", func(t *testing.T) {
		t.Parallel()

		var path ast.Path

		_ = json.Unmarshal([]byte(`["query GetUser","viewer","repositories","nsodes"]`), &path)
		r := &fakeRes{}
		c := &Client{}
		err := c.unmarshal([]byte(gqlDataAndErr), r)
		expectedErr := &GqlErrorList{
			Errors: gqlerror.List{{
				Message: "Field 'nsodes' doesn't exist on type 'RepositoryConnection'",
				Path:    path,
				Locations: []gqlerror.Location{{
					Line:   6,
					Column: 4,
				}},
				Extensions: map[string]any{
					"code":      "undefinedField",
					"typeName":  "RepositoryConnection",
					"fieldName": "nsodes",
				},
			}},
		}
		require.Equal(t, err, expectedErr)
	})
	t.Run("response data and error still parsed", func(t *testing.T) {
		t.Parallel()

		var path ast.Path

		_ = json.Unmarshal([]byte(`["query GetUser","viewer","repositories","nsodes"]`), &path)
		r := &fakeRes{}
		c := &Client{ParseDataWhenErrors: true}

		err := c.unmarshal([]byte(gqlDataAndErr), r)
		expectedErr := &GqlErrorList{
			Errors: gqlerror.List{{
				Message: "Field 'nsodes' doesn't exist on type 'RepositoryConnection'",
				Path:    path,
				Locations: []gqlerror.Location{{
					Line:   6,
					Column: 4,
				}},
				Extensions: map[string]any{
					"code":      "undefinedField",
					"typeName":  "RepositoryConnection",
					"fieldName": "nsodes",
				},
			}},
		}
		expected := &fakeRes{
			Something: "some data",
		}

		require.Equal(t, err, expectedErr)
		require.Equal(t, r, expected)
	})

	t.Run("invalid json", func(t *testing.T) {
		t.Parallel()

		r := &fakeRes{}
		c := &Client{}
		err := c.unmarshal([]byte(invalidJSON), r)
		require.EqualError(t, err, "failed to decode data invalid: invalid character 'i' looking for beginning of value")
	})

	t.Run("valid data", func(t *testing.T) {
		t.Parallel()

		res := &fakeRes{}
		c := &Client{}
		err := c.unmarshal([]byte(validData), res)
		require.NoError(t, err)

		expected := &fakeRes{
			Something: "some data",
		}
		require.Equal(t, res, expected)
	})

	t.Run("bad data format", func(t *testing.T) {
		t.Parallel()

		r := &fakeRes{}
		c := &Client{}
		err := c.unmarshal([]byte(withBadDataFormat), r)
		require.EqualError(t, err, "failed to decode data into response {\"data\": \"notAndObject\"}: : : : : json: cannot unmarshal string into Go value of type clientv2.fakeRes")
	})

	t.Run("bad data format with ParseDataWhenErrors and no graphql errors", func(t *testing.T) {
		t.Parallel()

		r := &fakeRes{}
		c := &Client{ParseDataWhenErrors: true}
		err := c.unmarshal([]byte(withBadDataFormat), r)
		require.ErrorContains(t, err, "failed to decode data into response")
	})

	t.Run("bad data format with ParseDataWhenErrors and graphql errors returns the graphql errors", func(t *testing.T) {
		t.Parallel()

		r := &fakeRes{}
		c := &Client{ParseDataWhenErrors: true}
		err := c.unmarshal([]byte(withBadDataFormatAndErr), r)

		var gqlErrors *GqlErrorList
		require.ErrorAs(t, err, &gqlErrors)
		require.Len(t, gqlErrors.Errors, 1)
	})

	t.Run("bad data format", func(t *testing.T) {
		t.Parallel()

		r := &fakeRes{}
		c := &Client{}
		err := c.unmarshal([]byte(withBadErrorsFormat), r)
		require.EqualError(t, err, "faild to parse graphql errors. Response content {\"errors\": \"bad\"} - json: cannot unmarshal string into Go struct field GqlErrorList.errors of type gqlerror.List")
	})
}

// TestParseResponse_outcomeTable checks every row of the table in the doc
// comment of parseResponse.
func TestParseResponse_outcomeTable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		httpCode         int
		body             string
		wantNil          bool
		wantUnmarshalErr bool
		wantNetworkError bool
		wantGqlErrors    bool
	}{
		{name: "success, Data", httpCode: 200, body: validData, wantNil: true},
		{name: "success, GraphQLErrors", httpCode: 200, body: qqlSingleErr, wantGqlErrors: true},
		{name: "success, Undecodable", httpCode: 200, body: invalidJSON, wantUnmarshalErr: true},
		{name: "error, Data", httpCode: 500, body: validData, wantNetworkError: true},
		{name: "error, GraphQLErrors", httpCode: 500, body: qqlSingleErr, wantNetworkError: true, wantGqlErrors: true},
		{name: "error, Undecodable", httpCode: 500, body: invalidJSON, wantNetworkError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := &Client{}
			err := c.parseResponse([]byte(tt.body), tt.httpCode, &fakeRes{})

			if tt.wantNil {
				require.NoError(t, err)

				return
			}

			errResponse, isErrorResponse := errors.AsType[*ErrorResponse](err)
			require.Equal(t, !tt.wantUnmarshalErr, isErrorResponse)

			if tt.wantUnmarshalErr {
				require.Error(t, err)

				return
			}

			require.Equal(t, tt.wantNetworkError, errResponse.NetworkError != nil)
			require.Equal(t, tt.wantGqlErrors, errResponse.GqlErrors != nil)
		})
	}
}

// An "errors" key that lists no error is not an error, whatever the status and
// ParseDataWhenErrors are.
func TestParseResponse_emptyErrorsAreNotErrors(t *testing.T) {
	t.Parallel()

	bodies := []struct {
		name string
		body string
	}{
		{name: "errors null", body: `{"data":{"something":"some data"},"errors":null}`},
		{name: "errors empty", body: `{"data":{"something":"some data"},"errors":[]}`},
	}

	for _, body := range bodies {
		for _, parseDataWhenErrors := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, ParseDataWhenErrors=%t, success", body.name, parseDataWhenErrors), func(t *testing.T) {
				t.Parallel()

				res := &fakeRes{}
				c := &Client{ParseDataWhenErrors: parseDataWhenErrors}

				require.NoError(t, c.parseResponse([]byte(body.body), 200, res))
				require.Equal(t, "some data", res.Something)
			})

			t.Run(fmt.Sprintf("%s, ParseDataWhenErrors=%t, error status", body.name, parseDataWhenErrors), func(t *testing.T) {
				t.Parallel()

				res := &fakeRes{}
				c := &Client{ParseDataWhenErrors: parseDataWhenErrors}

				err := c.parseResponse([]byte(body.body), 500, res)

				errResponse, isErrorResponse := errors.AsType[*ErrorResponse](err)
				require.True(t, isErrorResponse)
				require.NotNil(t, errResponse.NetworkError)
				require.Nil(t, errResponse.GqlErrors)
				require.Equal(t, "some data", res.Something)
			})
		}
	}

	t.Run("data that cannot be decoded is reported", func(t *testing.T) {
		t.Parallel()

		c := &Client{}
		err := c.parseResponse([]byte(`{"data":"notAnObject","errors":[]}`), 200, &fakeRes{})

		require.ErrorContains(t, err, "failed to decode data into response")

		_, isErrorResponse := errors.AsType[*ErrorResponse](err)
		require.False(t, isErrorResponse)
	})
}

func TestParseResponse(t *testing.T) {
	t.Parallel()
	t.Run("single error", func(t *testing.T) {
		t.Parallel()

		r := &fakeRes{}
		c := &Client{}
		err := c.parseResponse([]byte(qqlSingleErr), 200, r)

		expectedType := &ErrorResponse{}
		require.IsType(t, expectedType, err)

		gqlExpectedType := &gqlerror.List{}
		require.IsType(t, gqlExpectedType, err.(*ErrorResponse).GqlErrors)

		require.Nil(t, err.(*ErrorResponse).NetworkError)
	})

	t.Run("bad error format", func(t *testing.T) {
		t.Parallel()

		r := &fakeRes{}
		c := &Client{}
		err := c.parseResponse([]byte(withBadErrorsFormat), 200, r)

		expectedType := fmt.Errorf("%w", errors.New("some"))
		require.IsType(t, expectedType, err)
	})

	t.Run("network error with valid gql error response", func(t *testing.T) {
		t.Parallel()

		r := &fakeRes{}
		c := &Client{}
		err := c.parseResponse([]byte(qqlSingleErr), 400, r)

		expectedType := &ErrorResponse{}
		require.IsType(t, expectedType, err)

		netExpectedType := &HTTPError{}
		require.IsType(t, netExpectedType, err.(*ErrorResponse).NetworkError)

		gqlExpectedType := &gqlerror.List{}
		require.IsType(t, gqlExpectedType, err.(*ErrorResponse).GqlErrors)
	})

	t.Run("network error with not valid gql error response", func(t *testing.T) {
		t.Parallel()

		r := &fakeRes{}
		c := &Client{}
		err := c.parseResponse([]byte(invalidJSON), 500, r)

		expectedType := &ErrorResponse{}
		require.IsType(t, expectedType, err)

		netExpectedType := &HTTPError{}
		require.IsType(t, netExpectedType, err.(*ErrorResponse).NetworkError)

		require.Nil(t, err.(*ErrorResponse).GqlErrors)
	})

	t.Run("no error", func(t *testing.T) {
		t.Parallel()

		r := &fakeRes{}
		c := &Client{}
		err := c.parseResponse([]byte(validData), 200, r)

		require.Nil(t, err)
	})
}

func TestChainInterceptor(t *testing.T) {
	t.Parallel()

	someValue := 1
	parentContext := context.WithValue(context.TODO(), "parent", someValue)
	requestMessage := "hoge"
	responseMessage := "foo"
	parentGQLInfo := NewGQLRequestInfo(&Request{
		Query:         "query GQL {id}",
		OperationName: "GQL",
	})
	outputError := fmt.Errorf("some error")
	requireContextValue := func(t *testing.T, ctx context.Context, key string, msg ...any) {
		t.Helper()

		val := ctx.Value(key)
		require.NotNil(t, val, msg...)
		require.Equal(t, someValue, val, msg...)
	}

	req, err := http.NewRequestWithContext(parentContext, http.MethodPost, "https://hogehoge/graphql", bytes.NewBufferString(requestMessage))
	require.Nil(t, err)

	first := func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any, next RequestInterceptorFunc) error {
		requireContextValue(t, ctx, "parent", "first must know the parent context value")

		wrappedCtx := context.WithValue(ctx, "first", someValue)

		return next(wrappedCtx, req, gqlInfo, res)
	}

	second := func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any, next RequestInterceptorFunc) error {
		requireContextValue(t, ctx, "parent", "second must know the parent context value")
		requireContextValue(t, ctx, "first", "second must know the first context value")

		wrappedCtx := context.WithValue(ctx, "second", someValue)

		return next(wrappedCtx, req, gqlInfo, res)
	}

	invoker := func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any) error {
		requireContextValue(t, ctx, "parent", "invoker must know the parent context value")
		requireContextValue(t, ctx, "first", "invoker must know the first context value")
		requireContextValue(t, ctx, "second", "invoker must know the second context value")

		return outputError
	}

	chain := ChainInterceptor(first, second)
	err = chain(parentContext, req, parentGQLInfo, responseMessage, invoker)
	require.Equal(t, outputError, err, "chain must return invokers's error")
}

func Test_prepareMultipartFormBody(t *testing.T) {
	t.Parallel()

	t.Run("bad form field", func(t *testing.T) {
		t.Parallel()

		body := new(bytes.Buffer)
		formFields := []FormField{
			{
				Name:  "field",
				Value: make(chan struct{}),
			},
		}

		contentType, err := (&Client{}).prepareMultipartFormBody(context.Background(), body, formFields, []MultipartFilesGroup{})

		require.Equal(t, contentType, "")
		require.EqualError(t, err, "encode field: json: unsupported type: chan struct {}")
	})

	t.Run("no errors", func(t *testing.T) {
		t.Parallel()

		body := new(bytes.Buffer)
		formFields := []FormField{
			{
				Name:  "field",
				Value: "value",
			},
		}

		contentType, err := (&Client{}).prepareMultipartFormBody(context.Background(), body, formFields, []MultipartFilesGroup{})

		require.Contains(t, contentType, "multipart/form-data; boundary=")
		require.NoError(t, err)
	})

	t.Run("body is terminated exactly once", func(t *testing.T) {
		t.Parallel()

		body := new(bytes.Buffer)
		formFields := []FormField{{Name: "operations", Value: "value"}}
		files := []MultipartFilesGroup{{Files: []MultipartFile{{
			Index: 0,
			File:  graphql.Upload{Filename: "file.txt", File: bytes.NewReader([]byte("content"))},
		}}}}

		contentType, err := (&Client{}).prepareMultipartFormBody(context.Background(), body, formFields, files)
		require.NoError(t, err)

		boundary := strings.TrimPrefix(contentType, "multipart/form-data; boundary=")
		require.Equal(t, 1, strings.Count(body.String(), "--"+boundary+"--"), "closing boundary must appear once:\n%s", body.String())

		reader := multipart.NewReader(bytes.NewReader(body.Bytes()), boundary)

		var partNames []string

		for {
			part, err := reader.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}

			require.NoError(t, err)
			partNames = append(partNames, part.FormName())
		}

		require.Equal(t, []string{"operations", "0"}, partNames)
	})
}

// TestClassifyVariable goes through every row of the table on variableKind.
func TestClassifyVariable(t *testing.T) {
	t.Parallel()

	upload := graphql.Upload{Filename: "file.txt", File: bytes.NewReader([]byte("content"))}

	var nilUpload *graphql.Upload

	type inputWithUpload struct {
		Image graphql.Upload `json:"image"`
	}

	tests := []struct {
		name        string
		value       any
		want        variableKind
		wantUploads int
	}{
		{name: "an Upload is one file", value: upload, want: variableKindUpload, wantUploads: 1},
		{name: "a pointer to an Upload is one file", value: &upload, want: variableKindUpload, wantUploads: 1},
		{name: "a nil pointer to an Upload is JSON", value: nilUpload, want: variableKindJSON},
		{name: "a list of Upload pointers is a list of files", value: []*graphql.Upload{&upload, nil}, want: variableKindUploadList, wantUploads: 2},
		{name: "an empty list of Upload pointers is a list of files", value: []*graphql.Upload{}, want: variableKindUploadList},
		{name: "a nil list of Upload pointers is JSON", value: []*graphql.Upload(nil), want: variableKindJSON},
		{name: "nil is JSON", value: nil, want: variableKindJSON},
		{name: "a scalar is JSON", value: "val", want: variableKindJSON},
		{name: "a list of Upload values is not found", value: []graphql.Upload{upload}, want: variableKindJSON},
		{name: "an Upload in a struct is not found", value: inputWithUpload{Image: upload}, want: variableKindJSON},
		{name: "an Upload in a list of structs is not found", value: []*inputWithUpload{{Image: upload}}, want: variableKindJSON},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			kind, uploads := classifyVariable(tt.value)

			require.Equal(t, tt.want, kind)
			require.Len(t, uploads, tt.wantUploads)
		})
	}
}

// TestRequestBodyKindOf verifies that a variable holding files makes the body a
// multipart form, even when its list has no file.
func TestRequestBodyKindOf(t *testing.T) {
	t.Parallel()

	upload := graphql.Upload{Filename: "file.txt", File: bytes.NewReader([]byte("content"))}

	tests := []struct {
		name string
		vars map[string]any
		want requestBodyKind
	}{
		{name: "no variables", vars: nil, want: requestBodyKindJSON},
		{name: "no file", vars: map[string]any{"field": "val"}, want: requestBodyKindJSON},
		{name: "a nil file", vars: map[string]any{"file": (*graphql.Upload)(nil)}, want: requestBodyKindJSON},
		{name: "one file", vars: map[string]any{"field": "val", "file": upload}, want: requestBodyKindMultipartForm},
		{name: "a list of files", vars: map[string]any{"files": []*graphql.Upload{&upload}}, want: requestBodyKindMultipartForm},
		{name: "a list without a file", vars: map[string]any{"files": []*graphql.Upload{nil}}, want: requestBodyKindJSON},
		{name: "an empty list of files", vars: map[string]any{"files": []*graphql.Upload{}}, want: requestBodyKindJSON},
		{name: "a nil list of files", vars: map[string]any{"files": []*graphql.Upload(nil)}, want: requestBodyKindJSON},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			multipartFilesGroups, _, _ := parseMultipartFiles(tt.vars)

			require.Equal(t, tt.want, requestBodyKindOf(multipartFilesGroups))
		})
	}
}

func Test_parseMultipartFiles(t *testing.T) {
	t.Parallel()

	t.Run("no files in vars", func(t *testing.T) {
		t.Parallel()

		vars := map[string]any{
			"field":  "val",
			"field2": "val2",
		}

		multipartFilesGroups, mapping, varsMutated := parseMultipartFiles(vars)

		require.Contains(t, varsMutated, "field")
		require.Contains(t, varsMutated, "field2")
		require.Len(t, mapping, 0)
		require.Len(t, multipartFilesGroups, 0)
	})

	t.Run("has file in vars", func(t *testing.T) {
		t.Parallel()

		vars := map[string]any{
			"field": "val",
			"fieldFile": graphql.Upload{
				Filename: "file.txt",
				File:     bytes.NewReader([]byte("content")),
			},
		}

		multipartFilesGroups, mapping, varsMutated := parseMultipartFiles(vars)

		require.Contains(t, varsMutated, "field")
		require.Contains(t, varsMutated, "fieldFile")

		fieldFile, ok := varsMutated["fieldFile"]
		if !ok {
			t.Fatal("fieldFile must present!")
		}

		require.Len(t, mapping, 1)
		require.Len(t, multipartFilesGroups, 1)
		require.Equal(t, multipartFilesGroups[0].IsMultiple, false)
		require.Len(t, multipartFilesGroups[0].Files, 1)
		require.Nil(t, fieldFile)
	})

	t.Run("has optional file in vars", func(t *testing.T) {
		t.Parallel()

		vars := map[string]any{
			"field": "val",
			"fieldFile": &graphql.Upload{
				Filename: "file.txt",
				File:     bytes.NewReader([]byte("content")),
			},
		}

		multipartFilesGroups, mapping, varsMutated := parseMultipartFiles(vars)

		require.Contains(t, varsMutated, "field")
		require.Contains(t, varsMutated, "fieldFile")

		fieldFile, ok := varsMutated["fieldFile"]
		if !ok {
			t.Fatal("fieldFile must present!")
		}

		require.Len(t, mapping, 1)
		require.Len(t, multipartFilesGroups, 1)
		require.Equal(t, multipartFilesGroups[0].IsMultiple, false)
		require.Len(t, multipartFilesGroups[0].Files, 1)
		require.Nil(t, fieldFile)
	})

	t.Run("has no optional file in vars", func(t *testing.T) {
		t.Parallel()

		vars := map[string]any{
			"field":     "val",
			"fieldFile": nil,
		}

		multipartFilesGroups, mapping, varsMutated := parseMultipartFiles(vars)

		require.Contains(t, varsMutated, "field")
		require.Contains(t, varsMutated, "fieldFile")

		fieldFile, ok := varsMutated["fieldFile"]
		if !ok {
			t.Fatal("fieldFile must present!")
		}

		require.Len(t, mapping, 0)
		require.Len(t, multipartFilesGroups, 0)
		require.Nil(t, fieldFile)
	})

	t.Run("has few files in vars", func(t *testing.T) {
		t.Parallel()

		vars := map[string]any{
			"field": "val",
			"fieldFiles": []*graphql.Upload{
				{
					Filename: "file.txt",
					File:     bytes.NewReader([]byte("content")),
				},
				{
					Filename: "file2.txt",
					File:     bytes.NewReader([]byte("content file2")),
				},
			},
		}

		multipartFilesGroups, mapping, varsMutated := parseMultipartFiles(vars)

		require.Contains(t, varsMutated, "field")
		require.Contains(t, varsMutated, "fieldFiles")

		fieldFiles, ok := varsMutated["fieldFiles"]
		if !ok {
			t.Fatal("fieldFile must present!")
		}

		require.Len(t, mapping, 2)
		require.Len(t, multipartFilesGroups, 1)
		require.Equal(t, multipartFilesGroups[0].IsMultiple, true)
		require.Len(t, multipartFilesGroups[0].Files, 2)
		require.ElementsMatch(t, fieldFiles, make([]struct{}, 2))
	})

	t.Run("has a nil file in files", func(t *testing.T) {
		t.Parallel()

		vars := map[string]any{
			"fieldFiles": []*graphql.Upload{
				{
					Filename: "file.txt",
					File:     bytes.NewReader([]byte("content")),
				},
				nil,
			},
		}

		var (
			multipartFilesGroups []MultipartFilesGroup
			mapping              map[string][]string
			varsMutated          map[string]any
		)

		require.NotPanics(t, func() {
			multipartFilesGroups, mapping, varsMutated = parseMultipartFiles(vars)
		})

		require.Equal(t, map[string][]string{"0": {"variables.fieldFiles.0"}}, mapping)
		require.Len(t, multipartFilesGroups, 1)
		require.Len(t, multipartFilesGroups[0].Files, 1)
		require.Equal(t, 0, multipartFilesGroups[0].Files[0].Index)
		require.Equal(t, []any{struct{}{}, nil}, varsMutated["fieldFiles"])
	})

	t.Run("has no file in files", func(t *testing.T) {
		t.Parallel()

		for _, fieldFiles := range [][]*graphql.Upload{nil, {}, {nil}} {
			multipartFilesGroups, mapping, _ := parseMultipartFiles(map[string]any{"fieldFiles": fieldFiles})

			require.Empty(t, mapping)
			require.Empty(t, multipartFilesGroups)
		}
	})

	t.Run("keeps a nil list of files", func(t *testing.T) {
		t.Parallel()

		_, _, varsMutated := parseMultipartFiles(map[string]any{"fieldFiles": []*graphql.Upload(nil)})

		require.Equal(t, []*graphql.Upload(nil), varsMutated["fieldFiles"])
	})

	t.Run("does not modify the caller's vars", func(t *testing.T) {
		t.Parallel()

		upload := graphql.Upload{Filename: "file.txt", File: bytes.NewReader([]byte("content"))}
		vars := map[string]any{
			"field":      "val",
			"fieldFile":  upload,
			"fieldFiles": []*graphql.Upload{&upload},
		}

		_, _, varsForRequest := parseMultipartFiles(vars)

		require.Nil(t, varsForRequest["fieldFile"])
		require.Equal(t, upload, vars["fieldFile"], "the caller's map must keep the upload")
		require.Equal(t, []*graphql.Upload{&upload}, vars["fieldFiles"], "the caller's map must keep the uploads")
	})
}

type Number int64

const (
	NumberOne Number = 1
	NumberTwo Number = 2
)

func (n *Number) UnmarshalGQL(v any) error {
	str, ok := v.(string)
	if !ok {
		return fmt.Errorf("enums must be strings")
	}

	switch str {
	case "ONE":
		*n = NumberOne
	case "TWO":
		*n = NumberTwo
	default:
		return fmt.Errorf("Number not found Type: %s", str)
	}

	return nil
}

func (n Number) MarshalGQL(w io.Writer) {
	var str string

	switch n {
	case NumberOne:
		str = "ONE"
	case NumberTwo:
		str = "TWO"
	}

	fmt.Fprint(w, strconv.Quote(str))
}

type ContextNumber int64

const (
	ContextNumberOne ContextNumber = 1
	ContextNumberTwo ContextNumber = 2
)

func (n *ContextNumber) UnmarshalGQLContext(_ context.Context, v any) error {
	str, ok := v.(string)
	if !ok {
		return fmt.Errorf("enums must be strings")
	}

	switch str {
	case "ONE":
		*n = ContextNumberOne
	case "TWO":
		*n = ContextNumberTwo
	default:
		return fmt.Errorf("Number not found Type: %s", str)
	}

	return nil
}

func (n ContextNumber) MarshalGQLContext(_ context.Context, w io.Writer) error {
	var str string

	switch n {
	case ContextNumberOne:
		str = "ONE"
	case ContextNumberTwo:
		str = "TWO"
	default:
		return fmt.Errorf("Number not found Type: %d", n)
	}

	fmt.Fprint(w, strconv.Quote(str))

	return nil
}

func TestMarshalJSONValueType(t *testing.T) {
	t.Parallel()

	testDate := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)

	type args struct {
		v any
	}

	tests := []struct {
		name    string
		args    args
		want    []byte
		wantErr bool
	}{
		{
			name: "marshal NumberOne",
			args: args{
				v: NumberOne,
			},
			want: []byte(`"ONE"`),
		},
		{
			name: "marshal bool",
			args: args{
				v: true,
			},
			want: []byte("true"),
		},
		{
			name: "marshal int",
			args: args{
				v: 1,
			},
			want: []byte("1"),
		},
		{
			name: "marshal string",
			args: args{
				v: "string",
			},
			want: []byte(`"string"`),
		},
		{
			name: "marshal nil",
			args: args{
				v: nil,
			},
			want: []byte("null"),
		},
		{
			name: "marshal map with MarshalGQL",
			args: args{
				v: map[Number]string{
					NumberOne: "ONE",
				},
			},
			want: []byte(`{"ONE":"ONE"}`),
		},
		{
			name: "marshal map with MarshalGQLContext",
			args: args{
				v: map[ContextNumber]string{
					ContextNumberOne: "ONE",
				},
			},
			want: []byte(`{"ONE":"ONE"}`),
		},
		{
			name: "marshal slice with MarshalGQL",
			args: args{
				v: []Number{NumberOne, NumberTwo},
			},
			want: []byte(`["ONE","TWO"]`),
		},
		{
			name: "marshal slice with MarshalGQLContext",
			args: args{
				v: []ContextNumber{ContextNumberOne, ContextNumberTwo},
			},
			want: []byte(`["ONE","TWO"]`),
		},
		{
			name: "marshal time.Time",
			args: args{
				v: testDate,
			},
			want: []byte(`"2021-01-01T00:00:00Z"`),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MarshalJSON(context.Background(), tt.args.v)
			if (err != nil) != tt.wantErr {
				t.Errorf("MarshalJSON() error = %v, wantErr %v", err, tt.wantErr)

				return
			}

			if !cmp.Equal(tt.want, got) {
				t.Errorf("MarshalJSON() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestMarshalJSON(t *testing.T) {
	t.Parallel()

	type Example struct {
		Name   string `json:"name"`
		Number Number `json:"number"`
	}

	var b *Number

	// example nested struct
	type WhereInput struct {
		Not *WhereInput `json:"not,omitempty"`
		ID  *string     `json:"id,omitempty"`
	}

	testID := "1"

	// example with omitted fields
	type Input struct {
		ID   string   `json:"id"`
		Tags []string `json:"tags,omitempty"`
	}

	testDate := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)

	type args struct {
		v any
	}

	tests := []struct {
		name    string
		args    args
		want    []byte
		wantErr bool
	}{
		{
			name: "marshal NumberOne",
			args: args{
				v: map[string]any{"input": NumberOne},
			},
			want: []byte(`{"input":"ONE"}`),
		},
		{
			name: "marshal NumberTwo",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"input": NumberTwo,
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"input":"TWO"}}`),
		},
		{
			name: "marshal nested",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"where": WhereInput{
							Not: &WhereInput{
								ID: &testID,
							},
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"where":{"not":{"id":"1"}}}}`),
		},
		{
			name: "marshal nil",
			args: args{
				v: Request{
					OperationName: "query",
					Variables: map[string]any{
						"v": b,
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"","variables":{"v":null}}`),
		},
		{
			name: "marshal a struct with custom marshaler",
			args: args{
				v: Example{
					Name:   "John",
					Number: NumberOne,
				},
			},
			want: []byte(`{"name":"John","number":"ONE"}`),
		},
		{
			name: "marshal map with custom marshaler",
			args: args{
				v: map[string]any{
					"number": NumberOne,
					"example2": &Example{
						Name:   "John",
						Number: NumberOne,
					},
				},
			},
			want: []byte(`{"example2":{"name":"John","number":"ONE"},"number":"ONE"}`),
		},
		{
			name: "marshal time.Time",
			args: args{
				v: struct {
					Time *time.Time `json:"time"`
				}{
					Time: &testDate,
				},
			},
			want: []byte(`{"time":"2021-01-01T00:00:00Z"}`),
		},
		{
			name: "marshal omitted fields",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"input": Input{
							ID: "1",
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"input":{"id":"1"}}}`),
		},
		{
			name: "marshal fields",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"input": Input{
							ID:   "1",
							Tags: []string{"tag1", "tag2"},
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"input":{"id":"1", "tags":["tag1","tag2"]}}}`),
		},
		{
			name: "marshal time.Time",
			args: args{
				v: struct {
					T struct {
						Time time.Time `json:"time"`
					}
				}{
					T: struct {
						Time time.Time `json:"time"`
					}{
						Time: testDate,
					},
				},
			},
			want: []byte(`{"T":{"time":"2021-01-01T00:00:00Z"}}`),
		},
		{
			name: "marshal uuid",
			args: args{
				v: struct {
					T struct {
						UUID uuid.UUID `json:"uuid"`
					}
				}{
					T: struct {
						UUID uuid.UUID `json:"uuid"`
					}{
						UUID: uuid.MustParse("0bd42821-463a-4224-a41b-c5861fc91268"),
					},
				},
			},
			want: []byte(`{"T":{"uuid":"0bd42821-463a-4224-a41b-c5861fc91268"}}`),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MarshalJSON(context.Background(), tt.args.v)
			if (err != nil) != tt.wantErr {
				t.Errorf("MarshalJSON() error = %v, wantErr %v", err, tt.wantErr)

				return
			}

			var gotMap, wantMap map[string]any

			err = json.Unmarshal(got, &gotMap)
			if err != nil {
				t.Errorf("Failed to unmarshal 'got': %s", string(got))
				return
			}

			err = json.Unmarshal(tt.want, &wantMap)
			if err != nil {
				t.Errorf("Failed to unmarshal err: %s", err)
				return
			}

			if !cmp.Equal(gotMap, wantMap) {
				t.Errorf("MarshalJSON() got = %v, want %v", gotMap, wantMap)
			}
		})
	}
}

func TestMarshalOmittableJSON(t *testing.T) {
	t.Parallel()

	type Example struct {
		Name   graphql.Omittable[string] `json:"name"`
		Number graphql.Omittable[Number] `json:"number,omitzero"`
	}

	type ContextExample struct {
		Name   graphql.Omittable[string]        `json:"name"`
		Number graphql.Omittable[ContextNumber] `json:"number,omitzero"`
	}

	// example nested struct
	type WhereInput struct {
		Not graphql.Omittable[*WhereInput] `json:"not,omitzero"`
		ID  graphql.Omittable[*string]     `json:"id,omitzero"`
	}

	testID := "1"

	// example with omitted fields
	type Input struct {
		ID   graphql.Omittable[string]   `json:"id,omitzero"`
		Tags graphql.Omittable[[]string] `json:"tags,omitzero"`
	}

	testDate := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)

	type args struct {
		v any
	}

	tests := []struct {
		name    string
		args    args
		want    []byte
		wantErr bool
	}{
		{
			name: "marshal nested",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"where": WhereInput{
							Not: graphql.OmittableOf(&WhereInput{
								ID:  graphql.OmittableOf(&testID),
								Not: graphql.OmittableOf[*WhereInput](nil),
							}),
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"where":{"not":{"not":null,"id":"1"}}}}`),
		},
		{
			name: "marshal nested - Omittable.IsSet=true",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"where": WhereInput{
							Not: graphql.OmittableOf(&WhereInput{
								ID: func() graphql.Omittable[*string] {
									var a *string
									return graphql.OmittableOf(a)
								}(),
								Not: graphql.OmittableOf[*WhereInput](nil),
							}),
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"where":{"not":{"not":null,"id":null}}}}`),
		},
		{
			name: "marshal nested - Omittable.IsSet=false",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"where": WhereInput{
							Not: graphql.Omittable[*WhereInput]{},
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"where":{}}}`),
		},
		{
			name: "marshal a struct with custom marshaler - not set Omittable",
			args: args{
				v: Example{},
			},
			want: []byte(`{"name":""}`),
		},
		{
			name: "marshal a struct with custom marshaler",
			args: args{
				v: Example{
					Name:   graphql.OmittableOf("John"),
					Number: graphql.OmittableOf(NumberOne),
				},
			},
			want: []byte(`{"name":"John","number":"ONE"}`),
		},
		{
			name: "marshal a struct with custom marshaler Name is not omitempty, Number is omitempty - Omittable.IsSet=false",
			args: args{
				v: Example{
					Name:   graphql.Omittable[string]{},
					Number: graphql.Omittable[Number]{},
				},
			},
			want: []byte(`{"name":""}`),
		},
		{
			name: "marshal map with custom marshaler",
			args: args{
				v: map[string]any{
					"number": NumberOne,
					"example2": &Example{
						Name:   graphql.OmittableOf("John"),
						Number: graphql.OmittableOf(NumberOne),
					},
				},
			},
			want: []byte(`{"example2":{"name":"John","number":"ONE"},"number":"ONE"}`),
		},
		{
			name: "marshal map with custom marshaler - Omittable.IsSet=true",
			args: args{
				v: map[string]any{
					"number":   NumberOne,
					"example2": nil,
				},
			},
			want: []byte(`{"example2":null,"number":"ONE"}`),
		},
		{
			name: "marshal map with custom marshaler - Omittable.IsSet=false",
			args: args{
				v: map[string]any{
					"number":   NumberOne,
					"example2": graphql.Omittable[*Example]{}, // no omitempty
				},
			},
			want: []byte(`{"example2":null,"number":"ONE"}`),
		},
		{
			name: "marshal a struct with custom marshaler context - not set Omittable",
			args: args{
				v: ContextExample{},
			},
			want: []byte(`{"name":""}`),
		},
		{
			name: "marshal a struct with custom marshaler context",
			args: args{
				v: ContextExample{
					Name:   graphql.OmittableOf("John"),
					Number: graphql.OmittableOf(ContextNumberOne),
				},
			},
			want: []byte(`{"name":"John","number":"ONE"}`),
		},
		{
			name: "marshal a struct with custom marshaler context Name is not omitempty, Number is omitempty - Omittable.IsSet=false",
			args: args{
				v: ContextExample{
					Name:   graphql.Omittable[string]{},
					Number: graphql.Omittable[ContextNumber]{},
				},
			},
			want: []byte(`{"name":""}`),
		},
		{
			name: "marshal map with custom marshaler context",
			args: args{
				v: map[string]any{
					"number": ContextNumberOne,
					"example2": &ContextExample{
						Name:   graphql.OmittableOf("John"),
						Number: graphql.OmittableOf(ContextNumberOne),
					},
				},
			},
			want: []byte(`{"example2":{"name":"John","number":"ONE"},"number":"ONE"}`),
		},
		{
			name: "marshal map with custom marshaler - Omittable.IsSet=true",
			args: args{
				v: map[string]any{
					"number":   ContextNumberOne,
					"example2": nil,
				},
			},
			want: []byte(`{"example2":null,"number":"ONE"}`),
		},
		{
			name: "marshal map with custom marshaler contextt - Omittable.IsSet=false",
			args: args{
				v: map[string]any{
					"number":   ContextNumberOne,
					"example2": graphql.Omittable[*ContextExample]{}, // no omitempty
				},
			},
			want: []byte(`{"example2":null,"number":"ONE"}`),
		},
		{
			name: "marshal time.Time",
			args: args{
				v: struct {
					Time graphql.Omittable[*time.Time] `json:"time,omitempty"`
				}{
					Time: graphql.OmittableOf(&testDate),
				},
			},
			want: []byte(`{"time":"2021-01-01T00:00:00Z"}`),
		},
		{
			name: "marshal time.Time - Omittable.IsSet=true",
			args: args{
				v: struct {
					Time graphql.Omittable[*time.Time] `json:"time,omitempty"`
				}{
					Time: func() graphql.Omittable[*time.Time] {
						var a *time.Time
						return graphql.OmittableOf(a)
					}(),
				},
			},
			want: []byte(`{"time":null}`),
		},
		{
			name: "marshal time.Time - Omittable.IsSet=false",
			args: args{
				v: struct {
					Time graphql.Omittable[*time.Time] `json:"time,omitempty"`
				}{
					Time: graphql.Omittable[*time.Time]{},
				},
			},
			want: []byte(`{"time":null}`),
		},
		{
			name: "marshal omitted fields",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"input": Input{
							ID: graphql.OmittableOf("1"),
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"input":{"id":"1"}}}`),
		},
		{
			name: "marshal omitted fields - Omittable.IsSet=true",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"input": Input{
							ID: func() graphql.Omittable[string] {
								var a string
								return graphql.OmittableOf(a)
							}(),
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"input":{"id":""}}}`),
		},
		{
			name: "marshal omitted fields - Omittable.IsSet=false",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"input": Input{
							ID: graphql.Omittable[string]{},
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"input":{}}}`),
		},
		{
			name: "marshal fields",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"input": Input{
							ID:   graphql.OmittableOf("1"),
							Tags: graphql.OmittableOf([]string{"tag1", "tag2"}),
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"input":{"id":"1","tags":["tag1","tag2"]}}}`),
		},
		{
			name: "marshal fields - Omittable.IsSet=true",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"input": Input{
							ID: graphql.OmittableOf("1"),
							Tags: func() graphql.Omittable[[]string] {
								var a []string
								return graphql.OmittableOf(a)
							}(),
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"input":{"id":"1","tags":null}}}`),
		},
		{
			name: "marshal fields - Omittable.IsSet=false",
			args: args{
				v: Request{
					OperationName: "query",
					Query:         `query ($input: Number!) { input }`,
					Variables: map[string]any{
						"input": Input{
							ID:   graphql.OmittableOf("1"),
							Tags: graphql.Omittable[[]string]{},
						},
					},
				},
			},
			want: []byte(`{"operationName":"query","query":"query ($input: Number!) { input }","variables":{"input":{"id":"1"}}}`),
		},
		{
			name: "marshal time.Time",
			args: args{
				v: struct {
					T struct {
						Time graphql.Omittable[time.Time] `json:"time,omitempty"`
					}
				}{
					T: struct {
						Time graphql.Omittable[time.Time] `json:"time,omitempty"`
					}{
						Time: graphql.OmittableOf(testDate),
					},
				},
			},
			want: []byte(`{"T":{"time":"2021-01-01T00:00:00Z"}}`),
		},
		{
			name: "marshal time.Time - Omittable.IsSet=true",
			args: args{
				v: struct {
					T struct {
						Time graphql.Omittable[time.Time] `json:"time,omitempty"`
					}
				}{
					T: struct {
						Time graphql.Omittable[time.Time] `json:"time,omitempty"`
					}{
						Time: graphql.OmittableOf(time.Time{}),
					},
				},
			},
			want: []byte(`{"T":{"time":"0001-01-01T00:00:00Z"}}`),
		},
		{
			name: "marshal time.Time omitzero - Omittable.IsSet=false",
			args: args{
				v: struct {
					T struct {
						Time graphql.Omittable[time.Time] `json:"time,omitzero"`
					}
				}{
					T: struct {
						Time graphql.Omittable[time.Time] `json:"time,omitzero"`
					}{
						Time: graphql.Omittable[time.Time]{},
					},
				},
			},
			want: []byte(`{"T":{}}`),
		},
		{
			name: "marshal time.Time omitempty - Omittable.IsSet=false",
			args: args{
				v: struct {
					T struct {
						Time graphql.Omittable[time.Time] `json:"time,omitempty"`
					}
				}{
					T: struct {
						Time graphql.Omittable[time.Time] `json:"time,omitempty"`
					}{
						Time: graphql.Omittable[time.Time]{},
					},
				},
			},
			want: []byte(`{"T":{"time":"0001-01-01T00:00:00Z"}}`),
		},
		{
			name: "marshal time.Time omitzero - Omittable.IsSet=false",
			args: args{
				v: struct {
					T struct {
						Time graphql.Omittable[time.Time] `json:"time,omitzero"`
					}
				}{
					T: struct {
						Time graphql.Omittable[time.Time] `json:"time,omitzero"`
					}{
						Time: graphql.Omittable[time.Time]{},
					},
				},
			},
			want: []byte(`{"T":{}}`),
		},
		{
			name: "marshal uuid",
			args: args{
				v: struct {
					T struct {
						UUID graphql.Omittable[uuid.UUID] `json:"uuid,omitempty"`
					}
				}{
					T: struct {
						UUID graphql.Omittable[uuid.UUID] `json:"uuid,omitempty"`
					}{
						UUID: graphql.OmittableOf(uuid.MustParse("0bd42821-463a-4224-a41b-c5861fc91268")),
					},
				},
			},
			want: []byte(`{"T":{"uuid":"0bd42821-463a-4224-a41b-c5861fc91268"}}`),
		},
		{
			name: "marshal uuid - Omittable.IsSet=true",
			args: args{
				v: struct {
					T struct {
						UUID graphql.Omittable[uuid.UUID] `json:"uuid,omitempty"`
					}
				}{
					T: struct {
						UUID graphql.Omittable[uuid.UUID] `json:"uuid,omitempty"`
					}{
						UUID: graphql.OmittableOf(uuid.UUID{}),
					},
				},
			},
			want: []byte(`{"T":{"uuid":"00000000-0000-0000-0000-000000000000"}}`),
		},
		{
			name: "marshal uuid omitzero - Omittable.IsSet=false",
			args: args{
				v: struct {
					T struct {
						UUID graphql.Omittable[uuid.UUID] `json:"uuid,omitzero"`
					}
				}{
					T: struct {
						UUID graphql.Omittable[uuid.UUID] `json:"uuid,omitzero"`
					}{
						UUID: graphql.Omittable[uuid.UUID]{},
					},
				},
			},
			want: []byte(`{"T":{}}`),
		},
		{
			name: "marshal uuid omitempty - Omittable.IsSet=false",
			args: args{
				v: struct {
					T struct {
						UUID graphql.Omittable[uuid.UUID] `json:"uuid,omitempty"`
					}
				}{
					T: struct {
						UUID graphql.Omittable[uuid.UUID] `json:"uuid,omitempty"`
					}{
						UUID: graphql.Omittable[uuid.UUID]{},
					},
				},
			},
			want: []byte(`{"T":{"uuid":"00000000-0000-0000-0000-000000000000"}}`),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MarshalJSON(context.Background(), tt.args.v)
			if (err != nil) != tt.wantErr {
				t.Errorf("MarshalJSON() error = %v, wantErr %v", err, tt.wantErr)

				return
			}

			// Compare structurally: key order is not part of the contract.
			var gotJSON, wantJSON any
			require.NoError(t, json.Unmarshal(got, &gotJSON))
			require.NoError(t, json.Unmarshal(tt.want, &wantJSON))

			if diff := cmp.Diff(wantJSON, gotJSON); diff != "" {
				t.Errorf("MarshalJSON()\n%vwant:%s\n got:%s\n", diff, tt.want, got)
			}
		})
	}
}

func TestUnsafeChainInterceptor(t *testing.T) {
	t.Run("should modify values through interceptors", func(t *testing.T) {
		// Prepare test values
		originalCtx := context.Background()
		originalReq, _ := http.NewRequest(http.MethodPost, "http://example.com", nil)
		originalGqlInfo := &GQLRequestInfo{
			Request: &Request{Query: "original"},
		}
		originalRes := "original"

		// First interceptor: Add value to context
		interceptor1 := func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any, next RequestInterceptorFunc) error {
			ctx = context.WithValue(ctx, "key1", "value1")
			return next(ctx, req, gqlInfo, res)
		}

		// Second interceptor: Modify request header
		interceptor2 := func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any, next RequestInterceptorFunc) error {
			req.Header.Set("X-Test", "test-value")
			return next(ctx, req, gqlInfo, res)
		}

		// Third interceptor: Modify GQLInfo and response
		interceptor3 := func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any, next RequestInterceptorFunc) error {
			gqlInfo.Request.Query = "modified"
			return next(ctx, req, gqlInfo, "modified")
		}

		// Final handler: Verify modified values
		finalHandler := func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any) error {
			// Verify context
			if v := ctx.Value("key1"); v != "value1" {
				t.Errorf("context value not propagated, got %v", v)
			}

			// Verify request header
			if v := req.Header.Get("X-Test"); v != "test-value" {
				t.Errorf("request header not modified, got %v", v)
			}

			// Verify GQLInfo
			if gqlInfo.Request.Query != "modified" {
				t.Errorf("GQLInfo not modified, got %v", gqlInfo.Request.Query)
			}

			// Verify response
			if res != "modified" {
				t.Errorf("response not modified, got %v", res)
			}

			return nil
		}

		// Create interceptor chain
		chain := UnsafeChainInterceptor(interceptor1, interceptor2, interceptor3)

		// Execute chain
		err := chain(originalCtx, originalReq, originalGqlInfo, originalRes, finalHandler)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("should properly propagate errors", func(t *testing.T) {
		expectedError := errors.New("test error")

		// Interceptor that returns an error
		errorInterceptor := func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any, next RequestInterceptorFunc) error {
			return expectedError
		}

		// Create chain
		chain := UnsafeChainInterceptor(errorInterceptor)

		// Execute chain
		err := chain(
			context.Background(),
			&http.Request{},
			&GQLRequestInfo{},
			nil,
			func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any) error {
				return nil
			},
		)

		if err != expectedError {
			t.Errorf("expected error %v, got %v", expectedError, err)
		}
	})

	t.Run("should execute interceptors in correct order", func(t *testing.T) {
		var order []int

		// Create interceptors that record execution order
		makeInterceptor := func(id int) RequestInterceptor {
			return func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any, next RequestInterceptorFunc) error {
				order = append(order, id)
				err := next(ctx, req, gqlInfo, res)

				order = append(order, -id) // Record return order as well

				return err
			}
		}

		// Create chain
		chain := UnsafeChainInterceptor(makeInterceptor(1), makeInterceptor(2), makeInterceptor(3))

		// Execute chain
		_ = chain(
			context.Background(),
			&http.Request{},
			&GQLRequestInfo{},
			nil,
			func(ctx context.Context, req *http.Request, gqlInfo *GQLRequestInfo, res any) error {
				order = append(order, 0) // Record execution of final handler
				return nil
			},
		)

		// Expected execution order: 1 -> 2 -> 3 -> 0 -> -3 -> -2 -> -1
		expected := []int{1, 2, 3, 0, -3, -2, -1}
		if !reflect.DeepEqual(order, expected) {
			t.Errorf("unexpected execution order\nexpected: %v\ngot: %v", expected, order)
		}
	})
}

func TestEncoderNilSliceAsEmptyArray(t *testing.T) {
	t.Parallel()

	type input struct {
		Items    []string  `json:"items"`
		Optional []string  `json:"optional,omitempty"`
		Ptr      *[]string `json:"ptr"`
	}

	tests := []struct {
		name                 string
		nilSliceAsEmptyArray bool
		v                    any
		want                 string
	}{
		{
			name:                 "nil slice encodes as null by default",
			nilSliceAsEmptyArray: false,
			v:                    []string(nil),
			want:                 `null`,
		},
		{
			name:                 "nil slice encodes as empty array when enabled",
			nilSliceAsEmptyArray: true,
			v:                    []string(nil),
			want:                 `[]`,
		},
		{
			name:                 "empty slice encodes as empty array regardless of the flag",
			nilSliceAsEmptyArray: false,
			v:                    []string{},
			want:                 `[]`,
		},
		{
			name:                 "nil slice struct field encodes as null by default",
			nilSliceAsEmptyArray: false,
			v:                    input{},
			want:                 `{"items":null,"ptr":null}`,
		},
		{
			name:                 "nil slice struct field encodes as empty array when enabled",
			nilSliceAsEmptyArray: true,
			v:                    input{},
			want:                 `{"items":[],"ptr":null}`,
		},
		{
			name:                 "omitempty still skips nil slice fields when enabled",
			nilSliceAsEmptyArray: true,
			v:                    input{Items: []string{"a"}},
			want:                 `{"items":["a"],"ptr":null}`,
		},
		{
			name:                 "nested nil slices encode as empty arrays when enabled",
			nilSliceAsEmptyArray: true,
			v:                    [][]int{nil, {1}},
			want:                 `[[],[1]]`,
		},
		{
			name:                 "nil map value slice encodes as empty array when enabled",
			nilSliceAsEmptyArray: true,
			v:                    map[string][]int{"a": nil},
			want:                 `{"a":[]}`,
		},
		{
			name:                 "nil pointer to slice encodes as null even when enabled",
			nilSliceAsEmptyArray: true,
			v:                    (*[]string)(nil),
			want:                 `null`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			encoder := &Encoder{NilSliceAsEmptyArray: tt.nilSliceAsEmptyArray}

			got, err := encoder.Encode(reflect.ValueOf(tt.v))
			require.NoError(t, err)
			require.Equal(t, tt.want, string(got))
		})
	}
}

type captureHTTPClient struct {
	body        []byte
	contentType string
}

func (c *captureHTTPClient) Do(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}

	c.body = body
	c.contentType = req.Header.Get("Content-Type")

	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewBufferString(validData)),
		Header:     http.Header{},
	}, nil
}

func (c *captureHTTPClient) Post(_, _ string, _ io.Reader) (*http.Response, error) {
	return nil, errors.New("unexpected call")
}

func TestClientPostEncodeNilSliceAsEmptyArray(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		options *Options
		want    string
	}{
		{
			name:    "nil slice variable is sent as null by default",
			options: nil,
			want:    `{"query":"mutation { noop }","variables":{"ids":null},"operationName":"Noop"}`,
		},
		{
			name:    "nil slice variable is sent as empty array when the option is enabled",
			options: &Options{EncodeNilSliceAsEmptyArray: true},
			want:    `{"query":"mutation { noop }","variables":{"ids":[]},"operationName":"Noop"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			httpClient := &captureHTTPClient{}
			client := NewClient(httpClient, "https://example.com/graphql", tt.options)

			res := &fakeRes{}
			err := client.Post(context.Background(), "Noop", "mutation { noop }", res, map[string]any{"ids": []string(nil)})
			require.NoError(t, err)
			require.JSONEq(t, tt.want, string(httpClient.body))
		})
	}
}

func TestMarshalJSONNumber(t *testing.T) {
	t.Parallel()

	type PriceInput struct {
		Price json.Number `json:"price"`
	}

	type OptionalPriceInput struct {
		Price json.Number `json:"price,omitempty"`
	}

	type PointerPriceInput struct {
		Price *json.Number `json:"price"`
	}

	fractionalPrice := json.Number("1100.55")

	tests := []struct {
		name    string
		v       any
		want    []byte
		wantErr bool
	}{
		{
			name: "integer json.Number",
			v:    PriceInput{Price: json.Number("1100")},
			want: []byte(`{"price":1100}`),
		},
		{
			name: "fractional json.Number",
			v:    PriceInput{Price: json.Number("1100.55")},
			want: []byte(`{"price":1100.55}`),
		},
		{
			name: "negative exponent json.Number",
			v:    PriceInput{Price: json.Number("-1.5e3")},
			want: []byte(`{"price":-1.5e3}`),
		},
		{
			name: "top-level json.Number",
			v:    json.Number("42"),
			want: []byte(`42`),
		},
		{
			name: "json.Number nested in map",
			v:    map[string]any{"input": map[string]any{"price": json.Number("1100.55")}},
			want: []byte(`{"input":{"price":1100.55}}`),
		},
		{
			name: "json.Number nested in slice",
			v:    []json.Number{json.Number("1"), json.Number("2.5")},
			want: []byte(`[1,2.5]`),
		},
		{
			name: "pointer to json.Number",
			v:    PointerPriceInput{Price: &fractionalPrice},
			want: []byte(`{"price":1100.55}`),
		},
		{
			name: "nil pointer to json.Number",
			v:    PointerPriceInput{},
			want: []byte(`{"price":null}`),
		},
		{
			name: "empty json.Number is encoded as 0 like encoding/json",
			v:    PriceInput{},
			want: []byte(`{"price":0}`),
		},
		{
			name: "empty json.Number is omitted with omitempty",
			v:    OptionalPriceInput{},
			want: []byte(`{}`),
		},
		{
			name:    "invalid json.Number returns an error",
			v:       PriceInput{Price: json.Number("abc")},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MarshalJSON(context.Background(), tt.v)
			stdlibGot, stdlibErr := json.Marshal(tt.v)

			if tt.wantErr {
				require.Error(t, err)
				require.Error(t, stdlibErr)

				return
			}

			require.NoError(t, err)
			require.Equal(t, string(tt.want), string(got))

			// clientv2.MarshalJSON must agree with encoding/json on json.Number handling.
			require.NoError(t, stdlibErr)
			require.Equal(t, string(stdlibGot), string(got))
		})
	}
}

func TestMarshalJSONFloat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input any
		want  string
	}{
		{
			name:  "whole number float encoded without decimal point",
			input: float64(1),
			want:  "1",
		},
		{
			name:  "negative whole number float encoded without decimal point",
			input: float64(-1),
			want:  "-1",
		},
		{
			name:  "zero encoded as 0",
			input: float64(0),
			want:  "0",
		},
		{
			name:  "fractional value keeps decimal point",
			input: float64(1.5),
			want:  "1.5",
		},
		{
			name:  "float32 value does not gain spurious precision from float64 conversion",
			input: float32(0.1),
			want:  "0.1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MarshalJSON(context.Background(), tt.input)
			require.NoError(t, err)
			require.Equal(t, tt.want, string(got))
		})
	}
}

// TestClientPostMultipartUsesClientEncoder verifies that the operations part of a
// multipart request is encoded with the same rules as a JSON request body:
// MarshalGQL scalars and the EncodeNilSliceAsEmptyArray option must apply.
func TestClientPostMultipartUsesClientEncoder(t *testing.T) {
	t.Parallel()

	httpClient := &captureHTTPClient{}
	client := NewClient(httpClient, "https://example.com/graphql", &Options{EncodeNilSliceAsEmptyArray: true})

	vars := map[string]any{
		"file":   graphql.Upload{Filename: "file.txt", File: bytes.NewReader([]byte("content"))},
		"number": NumberOne,
		"ids":    []string(nil),
	}

	err := client.Post(context.Background(), "Upload", "mutation { upload }", &fakeRes{}, vars)
	require.NoError(t, err)

	_, params, err := mime.ParseMediaType(httpClient.contentType)
	require.NoError(t, err)

	reader := multipart.NewReader(bytes.NewReader(httpClient.body), params["boundary"])
	form, err := reader.ReadForm(1 << 20)
	require.NoError(t, err)

	require.JSONEq(t,
		`{"query":"mutation { upload }","variables":{"file":null,"number":"ONE","ids":[]},"operationName":"Upload"}`,
		form.Value["operations"][0],
	)
	require.JSONEq(t, `{"0":["variables.file"]}`, form.Value["map"][0])
	require.Len(t, form.File["0"], 1)
}

// TestClientPostUploadListWithoutFile verifies that a list of uploads that holds no file does not
// turn the request into a multipart form, and that a nil list is encoded like any other nil slice.
func TestClientPostUploadListWithoutFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		options *Options
		files   []*graphql.Upload
		want    string
	}{
		{
			name:  "nil list is sent as null",
			files: nil,
			want:  `{"query":"mutation { upload }","variables":{"files":null},"operationName":"Upload"}`,
		},
		{
			name:    "nil list is sent as an empty array when the option is enabled",
			options: &Options{EncodeNilSliceAsEmptyArray: true},
			files:   nil,
			want:    `{"query":"mutation { upload }","variables":{"files":[]},"operationName":"Upload"}`,
		},
		{
			name:  "empty list is sent as an empty array",
			files: []*graphql.Upload{},
			want:  `{"query":"mutation { upload }","variables":{"files":[]},"operationName":"Upload"}`,
		},
		{
			name:  "list of a nil upload is sent as a list of null",
			files: []*graphql.Upload{nil},
			want:  `{"query":"mutation { upload }","variables":{"files":[null]},"operationName":"Upload"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			httpClient := &captureHTTPClient{}
			client := NewClient(httpClient, "https://example.com/graphql", tt.options)

			err := client.Post(context.Background(), "Upload", "mutation { upload }", &fakeRes{}, map[string]any{"files": tt.files})
			require.NoError(t, err)
			require.Equal(t, "application/json; charset=utf-8", httpClient.contentType)
			require.JSONEq(t, tt.want, string(httpClient.body))
		})
	}
}

// TestClientPostMultipartNilUploadList verifies that a nil list of uploads stays null in a request
// that is a multipart form because of another variable.
func TestClientPostMultipartNilUploadList(t *testing.T) {
	t.Parallel()

	httpClient := &captureHTTPClient{}
	client := NewClient(httpClient, "https://example.com/graphql", nil)

	vars := map[string]any{
		"file":  graphql.Upload{Filename: "file.txt", File: bytes.NewReader([]byte("content"))},
		"files": []*graphql.Upload(nil),
	}

	err := client.Post(context.Background(), "Upload", "mutation { upload }", &fakeRes{}, vars)
	require.NoError(t, err)

	_, params, err := mime.ParseMediaType(httpClient.contentType)
	require.NoError(t, err)

	reader := multipart.NewReader(bytes.NewReader(httpClient.body), params["boundary"])
	form, err := reader.ReadForm(1 << 20)
	require.NoError(t, err)

	require.JSONEq(t,
		`{"query":"mutation { upload }","variables":{"file":null,"files":null},"operationName":"Upload"}`,
		form.Value["operations"][0],
	)
	require.JSONEq(t, `{"0":["variables.file"]}`, form.Value["map"][0])
	require.Len(t, form.File, 1)
}

// uploadedFileContents reads the file parts of the multipart request captured by httpClient.
//
// Arguments:
//   - t: the running test
//   - httpClient: the client that captured the request
//
// Returns:
//   - map[string]string: the content of each file part, keyed by its form name
//
// Preconditions:
//   - the captured request is a multipart form
//
// Postconditions:
//   - none
func uploadedFileContents(t *testing.T, httpClient *captureHTTPClient) map[string]string {
	t.Helper()

	_, params, err := mime.ParseMediaType(httpClient.contentType)
	require.NoError(t, err)

	form, err := multipart.NewReader(bytes.NewReader(httpClient.body), params["boundary"]).ReadForm(1 << 20)
	require.NoError(t, err)

	fileContents := map[string]string{}

	for formName, fileHeaders := range form.File {
		require.Len(t, fileHeaders, 1)

		file, err := fileHeaders[0].Open()
		require.NoError(t, err)

		content, err := io.ReadAll(file)
		require.NoError(t, err)
		require.NoError(t, file.Close())

		fileContents[formName] = string(content)
	}

	return fileContents
}

// unseekableFile is an upload file whose Seek always fails, like a stream wrapped to satisfy io.ReadSeeker.
type unseekableFile struct {
	io.Reader
}

func (unseekableFile) Seek(int64, int) (int64, error) {
	return 0, errors.New("seek is not supported")
}

// TestClientPostResendsUpload verifies that Post leaves an upload where it found it, so that
// sending the same variables again sends the same file instead of an empty one.
func TestClientPostResendsUpload(t *testing.T) {
	t.Parallel()

	t.Run("the same upload is sent twice", func(t *testing.T) {
		t.Parallel()

		httpClient := &captureHTTPClient{}
		client := NewClient(httpClient, "https://example.com/graphql", nil)

		vars := map[string]any{
			"file": graphql.Upload{Filename: "file.txt", File: strings.NewReader("AAA")},
		}

		for range 2 {
			err := client.Post(context.Background(), "Upload", "mutation { upload }", &fakeRes{}, vars)
			require.NoError(t, err)
			require.Equal(t, map[string]string{"0": "AAA"}, uploadedFileContents(t, httpClient))
		}
	})

	t.Run("the same list of uploads is sent twice", func(t *testing.T) {
		t.Parallel()

		httpClient := &captureHTTPClient{}
		client := NewClient(httpClient, "https://example.com/graphql", nil)

		vars := map[string]any{
			"files": []*graphql.Upload{
				{Filename: "a.txt", File: strings.NewReader("AAA")},
				{Filename: "b.txt", File: strings.NewReader("BBB")},
			},
		}

		for range 2 {
			err := client.Post(context.Background(), "Upload", "mutation { upload }", &fakeRes{}, vars)
			require.NoError(t, err)
			require.Equal(t, map[string]string{"0": "AAA", "1": "BBB"}, uploadedFileContents(t, httpClient))
		}
	})

	t.Run("an upload read part of the way is sent from there and left there", func(t *testing.T) {
		t.Parallel()

		httpClient := &captureHTTPClient{}
		client := NewClient(httpClient, "https://example.com/graphql", nil)

		file := strings.NewReader("ABC")
		_, err := file.Seek(1, io.SeekStart)
		require.NoError(t, err)

		vars := map[string]any{
			"file": graphql.Upload{Filename: "file.txt", File: file},
		}

		for range 2 {
			err := client.Post(context.Background(), "Upload", "mutation { upload }", &fakeRes{}, vars)
			require.NoError(t, err)
			require.Equal(t, map[string]string{"0": "BC"}, uploadedFileContents(t, httpClient))

			offset, err := file.Seek(0, io.SeekCurrent)
			require.NoError(t, err)
			require.Equal(t, int64(1), offset)
		}
	})

	t.Run("an upload that cannot seek is still sent", func(t *testing.T) {
		t.Parallel()

		httpClient := &captureHTTPClient{}
		client := NewClient(httpClient, "https://example.com/graphql", nil)

		vars := map[string]any{
			"file": graphql.Upload{Filename: "file.txt", File: unseekableFile{Reader: strings.NewReader("AAA")}},
		}

		err := client.Post(context.Background(), "Upload", "mutation { upload }", &fakeRes{}, vars)
		require.NoError(t, err)
		require.Equal(t, map[string]string{"0": "AAA"}, uploadedFileContents(t, httpClient))
	})
}

// productImageInput is an input with a required file, in the shape gqlgen generates.
type productImageInput struct {
	Order int            `json:"order"`
	Image graphql.Upload `json:"image"`
}

// productInput is an input with files at several depths.
type productInput struct {
	Title    string               `json:"title"`
	Preview  graphql.Upload       `json:"preview"`
	Manual   *graphql.Upload      `json:"manual,omitempty"`
	Images   []*productImageInput `json:"images"`
	Variants map[string]any       `json:"variants,omitempty"`
}

// multipartFormFields reads the operations and map fields of the multipart request captured by httpClient.
//
// Arguments:
//   - t: the running test
//   - httpClient: the client that captured the request
//
// Returns:
//   - string: the operations field
//   - string: the map field
//
// Preconditions:
//   - the captured request is a multipart form with one operations field and one map field
//
// Postconditions:
//   - none
func multipartFormFields(t *testing.T, httpClient *captureHTTPClient) (string, string) {
	t.Helper()

	_, params, err := mime.ParseMediaType(httpClient.contentType)
	require.NoError(t, err)

	form, err := multipart.NewReader(bytes.NewReader(httpClient.body), params["boundary"]).ReadForm(1 << 20)
	require.NoError(t, err)
	require.Len(t, form.Value["operations"], 1)
	require.Len(t, form.Value["map"], 1)

	return form.Value["operations"][0], form.Value["map"][0]
}

// TestClientPostNestedUpload verifies that a file is found wherever it is in the variables, not
// only when the variable itself is an upload.
func TestClientPostNestedUpload(t *testing.T) {
	t.Parallel()

	upload := func(content string) graphql.Upload {
		return graphql.Upload{Filename: content + ".txt", File: strings.NewReader(content)}
	}

	// Each of these is used by one case only: the cases run in parallel and a file is not safe for concurrent use.
	manual := upload("manual")
	repeated := upload("repeated")

	tests := []struct {
		name             string
		vars             map[string]any
		wantVariables    string
		wantMap          string
		wantFileContents map[string]string
	}{
		{
			name: "a field of an input",
			vars: map[string]any{
				"input": productImageInput{Order: 1, Image: upload("image")},
			},
			wantVariables:    `{"input":{"order":1,"image":null}}`,
			wantMap:          `{"0":["variables.input.image"]}`,
			wantFileContents: map[string]string{"0": "image"},
		},
		{
			name: "fields of inputs in a list",
			vars: map[string]any{
				"images": []*productImageInput{
					{Order: 1, Image: upload("first")},
					{Order: 2, Image: upload("second")},
				},
			},
			wantVariables: `{"images":[{"order":1,"image":null},{"order":2,"image":null}]}`,
			wantMap:       `{"0":["variables.images.0.image"],"1":["variables.images.1.image"]}`,
			wantFileContents: map[string]string{
				"0": "first",
				"1": "second",
			},
		},
		{
			name: "files at several depths of an input",
			vars: map[string]any{
				"input": &productInput{
					Title:   "title",
					Preview: upload("preview"),
					Manual:  &manual,
					Images:  []*productImageInput{{Order: 1, Image: upload("image")}},
					Variants: map[string]any{
						"red": productImageInput{Order: 2, Image: upload("red")},
					},
				},
				"title": "title",
			},
			wantVariables: `{"input":{"title":"title","preview":null,"manual":null,` +
				`"images":[{"order":1,"image":null}],"variants":{"red":{"order":2,"image":null}}},"title":"title"}`,
			wantMap: `{"0":["variables.input.preview"],"1":["variables.input.manual"],` +
				`"2":["variables.input.images.0.image"],"3":["variables.input.variants.red.image"]}`,
			wantFileContents: map[string]string{
				"0": "preview",
				"1": "manual",
				"2": "image",
				"3": "red",
			},
		},
		{
			name: "a list of upload values",
			vars: map[string]any{
				"files": []graphql.Upload{upload("first"), upload("second")},
			},
			wantVariables: `{"files":[null,null]}`,
			wantMap:       `{"0":["variables.files.0"],"1":["variables.files.1"]}`,
			wantFileContents: map[string]string{
				"0": "first",
				"1": "second",
			},
		},
		{
			name: "a list of lists of uploads, with the same upload twice",
			vars: map[string]any{
				"files": [][]*graphql.Upload{{&repeated, nil}, {&repeated}},
			},
			wantVariables: `{"files":[[null,null],[null]]}`,
			wantMap:       `{"0":["variables.files.0.0"],"1":["variables.files.1.0"]}`,
			wantFileContents: map[string]string{
				"0": "repeated",
				"1": "repeated",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			httpClient := &captureHTTPClient{}
			client := NewClient(httpClient, "https://example.com/graphql", nil)

			err := client.Post(context.Background(), "Upload", "mutation { upload }", &fakeRes{}, tt.vars)
			require.NoError(t, err)

			operations, mapping := multipartFormFields(t, httpClient)
			require.JSONEq(t,
				`{"query":"mutation { upload }","variables":`+tt.wantVariables+`,"operationName":"Upload"}`,
				operations,
			)
			require.JSONEq(t, tt.wantMap, mapping)
			require.Equal(t, tt.wantFileContents, uploadedFileContents(t, httpClient))
		})
	}
}

// TestClientPostNestedUploadWithoutFile verifies that an input whose uploads hold no file is sent
// as a JSON request, with null for each of them.
func TestClientPostNestedUploadWithoutFile(t *testing.T) {
	t.Parallel()

	httpClient := &captureHTTPClient{}
	client := NewClient(httpClient, "https://example.com/graphql", nil)

	vars := map[string]any{
		"input": productInput{Title: "title", Images: []*productImageInput{{Order: 1}}},
	}

	err := client.Post(context.Background(), "Upload", "mutation { upload }", &fakeRes{}, vars)
	require.NoError(t, err)
	require.Equal(t, "application/json; charset=utf-8", httpClient.contentType)
	require.JSONEq(t,
		`{"query":"mutation { upload }","variables":{"input":{"title":"title","preview":null,`+
			`"images":[{"order":1,"image":null}]}},"operationName":"Upload"}`,
		string(httpClient.body),
	)
}

// gqlIDs is a named slice implementing graphql.Marshaler, in the shape gqlgen generates for ID list scalars.
type gqlIDs []string

func (ids gqlIDs) MarshalGQL(w io.Writer) {
	fmt.Fprint(w, ids.gqlString())
}

func (ids *gqlIDs) UnmarshalGQL(_ any) error {
	return nil
}

// gqlString renders the list as a GraphQL JSON array literal.
func (ids gqlIDs) gqlString() string {
	quoted := make([]string, 0, len(ids))
	for _, id := range ids {
		quoted = append(quoted, strconv.Quote(id))
	}

	return "[" + strings.Join(quoted, ",") + "]"
}

// gqlContextIDs is a named slice implementing graphql.ContextMarshaler.
type gqlContextIDs []string

func (ids gqlContextIDs) MarshalGQLContext(_ context.Context, w io.Writer) error {
	_, err := io.WriteString(w, gqlIDs(ids).gqlString())

	return err
}

func (ids *gqlContextIDs) UnmarshalGQLContext(_ context.Context, _ any) error {
	return nil
}

// TestEncoderNilMarshalerSlice verifies that a nil named slice implementing graphql.Marshaler or
// graphql.ContextMarshaler is encoded as null instead of calling its method on the nil value.
// encoding/json/v2 passes addressable values to interface marshalers as *T, so the nil check must
// look through that pointer; otherwise MarshalGQL writes [] and the server sees a present, empty list.
func TestEncoderNilMarshalerSlice(t *testing.T) {
	t.Parallel()

	type input struct {
		IDs        gqlIDs         `json:"ids"`
		ContextIDs gqlContextIDs  `json:"contextIDs"`
		PtrIDs     *gqlIDs        `json:"ptrIDs"`
		Nested     map[string]any `json:"nested"`
	}

	nilIDs := gqlIDs(nil)

	tests := []struct {
		name                 string
		nilSliceAsEmptyArray bool
		v                    any
		want                 string
	}{
		{
			name: "nil named slices in struct fields encode as null",
			v:    input{},
			want: `{"ids":null,"contextIDs":null,"ptrIDs":null,"nested":null}`,
		},
		{
			name: "non-nil named slices encode with MarshalGQL",
			v:    input{IDs: gqlIDs{"a"}, ContextIDs: gqlContextIDs{"b"}, PtrIDs: &gqlIDs{"c"}},
			want: `{"ids":["a"],"contextIDs":["b"],"ptrIDs":["c"],"nested":null}`,
		},
		{
			name: "empty named slices encode with MarshalGQL",
			v:    input{IDs: gqlIDs{}, ContextIDs: gqlContextIDs{}},
			want: `{"ids":[],"contextIDs":[],"ptrIDs":null,"nested":null}`,
		},
		{
			name: "pointer to nil named slice encodes as null",
			v:    input{PtrIDs: &nilIDs},
			want: `{"ids":null,"contextIDs":null,"ptrIDs":null,"nested":null}`,
		},
		{
			name: "nil named slice at top level encodes as null",
			v:    gqlIDs(nil),
			want: `null`,
		},
		{
			name: "nil named slice in map and variables encodes as null",
			v:    map[string]any{"ids": gqlIDs(nil), "input": input{Nested: map[string]any{"ids": gqlContextIDs(nil)}}},
			want: `{"ids":null,"input":{"ids":null,"contextIDs":null,"ptrIDs":null,"nested":{"ids":null}}}`,
		},
		{
			name:                 "nil named slice encodes with MarshalGQL when NilSliceAsEmptyArray is enabled",
			nilSliceAsEmptyArray: true,
			v:                    input{},
			want:                 `{"ids":[],"contextIDs":[],"ptrIDs":null,"nested":null}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			encoder := &Encoder{NilSliceAsEmptyArray: tt.nilSliceAsEmptyArray}

			got, err := encoder.Encode(reflect.ValueOf(tt.v))
			require.NoError(t, err)
			require.Equal(t, tt.want, string(got))
		})
	}
}
